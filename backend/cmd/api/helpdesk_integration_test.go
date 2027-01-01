//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	qhelpdesk "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/helpdesk"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	evidencestorage "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	helpdeskpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/adapters"
	helpdeskjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/adapters/jobs"
	helpdeskapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	helpdeskdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

const helpdeskOrigin = "https://admin.test.invalid"

// helpdeskRig is the real API process on the runtime database login with a
// disposable bucket; the worker's jobs run here, on the same login.
type helpdeskRig struct {
	t        *testing.T
	h        apiHarness
	f        *orgtest.Fixture
	worker   *pgxpool.Pool
	bucket   *config.R2Config
	contract *openapi3.T
	ownerKey string
	// storage records what the API asked of the bucket.
	storage *storageTap
}

// storageTap stands between the API and the bucket, as the internal address of
// the storage does, and remembers every read.
type storageTap struct {
	mu    sync.Mutex
	reads []storageRead
}

type storageRead struct {
	path, asked string
	bytes       int64
}

func newStorageTap(t *testing.T, bucket *config.R2Config) (*storageTap, string) {
	t.Helper()
	target, err := url.Parse(bucket.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	tap := &storageTap{}
	proxy := &httputil.ReverseProxy{
		// The signature covers the public host, which the request keeps.
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme, p.Out.URL.Host, p.Out.Host = target.Scheme, target.Host, p.In.Host
		},
		ModifyResponse: func(response *http.Response) error {
			if request := response.Request; request.Method == http.MethodGet {
				tap.mu.Lock()
				defer tap.mu.Unlock()
				tap.reads = append(tap.reads, storageRead{request.URL.Path, request.Header.Get("Range"), response.ContentLength})
			}
			return nil
		},
	}
	server := httptest.NewServer(proxy)
	t.Cleanup(server.Close)
	return tap, strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
}

// processed lists the reads of processed files since the last call.
func (s *storageTap) processed() []storageRead {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []storageRead
	for _, read := range s.reads {
		if strings.Contains(read.path, "/helpdesk/") {
			out = append(out, read)
		}
	}
	s.reads = nil
	return out
}

type panelUser struct{ cookie, csrf string }

func newHelpdeskRig(t *testing.T, environment ...string) *helpdeskRig {
	t.Helper()
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	bucket := profileBucket(t)
	entropy := make([]byte, 32)
	_, _ = rand.Read(entropy)
	ownerKey := admindomain.KeyPrefix + base64.RawURLEncoding.EncodeToString(entropy)
	tap, internal := newStorageTap(t, bucket)
	environment = append(environment, "ANPFUEL_ADMIN_KEY_SHA256="+admindomain.HashKey(ownerKey), "ANPFUEL_ADMIN_ALLOWED_CIDRS=127.0.0.1/32", "ANPFUEL_ADMIN_ORIGIN="+helpdeskOrigin,
		"ANPFUEL_R2_ENDPOINT="+bucket.Endpoint, "ANPFUEL_R2_BUCKET="+bucket.Bucket, "ANPFUEL_R2_REGION="+bucket.Region,
		"ANPFUEL_R2_ACCESS_KEY_ID="+bucket.AccessKeyID, "ANPFUEL_R2_SECRET_ACCESS_KEY="+bucket.SecretAccessKey,
		"ANPFUEL_R2_INTERNAL_ENDPOINT="+internal, "ANPFUEL_HELPDESK_ENABLED=true")
	h, _ := startAPIProcess(t, runtimeLogin{role: role, secret: secret}.dsn(t, f.AdminDSN), environment...)
	return &helpdeskRig{t: t, h: h, f: f, worker: f.ScriptRuntimePool(t, role, secret, 4), bucket: bucket, contract: contractDocument(t),
		ownerKey: ownerKey, storage: tap}
}

// send performs one request and checks the answer against the contract of the
// route.
func (r *helpdeskRig) send(t *testing.T, req *http.Request, route string, want int) (*http.Response, []byte) {
	t.Helper()
	response, err := r.h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != want {
		t.Fatalf("%s %s = %d, want %d: %.300s", req.Method, req.URL.Path, response.StatusCode, want, body)
	}
	item := r.contract.Paths.Value(route)
	if item == nil {
		t.Fatalf("%s is not in the contract", route)
	}
	if err := documentedAnswer(item.GetOperation(req.Method), response, body); err != nil {
		t.Errorf("%s %s: %v: %.300s", req.Method, route, err, body)
	}
	return response, body
}

func decoded(t *testing.T, body []byte) map[string]any {
	t.Helper()
	out := map[string]any{}
	if len(body) > 0 && json.Unmarshal(body, &out) != nil {
		t.Fatalf("not JSON: %.200s", body)
	}
	return out
}

// post calls a helpdesk route; the path replaces the parameters of the route
// with the given identifiers in order.
func (r *helpdeskRig) post(t *testing.T, route string, body map[string]any, want int, ids ...string) map[string]any {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	_, answer := r.send(t, r.h.req(http.MethodPost, filled(route, ids...), raw), route, want)
	return decoded(t, answer)
}

func filled(route string, ids ...string) string {
	for _, id := range ids {
		from, to := strings.Index(route, "{"), strings.Index(route, "}")
		route = route[:from] + id + route[to+1:]
	}
	return route
}

// session is the proof of a signed-in account.
func session(s map[string]any, more ...map[string]any) map[string]any {
	out := map[string]any{"family_id": s["family_id"], "access_token": s["access_token"]}
	for _, extra := range more {
		for k, v := range extra {
			out[k] = v
		}
	}
	return out
}

func (r *helpdeskRig) account(t *testing.T) (string, map[string]any) {
	t.Helper()
	// One client may create five accounts an hour; every account here is new.
	r.exec(t, `DELETE FROM identity_rate_windows`)
	h := r.h
	h.t = t
	return h.accountLogin("help" + syntheticHex(t, 6))
}

func newReport(token, subject string, files ...string) map[string]any {
	ids := []string{}
	ids = append(ids, files...)
	return map[string]any{"client_token": token, "category": "MAP", "subject": subject, "body": "O mapa não abre.",
		"app_version": "3.2.0", "os_version": "Android 16", "device_model": "Synthetic phone", "file_ids": ids}
}

func reply(token, body string, files ...string) map[string]any {
	ids := []string{}
	ids = append(ids, files...)
	return map[string]any{"client_token": token, "body": body, "file_ids": ids}
}

func reportID(answer map[string]any) string { return answer["report"].(map[string]any)["id"].(string) }

func reportStatus(answer map[string]any) string {
	return answer["report"].(map[string]any)["status"].(string)
}

const (
	reportsRoute  = "/v1/helpdesk/reports"
	listRoute     = "/v1/helpdesk/reports/list"
	readRoute     = "/v1/helpdesk/reports/{report_id}/read"
	messagesRoute = "/v1/helpdesk/reports/{report_id}/messages"
	closeRoute    = "/v1/helpdesk/reports/{report_id}/close"
	filesRoute    = "/v1/helpdesk/files"
	completeRoute = "/v1/helpdesk/files/{file_id}/complete"
	statusRoute   = "/v1/helpdesk/files/{file_id}/status"
	linkRoute     = "/v1/helpdesk/files/{file_id}/link"
	partRoute     = "/v1/helpdesk/files/{file_id}/parts/{index}"
	contentRoute  = "/v1/helpdesk/content/{file_id}"
	codesRoute    = "/v1/helpdesk/web-codes"
	sessionsRoute = "/v1/helpdesk/web-sessions"
	endRoute      = "/v1/helpdesk/web-sessions/end"
)

func declaration(token, kind string, data []byte) map[string]any {
	sum := sha256.Sum256(data)
	return map[string]any{"client_token": token, "kind": kind, "bytes": len(data), "sha256": hex.EncodeToString(sum[:])}
}

// putPart sends one part to the address of a reservation.
func (r *helpdeskRig) putPart(t *testing.T, url string, data []byte, contentType string, want int) {
	t.Helper()
	req := r.h.req(http.MethodPut, url, data)
	req.Header.Set("Content-Type", contentType)
	r.send(t, req, partRoute, want)
}

// upload reserves a file, sends every part and asks for processing.
func (r *helpdeskRig) upload(t *testing.T, proof map[string]any, kind string, data []byte) string {
	t.Helper()
	reserved := r.post(t, filesRoute, session(proof, declaration(operationID(t), kind, data)), 201)
	r.sendParts(t, reserved, data)
	id := reserved["file_id"].(string)
	r.post(t, completeRoute, session(proof), 202, id)
	return id
}

func (r *helpdeskRig) sendParts(t *testing.T, reserved map[string]any, data []byte) {
	t.Helper()
	size := int(reserved["part_bytes"].(float64))
	for _, item := range reserved["parts"].([]any) {
		part := item.(map[string]any)
		start := int(part["index"].(float64)) * size
		r.putPart(t, part["url"].(string), data[start:start+int(part["length"].(float64))], "application/octet-stream", 204)
	}
}

// process runs the queued processing jobs as the worker would.
func (r *helpdeskRig) process(t *testing.T) {
	t.Helper()
	dispatcher := &jobs.Dispatcher{Queue: jobs.NewQueue(r.worker), Kind: helpdeskapp.ProcessKind, WorkerID: "test", LeaseTTL: time.Minute,
		Handlers: map[string]jobs.Handler{helpdeskapp.ProcessKind: helpdeskjobs.Process{Processor: helpdeskapp.Processor{
			Store: helpdeskpg.Store{Pool: r.worker}, Objects: helpdeskpg.Objects{Config: r.bucket}}}}}
	for {
		ran, err := dispatcher.RunOnce(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if !ran {
			return
		}
	}
}

// sweep runs the retention as the worker would at the given time.
func (r *helpdeskRig) sweep(t *testing.T, at time.Time) {
	t.Helper()
	sweeper := helpdeskapp.Sweeper{Store: helpdeskpg.Store{Pool: r.worker}, Objects: helpdeskpg.Objects{Config: r.bucket}, Clock: func() time.Time { return at }}
	if err := sweeper.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (r *helpdeskRig) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := r.f.Admin.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (r *helpdeskRig) count(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	if err := r.f.Admin.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// objectGone reports whether the stored object of a processed file left the
// bucket.
func (r *helpdeskRig) objectGone(t *testing.T, key string) bool {
	t.Helper()
	signed, err := evidencestorage.PresignHEAD(evidencestorage.PresignInput{Endpoint: r.bucket.Endpoint, Bucket: r.bucket.Bucket,
		Region: r.bucket.Region, Namespace: evidencestorage.HelpdeskPrefix, Key: key},
		evidencestorage.Credentials{AccessKeyID: r.bucket.AccessKeyID, SecretAccessKey: r.bucket.SecretAccessKey})
	if err != nil {
		t.Fatal(err)
	}
	present, err := evidencestorage.Exists(context.Background(), nil, signed.URL)
	if err != nil {
		t.Fatal(err)
	}
	return !present
}

// syntheticPicture is a JPEG with a made-up EXIF block.
func syntheticPicture(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for x := range 320 {
		for y := range 240 {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), uint8(x + y), 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	exif := append([]byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x00\x00\x00\x00\x00\x00"), "synthetic-exif-marker"...)
	raw := out.Bytes()
	segment := append([]byte{0xff, 0xe1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}, exif...)
	return append(append(append([]byte{}, raw[:2]...), segment...), raw[2:]...)
}

func syntheticRecording(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../internal/modules/helpdesk/adapters/media/testdata/screen.mp4")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (r *helpdeskRig) get(t *testing.T, url string, header map[string]string, want int) (*http.Response, []byte) {
	t.Helper()
	req := r.h.req(http.MethodGet, url, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	return r.send(t, req, contentRoute, want)
}

// tampered changes the last character of a signed address.
func tampered(url string) string {
	last := "0"
	if strings.HasSuffix(url, "0") {
		last = "1"
	}
	return url[:len(url)-1] + last
}

func TestHelpdeskFromThePhoneToSupport(t *testing.T) {
	r := newHelpdeskRig(t)
	t.Run("reports stay with their account", r.reportsStayWithTheirAccount)
	t.Run("only processed attachments are served", r.onlyProcessedAttachmentsAreServed)
	t.Run("account limits", r.accountLimits)
	t.Run("limits hold under concurrency", r.concurrentLimits)
	t.Run("a file is read from storage as it is asked", r.filesAreStreamed)
	t.Run("one sender cannot take every place", r.oneSenderCannotTakeEveryPlace)
	t.Run("reservations without bytes let go", r.reservationsWithoutBytesLetGo)
	t.Run("a processing job that died runs again", r.deadProcessingRunsAgain)
	t.Run("computer access", r.computerAccess)
	t.Run("support answers and the audit", r.supportAnswers)
	t.Run("summaries show the last message", r.summariesShowTheLastMessage)
	t.Run("pictures have a small copy", r.picturesHaveASmallCopy)
	t.Run("retention", r.retention)
	t.Run("account deletion", r.accountDeletion)
	t.Run("hot queries use an index", r.hotQueriesUseAnIndex)
}

func (r *helpdeskRig) reportsStayWithTheirAccount(t *testing.T) {
	_, a := r.account(t)
	_, b := r.account(t)
	token := operationID(t)
	first := r.post(t, reportsRoute, session(a, newReport(token, "Mapa em branco")), 201)
	id := reportID(first)
	if reportStatus(first) != "WAITING_SUPPORT" || len(first["messages"].([]any)) != 1 {
		t.Fatalf("new report %v", first)
	}
	// A resent request is the same report; the token cannot name another one.
	if again := r.post(t, reportsRoute, session(a, newReport(token, "Mapa em branco")), 201); reportID(again) != id {
		t.Fatal("a resent report was created twice")
	}
	if got := errorCode(r.post(t, reportsRoute, session(a, newReport(token, "Outro assunto")), 409)); got != "helpdesk.conflict" {
		t.Fatal(got)
	}

	// Another account sees nothing of it.
	for _, route := range []string{readRoute, closeRoute} {
		if got := errorCode(r.post(t, route, session(b), 404, id)); got != "helpdesk.not-found" {
			t.Fatal(route, got)
		}
	}
	r.post(t, messagesRoute, session(b, reply(operationID(t), "intruso")), 404, id)
	if other := r.post(t, listRoute, session(b), 200); len(other["items"].([]any)) != 0 || other["open_count"] != 0.0 {
		t.Fatalf("list of another account %v", other)
	}
	r.post(t, listRoute, map[string]any{"family_id": a["family_id"], "access_token": "wrong"}, 401)
	r.post(t, listRoute, map[string]any{}, 400)
	r.post(t, listRoute, session(a, map[string]any{"helpdesk_token": "x"}), 400)

	// The owner's reply is sent once.
	sent := operationID(t)
	for range 2 {
		if answer := r.post(t, messagesRoute, session(a, reply(sent, "Continua igual.")), 201, id); len(answer["messages"].([]any)) != 2 {
			t.Fatalf("messages %v", answer["messages"])
		}
	}
	r.post(t, messagesRoute, session(a, reply(sent, "Outro texto.")), 409, id)

	// Three reports at a time are open; the list pages them, newest first.
	for _, subject := range []string{"Segundo chamado", "Terceiro chamado"} {
		r.post(t, reportsRoute, session(a, newReport(operationID(t), subject)), 201)
	}
	if got := errorCode(r.post(t, reportsRoute, session(a, newReport(operationID(t), "Quarto chamado")), 409)); got != "helpdesk.open-limit" {
		t.Fatal(got)
	}
	page := r.post(t, listRoute, session(a, map[string]any{"limit": 2}), 200)
	if len(page["items"].([]any)) != 2 || page["next_cursor"] == nil || page["open_count"] != 3.0 || page["open_limit"] != 3.0 {
		t.Fatalf("first page %v", page)
	}
	rest := r.post(t, listRoute, session(a, map[string]any{"limit": 2, "cursor": page["next_cursor"]}), 200)
	if len(rest["items"].([]any)) != 1 || rest["next_cursor"] != nil || rest["items"].([]any)[0].(map[string]any)["id"] != id {
		t.Fatalf("second page %v", rest)
	}
	r.post(t, listRoute, session(b, map[string]any{"cursor": page["next_cursor"]}), 400)

	// Closed is final, and closing again changes nothing.
	for range 2 {
		if closed := r.post(t, closeRoute, session(a), 200, id); reportStatus(closed) != "CLOSED" || closed["closed_at"] == nil {
			t.Fatalf("closed %v", closed)
		}
	}
	r.post(t, messagesRoute, session(a, reply(operationID(t), "Depois de encerrado.")), 409, id)
	r.post(t, reportsRoute, session(a, newReport(operationID(t), "Quarto chamado")), 201)
}

func (r *helpdeskRig) onlyProcessedAttachmentsAreServed(t *testing.T) {
	_, a := r.account(t)
	_, b := r.account(t)
	picture, recording := syntheticPicture(t), syntheticRecording(t)

	// An interrupted upload resumes under the same token.
	declared := session(a, declaration(operationID(t), "PICTURE", picture))
	reserved := r.post(t, filesRoute, declared, 201)
	id := reserved["file_id"].(string)
	part := reserved["parts"].([]any)[0].(map[string]any)
	url := part["url"].(string)
	r.post(t, completeRoute, session(a), 409, id) // nothing has arrived
	r.putPart(t, tampered(url), picture, "application/octet-stream", 403)
	r.putPart(t, strings.Replace(url, "/parts/0", "/parts/1", 1), picture, "application/octet-stream", 403)
	r.putPart(t, url, picture[1:], "application/octet-stream", 400)
	r.putPart(t, url, picture, "image/jpeg", 400)
	r.putPart(t, url, make([]byte, 1<<20+1), "application/octet-stream", 413)
	r.putPart(t, url, picture, "application/octet-stream", 204)
	r.putPart(t, url, picture, "application/octet-stream", 204)
	again := r.post(t, filesRoute, declared, 201)
	if again["file_id"] != id || again["parts"].([]any)[0].(map[string]any)["received"] != true {
		t.Fatalf("resumed %v", again)
	}
	r.post(t, filesRoute, session(a, declaration(declared["client_token"].(string), "PICTURE", recording)), 409)

	// Another account's file does not exist.
	for _, route := range []string{completeRoute, statusRoute, linkRoute} {
		r.post(t, route, session(b), 404, id)
	}
	r.post(t, linkRoute, session(a), 404, id) // not processed yet
	r.post(t, reportsRoute, session(a, newReport(operationID(t), "Anexo cedo demais", id)), 409)
	r.post(t, completeRoute, session(a), 202, id)
	r.post(t, completeRoute, session(a), 202, id)
	r.process(t)
	ready := r.post(t, statusRoute, session(a), 200, id)
	if ready["state"] != "READY" || ready["width"] != 320.0 || ready["height"] != 240.0 {
		t.Fatalf("picture %v", ready)
	}
	r.post(t, reportsRoute, session(b, newReport(operationID(t), "Anexo alheio", id)), 404)
	report := r.post(t, reportsRoute, session(a, newReport(operationID(t), "Com imagem", id)), 201)
	if files := report["messages"].([]any)[0].(map[string]any)["files"].([]any); len(files) != 1 {
		t.Fatalf("files %v", files)
	}
	r.post(t, messagesRoute, session(a, reply(operationID(t), "De novo.", id)), 409, reportID(report))

	link := r.post(t, linkRoute, session(a), 200, id)["url"].(string)
	response, served := r.get(t, link, nil, 200)
	if response.Header.Get("Content-Type") != "image/jpeg" || response.Header.Get("X-Content-Type-Options") != "nosniff" ||
		response.Header.Get("Cache-Control") != "no-store" || !strings.Contains(response.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("headers %v", response.Header)
	}
	if _, err := jpeg.Decode(bytes.NewReader(served)); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(served, []byte("synthetic-exif-marker")) || bytes.Contains(served, []byte("Exif")) {
		t.Error("the picture kept its metadata")
	}
	r.get(t, tampered(link), nil, 403)
	r.get(t, strings.Replace(link, "expires=", "expires=9", 1), nil, 403)
	// An address whose time passed is refused.
	past := &helpdeskapp.Service{Store: helpdeskpg.Store{Pool: r.worker}, Secret: []byte(strings.Repeat("synthetic", 8)),
		Clock: func() time.Time { return time.Now().Add(-time.Hour) }}
	old, err := past.Link(t.Context(), ownerOf(t, r, id), id)
	if err != nil {
		t.Fatal(err)
	}
	r.get(t, old.URL, nil, 403)

	// Hostile bytes, even as declared, are refused and never served.
	hostile := map[string][]byte{"PICTURE": []byte("<html><script>alert(1)</script>"), "RECORDING": picture}
	for kind, data := range hostile {
		bad := r.upload(t, a, kind, data)
		r.process(t)
		if got := r.post(t, statusRoute, session(a), 200, bad); got["state"] != "REFUSED" {
			t.Fatalf("%s %v", kind, got)
		}
		r.post(t, linkRoute, session(a), 404, bad)
		r.post(t, messagesRoute, session(a, reply(operationID(t), "Anexo recusado.", bad)), 409, reportID(report))
	}
	// So are bytes that are not the declared ones.
	swapped := r.post(t, filesRoute, session(a, declaration(operationID(t), "PICTURE", picture)), 201)
	other := bytes.Clone(picture)
	other[len(other)-3] ^= 1
	r.sendParts(t, swapped, other)
	r.post(t, completeRoute, session(a), 202, swapped["file_id"].(string))
	r.process(t)
	if got := r.post(t, statusRoute, session(a), 200, swapped["file_id"].(string)); got["state"] != "REFUSED" {
		t.Fatalf("swapped bytes %v", got)
	}

	// A screen recording loses its metadata and can be read in pieces.
	video := r.upload(t, a, "RECORDING", recording)
	r.process(t)
	got := r.post(t, statusRoute, session(a), 200, video)
	if got["state"] != "READY" || got["width"] != 96.0 || got["height"] != 160.0 || got["duration_ms"].(float64) < 900 {
		t.Fatalf("recording %v", got)
	}
	r.post(t, messagesRoute, session(a, reply(operationID(t), "Segue a gravação.", video)), 201, reportID(report))
	link = r.post(t, linkRoute, session(a), 200, video)["url"].(string)
	response, served = r.get(t, link, nil, 200)
	if response.Header.Get("Content-Type") != "video/mp4" || len(served) != len(recording) || bytes.Contains(served, []byte("synthetic-title")) {
		t.Fatalf("recording answer %v, %d bytes", response.Header, len(served))
	}
	response, piece := r.get(t, link, map[string]string{"Range": "bytes=4-11"}, 206)
	if string(piece) != "ftypisom" || response.Header.Get("Content-Range") == "" {
		t.Fatalf("range %q %v", piece, response.Header)
	}
	if _, whole := r.get(t, link, map[string]string{"Range": "bytes=0-1,4-5"}, 200); len(whole) != len(served) {
		t.Fatal("several ranges are not one answer")
	}
	// The parts left the storage once processed.
	store := helpdeskpg.Objects{Config: r.bucket}
	if _, err := store.Part(t.Context(), video, 0, 1<<20); err != helpdeskapp.ErrNotFound {
		t.Errorf("part of a processed file: %v", err)
	}
}

func ownerOf(t *testing.T, r *helpdeskRig, fileID string) (account string) {
	t.Helper()
	if err := r.f.Admin.QueryRow(t.Context(), `SELECT account_id::text FROM helpdesk_files WHERE id=$1`, fileID).Scan(&account); err != nil {
		t.Fatal(err)
	}
	return account
}

func (r *helpdeskRig) accountLimits(t *testing.T) {
	_, a := r.account(t)
	// Ten new reports in thirty days, closed ones included.
	var last string
	for range 10 {
		last = reportID(r.post(t, reportsRoute, session(a, newReport(operationID(t), "Chamado repetido")), 201))
		r.post(t, closeRoute, session(a), 200, last)
	}
	if got := errorCode(r.post(t, reportsRoute, session(a, newReport(operationID(t), "Um a mais")), 429)); got != "helpdesk.rate-limited" {
		t.Fatal(got)
	}

	// Thirty messages in one hour.
	_, b := r.account(t)
	id := reportID(r.post(t, reportsRoute, session(b, newReport(operationID(t), "Muitas mensagens")), 201))
	for range 29 {
		r.post(t, messagesRoute, session(b, reply(operationID(t), "mais uma")), 201, id)
	}
	if got := errorCode(r.post(t, messagesRoute, session(b, reply(operationID(t), "demais")), 429, id)); got != "helpdesk.rate-limited" {
		t.Fatal(got)
	}

	// Five files in one message, twenty in one report, two hundred messages.
	_, e := r.account(t)
	full := reportID(r.post(t, reportsRoute, session(e, newReport(operationID(t), "Chamado cheio")), 201))
	six := []string{}
	for range 6 {
		six = append(six, operationID(t))
	}
	r.post(t, messagesRoute, session(e, reply(operationID(t), "seis anexos", six...)), 400, full)
	for range 3 {
		r.post(t, messagesRoute, session(e, reply(operationID(t), "mais anexos")), 201, full)
	}
	r.exec(t, `INSERT INTO helpdesk_files (id, account_id, report_id, message_id, client_token, kind, declared_bytes, declared_sha256, state, created_at, held_until)
		SELECT gen_random_uuid(), m.account_id, m.report_id, m.id, gen_random_uuid(), 'PICTURE', 1, repeat('a', 64), 'REMOVED', now() - interval '2 days', now()
		FROM (SELECT *, row_number() OVER (ORDER BY created_at, id) AS place FROM helpdesk_messages WHERE report_id = $1) m,
		generate_series(1, 5) g WHERE NOT (m.place = 4 AND g = 5)`, full)
	one, two := r.upload(t, e, "PICTURE", syntheticPicture(t)), r.upload(t, e, "PICTURE", syntheticPicture(t))
	r.process(t)
	r.post(t, messagesRoute, session(e, reply(operationID(t), "passa de vinte", one, two)), 409, full)
	r.post(t, messagesRoute, session(e, reply(operationID(t), "o vigésimo", one)), 201, full)
	r.exec(t, `UPDATE helpdesk_reports SET message_count = 200 WHERE id = $1`, full)
	r.post(t, messagesRoute, session(e, reply(operationID(t), "mensagem 201")), 409, full)

	// Kind and size are declared before any byte.
	uploader, c := r.account(t)
	declare := func(kind string, size int) map[string]any {
		return session(c, map[string]any{"client_token": operationID(t), "kind": kind, "bytes": size, "sha256": strings.Repeat("a", 64)})
	}
	r.post(t, filesRoute, declare("PICTURE", 3<<20+1), 413)
	r.post(t, filesRoute, declare("RECORDING", 20<<20+1), 413)
	r.post(t, filesRoute, declare("DOCUMENT", 10), 400)
	r.post(t, filesRoute, declare("PICTURE", 0), 400)
	// A hundred mebibytes a day, of files that arrived: only forty may wait.
	arrived := func() {
		r.exec(t, `UPDATE helpdesk_files SET state = 'UPLOADED' WHERE state = 'RESERVED' AND account_id = $1`, uploader)
	}
	for range 5 {
		r.post(t, filesRoute, declare("RECORDING", 20<<20), 201)
		arrived()
	}
	if got := errorCode(r.post(t, filesRoute, declare("PICTURE", 1), 429)); got != "helpdesk.storage-full" {
		t.Fatal(got)
	}
	// A hundred and fifty mebibytes stored at once.
	r.exec(t, `UPDATE helpdesk_files SET created_at = created_at - interval '25 hours'`)
	for range 2 {
		r.post(t, filesRoute, declare("RECORDING", 20<<20), 201)
	}
	arrived()
	r.post(t, filesRoute, declare("RECORDING", 10<<20), 201)
	if got := errorCode(r.post(t, filesRoute, declare("PICTURE", 1), 429)); got != "helpdesk.storage-full" {
		t.Fatal(got)
	}
	// Twenty reservations in one hour.
	_, d := r.account(t)
	for range 20 {
		r.post(t, filesRoute, session(d, declaration(operationID(t), "RECORDING", []byte("x"))), 201)
	}
	if got := errorCode(r.post(t, filesRoute, session(d, declaration(operationID(t), "RECORDING", []byte("x"))), 429)); got != "helpdesk.rate-limited" {
		t.Fatal(got)
	}
}

func (r *helpdeskRig) computerAccess(t *testing.T) {
	accountID, a := r.account(t)
	r.exec(t, `UPDATE accounts SET display_name='Pessoa Sintética' WHERE id=$1`, accountID)
	id := reportID(r.post(t, reportsRoute, session(a, newReport(operationID(t), "Pelo computador")), 201))

	code := r.post(t, codesRoute, session(a), 201)["code"].(string)
	opened := r.post(t, sessionsRoute, map[string]any{"code": strings.ToLower(code[:4]) + "-" + code[4:]}, 201)
	token := opened["helpdesk_token"].(string)
	if opened["public_name"] != "Pessoa Sintética" {
		t.Fatalf("session %v", opened)
	}
	r.post(t, sessionsRoute, map[string]any{"code": code}, 401) // used
	r.post(t, sessionsRoute, map[string]any{"code": "AAAAAAAA"}, 401)
	proof := map[string]any{"helpdesk_token": token}
	if list := r.post(t, listRoute, proof, 200); len(list["items"].([]any)) != 1 {
		t.Fatalf("list %v", list)
	}
	r.post(t, readRoute, proof, 200, id)
	// The token proves nothing else: it cannot make codes or act as a session.
	r.post(t, codesRoute, proof, 400)
	r.post(t, listRoute, map[string]any{"family_id": a["family_id"], "access_token": token}, 401)
	raw, _ := json.Marshal(map[string]any{"family_id": a["family_id"], "access_token": token})
	r.h.call(r.h.req(http.MethodPost, "/v1/notifications/list", raw), 401)

	open := func() map[string]any {
		code := r.post(t, codesRoute, session(a), 201)["code"].(string)
		return map[string]any{"helpdesk_token": r.post(t, sessionsRoute, map[string]any{"code": code}, 201)["helpdesk_token"]}
	}
	// A newer code replaces the older one; an expired one is refused.
	first := r.post(t, codesRoute, session(a), 201)["code"].(string)
	second := r.post(t, codesRoute, session(a), 201)["code"].(string)
	r.post(t, sessionsRoute, map[string]any{"code": first}, 401)
	r.exec(t, `UPDATE helpdesk_web_codes SET expires_at = now() - interval '1 second'`)
	r.post(t, sessionsRoute, map[string]any{"code": second}, 401)

	r.post(t, endRoute, proof, 204)
	r.post(t, endRoute, proof, 204)
	r.post(t, listRoute, proof, 401)
	// Suspension ends computer access.
	held := open()
	pending := r.post(t, codesRoute, session(a), 201)["code"].(string)
	r.exec(t, `UPDATE accounts SET status='suspended' WHERE id=$1`, accountID)
	r.post(t, listRoute, held, 401)
	r.post(t, sessionsRoute, map[string]any{"code": pending}, 401)
	r.post(t, codesRoute, session(a), 401)
	r.exec(t, `UPDATE accounts SET status='active' WHERE id=$1`, accountID)
	r.post(t, listRoute, held, 401)

	// A session ends by itself.
	expiring := open()
	r.exec(t, `UPDATE helpdesk_web_sessions SET expires_at = now() - interval '1 second'`)
	r.post(t, listRoute, expiring, 401)

	// Signing out everywhere ends computer sessions and unused codes.
	live := open()
	unused := r.post(t, codesRoute, session(a), 201)["code"].(string)
	raw, _ = json.Marshal(session(a))
	r.h.call(r.h.req(http.MethodPost, "/v1/accounts/sessions/revoke", raw), 200)
	r.post(t, listRoute, live, 401)
	r.post(t, sessionsRoute, map[string]any{"code": unused}, 401)
	r.post(t, codesRoute, session(a), 401)
}

// panel calls an administrative route as the given person.
func (r *helpdeskRig) panel(t *testing.T, who panelUser, method, route, path, key string, body map[string]any, want int) (map[string]any, []byte) {
	t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := r.h.req(method, path, raw)
	req.Header.Set("Origin", helpdeskOrigin)
	req.Header.Set("Idempotency-Key", key)
	if who.cookie != "" {
		req.Header.Set("Cookie", "__Host-abv_admin="+who.cookie)
		req.Header.Set("X-Admin-CSRF", who.csrf)
	}
	_, answer := r.send(t, req, route, want)
	out := map[string]any{}
	_ = json.Unmarshal(answer, &out)
	return out, answer
}

// plain calls a route of the administration that predates the helpdesk.
func (r *helpdeskRig) plain(t *testing.T, who panelUser, method, path string, body map[string]any, want int) (*http.Response, map[string]any) {
	t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := r.h.req(method, path, raw)
	req.Header.Set("Origin", helpdeskOrigin)
	req.Header.Set("Idempotency-Key", operationID(t))
	if who.cookie != "" {
		req.Header.Set("Cookie", "__Host-abv_admin="+who.cookie)
		req.Header.Set("X-Admin-CSRF", who.csrf)
	}
	response, err := r.h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	answer, _ := io.ReadAll(response.Body)
	if response.StatusCode != want {
		t.Fatalf("%s %s = %d, want %d: %.300s", method, path, response.StatusCode, want, answer)
	}
	out := map[string]any{}
	_ = json.Unmarshal(answer, &out)
	return response, out
}

func (r *helpdeskRig) signIn(t *testing.T, key string) panelUser {
	t.Helper()
	response, out := r.plain(t, panelUser{}, http.MethodPost, "/v1/admin/session", map[string]any{"key": key}, 200)
	return panelUser{cookie: response.Cookies()[0].Value, csrf: out["csrf_token"].(string)}
}

func (r *helpdeskRig) employee(t *testing.T, owner panelUser, name string, permissions ...string) panelUser {
	t.Helper()
	const reason = "synthetic reason"
	_, role := r.plain(t, owner, http.MethodPost, "/v1/admin/team/roles", map[string]any{"name": name, "permissions": permissions, "reason": reason}, 201)
	_, invited := r.plain(t, owner, http.MethodPost, "/v1/admin/team/members", map[string]any{"name": name, "role_ids": []any{role["id"]}, "reason": reason}, 201)
	_, accepted := r.plain(t, panelUser{}, http.MethodPost, "/v1/admin/team/accept", map[string]any{"invitation": invited["invitation"]}, 201)
	return r.signIn(t, accepted["key"].(string))
}

const (
	queueRoute   = "/v1/admin/helpdesk/reports"
	supportRoute = "/v1/admin/helpdesk/reports/{id}"
	answerRoute  = "/v1/admin/helpdesk/reports/{id}/reply"
	resolveRoute = "/v1/admin/helpdesk/reports/{id}/resolve"
	shutRoute    = "/v1/admin/helpdesk/reports/{id}/close"
	openRoute    = "/v1/admin/helpdesk/files/{id}/open"
	bytesRoute   = "/v1/admin/helpdesk/files/{id}/content"
)

func (r *helpdeskRig) supportAnswers(t *testing.T) {
	r.exec(t, `DELETE FROM helpdesk_files`)
	r.exec(t, `DELETE FROM helpdesk_reports`)
	accountID, a := r.account(t)
	r.exec(t, `UPDATE accounts SET display_name='Motorista Sintética' WHERE id=$1`, accountID)
	_, b := r.account(t)
	picture := r.upload(t, a, "PICTURE", syntheticPicture(t))
	r.process(t)
	older := reportID(r.post(t, reportsRoute, session(a, newReport(operationID(t), "Mais antigo", picture)), 201))
	newer := reportID(r.post(t, reportsRoute, session(b, newReport(operationID(t), "Mais novo")), 201))
	// A second message of the owner does not lose the place in the queue.
	r.exec(t, `UPDATE helpdesk_reports SET created_at=created_at-interval '3 days',status_changed_at=status_changed_at-interval '3 days',last_message_at=last_message_at-interval '3 days' WHERE id=$1`, older)
	r.post(t, messagesRoute, session(a, reply(operationID(t), "Alguém viu?")), 201, older)

	r.panel(t, panelUser{}, "GET", queueRoute, queueRoute, operationID(t), nil, 401)
	owner := r.signIn(t, r.ownerKey)
	queue, raw := r.panel(t, owner, "GET", queueRoute, queueRoute, operationID(t), nil, 200)
	items := queue["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["id"] != older || items[1].(map[string]any)["id"] != newer {
		t.Fatalf("queue %s", raw)
	}
	// Its row still says the three days that the person has been waiting (B-BR-BO-53).
	first := items[0].(map[string]any)
	if waited, _ := first["waiting_since"].(string); waited != first["created_at"] || waited >= first["last_message_at"].(string) {
		t.Errorf("waiting since %q: %s", waited, raw)
	}
	if items[0].(map[string]any)["public_name"] != "Motorista Sintética" || bytes.Contains(raw, []byte(accountID)) || bytes.Contains(raw, []byte("@")) {
		t.Fatalf("queue shows more than the public name: %s", raw)
	}
	page, _ := r.panel(t, owner, "GET", queueRoute, queueRoute+"?limit=1", operationID(t), nil, 200)
	if page["next_cursor"] == "" {
		t.Fatalf("page %v", page)
	}
	rest, _ := r.panel(t, owner, "GET", queueRoute, queueRoute+"?limit=1&cursor="+page["next_cursor"].(string), operationID(t), nil, 200)
	if rest["items"].([]any)[0].(map[string]any)["id"] != newer || rest["next_cursor"] != "" {
		t.Fatalf("rest %v", rest)
	}
	r.panel(t, owner, "GET", queueRoute, queueRoute+"?status=WAITING_USER&cursor="+page["next_cursor"].(string), operationID(t), nil, 400)
	_, overview := r.plain(t, owner, http.MethodGet, "/v1/admin/overview", nil, 200)
	found := false
	for _, item := range overview["items"].([]any) {
		if item := item.(map[string]any); item["area"] == "helpdesk" {
			found = item["count"] == 2.0
		}
	}
	if !found {
		t.Errorf("overview %v", overview)
	}

	one, raw := r.panel(t, owner, "GET", supportRoute, filled(supportRoute, older), operationID(t), nil, 200)
	if len(one["allowed"].([]any)) != 3 || bytes.Contains(raw, []byte(accountID)) || one["device_model"] != "Synthetic phone" {
		t.Fatalf("report %s", raw)
	}
	// The picture has a small copy, which support is never offered.
	if !bytes.Contains(raw, []byte(picture)) || bytes.Contains(raw, []byte("thumbnail")) {
		t.Fatalf("attachments of the support view %s", raw)
	}

	// Answering is one change however often it arrives, and tells the owner.
	const secretText = "Resposta sintética que não vai para a auditoria."
	answer := map[string]any{"reason": "atendimento do chamado", "body": secretText, "resolve": false}
	key := operationID(t)
	for range 2 {
		if decided, _ := r.panel(t, owner, "POST", answerRoute, filled(answerRoute, older), key, answer, 200); decided["status"] != "WAITING_USER" {
			t.Fatalf("decided %v", decided)
		}
	}
	r.panel(t, owner, "POST", answerRoute, filled(answerRoute, older), key, map[string]any{"reason": "atendimento do chamado", "body": "outra", "resolve": false}, 409)
	r.panel(t, owner, "POST", answerRoute, filled(answerRoute, older), operationID(t), map[string]any{"reason": "curta", "body": secretText, "resolve": false}, 400)
	seen := r.post(t, listRoute, session(a), 200)["items"].([]any)[0].(map[string]any)
	if seen["unread"] != true || seen["status"] != "WAITING_USER" {
		t.Fatalf("after the answer %v", seen)
	}
	read := r.post(t, readRoute, session(a), 200, older)
	messages := read["messages"].([]any)
	last := messages[len(messages)-1].(map[string]any)
	if len(messages) != 3 || last["author"] != "SUPPORT" || last["body"] != secretText || last["actor"] != nil || read["report"].(map[string]any)["unread"] != false {
		t.Fatalf("owner view %v", read)
	}
	raw, _ = json.Marshal(session(a))
	notices := r.h.call(r.h.req(http.MethodPost, "/v1/notifications/list", raw), 200)["items"].([]any)
	if len(notices) != 1 {
		t.Fatalf("notices %v", notices)
	}
	notice := notices[0].(map[string]any)
	payload := notice["payload"].(map[string]any)
	if notice["kind"] != "helpdesk.reply" || payload["report_id"] != older || payload["subject"] != "Mais antigo" || payload["number"] == nil || len(payload) != 3 {
		t.Fatalf("notice %v", notice)
	}
	if n := r.count(t, `SELECT count(*) FROM admin_audit_events WHERE action='admin.helpdesk.reply' AND target_id=$1`, older); n != 1 {
		t.Errorf("%d audit records of one answer", n)
	}
	if n := r.count(t, `SELECT (SELECT count(*) FROM admin_audit_events a WHERE a::text LIKE '%'||$1||'%') + (SELECT count(*) FROM admin_idempotency i WHERE i::text LIKE '%'||$1||'%')`, "Resposta sintética"); n != 0 {
		t.Error("the audit or the stored result holds the message text")
	}

	// Opening an attachment is audited before an address exists.
	openKey := operationID(t)
	why := map[string]any{"reason": "ver a imagem do chamado"}
	link, _ := r.panel(t, owner, "POST", openRoute, filled(openRoute, picture), openKey, why, 200)
	if n := r.count(t, `SELECT count(*) FROM admin_audit_events WHERE action='admin.helpdesk.file' AND target_id=$1`, picture); n != 1 {
		t.Errorf("%d audit records of one opening", n)
	}
	r.panel(t, owner, "POST", openRoute, filled(openRoute, picture), openKey, why, 409)
	address := link["url"].(string)
	if _, served := r.panel(t, owner, "GET", bytesRoute, address, operationID(t), nil, 200); len(served) == 0 {
		t.Fatal("no bytes")
	}
	r.panel(t, panelUser{}, "GET", bytesRoute, address, operationID(t), nil, 401)
	r.panel(t, owner, "GET", bytesRoute, tampered(address), operationID(t), nil, 403)

	// Permissions: reading and answering are apart, and nothing comes without.
	reader := r.employee(t, owner, "Leitura de chamados", "helpdesk.read")
	stranger := r.employee(t, owner, "Sem chamados", "moderation.read")
	view, _ := r.panel(t, reader, "GET", supportRoute, filled(supportRoute, older), operationID(t), nil, 200)
	if len(view["allowed"].([]any)) != 0 {
		t.Errorf("a reader may %v", view["allowed"])
	}
	for _, route := range []string{answerRoute, resolveRoute, shutRoute} {
		r.panel(t, reader, "POST", route, filled(route, older), operationID(t), answer, 403)
	}
	r.panel(t, reader, "GET", bytesRoute, address, operationID(t), nil, 403) // signed for the owner
	r.panel(t, reader, "POST", openRoute, filled(openRoute, picture), operationID(t), why, 200)
	r.panel(t, stranger, "GET", queueRoute, queueRoute, operationID(t), nil, 403)
	r.panel(t, stranger, "POST", openRoute, filled(openRoute, picture), operationID(t), why, 403)

	// Resolving, reopening by the owner and closing.
	if done, _ := r.panel(t, owner, "POST", resolveRoute, filled(resolveRoute, older), operationID(t), why, 200); done["status"] != "RESOLVED" {
		t.Fatalf("resolved %v", done)
	}
	r.panel(t, owner, "POST", resolveRoute, filled(resolveRoute, older), operationID(t), why, 409)
	if back := r.post(t, messagesRoute, session(a, reply(operationID(t), "Voltou a falhar.")), 201, older); reportStatus(back) != "WAITING_SUPPORT" {
		t.Fatalf("reopened %v", back)
	}
	if done, _ := r.panel(t, owner, "POST", answerRoute, filled(answerRoute, older), operationID(t),
		map[string]any{"reason": "atendimento do chamado", "body": "Corrigido.", "resolve": true}, 200); done["status"] != "RESOLVED" {
		t.Fatalf("answered and resolved %v", done)
	}
	if done, _ := r.panel(t, owner, "POST", shutRoute, filled(shutRoute, older), operationID(t), why, 200); done["status"] != "CLOSED" {
		t.Fatalf("closed %v", done)
	}
	r.panel(t, owner, "POST", shutRoute, filled(shutRoute, older), operationID(t), why, 409)
	r.panel(t, owner, "POST", answerRoute, filled(answerRoute, older), operationID(t), answer, 409)
	r.panel(t, owner, "POST", shutRoute, filled(shutRoute, operationID(t)), operationID(t), why, 404)
	r.panel(t, owner, "GET", supportRoute, filled(supportRoute, operationID(t)), operationID(t), nil, 404)
}

func (r *helpdeskRig) retention(t *testing.T) {
	r.exec(t, `DELETE FROM helpdesk_files`)
	r.exec(t, `DELETE FROM helpdesk_reports`)
	_, a := r.account(t)
	picture := r.upload(t, a, "PICTURE", syntheticPicture(t))
	r.process(t)
	withFile := reportID(r.post(t, reportsRoute, session(a, newReport(operationID(t), "Com anexo", picture)), 201))
	link := r.post(t, linkRoute, session(a), 200, picture)["url"].(string)
	unused := r.post(t, filesRoute, session(a, declaration(operationID(t), "PICTURE", []byte("x"))), 201)["file_id"].(string)
	key, copyKey := r.storedKeys(t, picture)
	// A processed file that no message took lapses with both its objects.
	orphan := r.upload(t, a, "PICTURE", syntheticPicture(t))
	r.process(t)
	orphanKey, orphanCopy := r.storedKeys(t, orphan)
	statusOf := func() string {
		return reportStatus(r.post(t, readRoute, session(a), 200, withFile))
	}
	r.exec(t, `UPDATE helpdesk_web_codes SET expires_at = now() - interval '1 minute'`)
	now := time.Now()
	day := 24 * time.Hour

	r.sweep(t, now.Add(23*time.Hour))
	r.post(t, statusRoute, session(a), 200, unused)
	r.sweep(t, now.Add(25*time.Hour))
	r.post(t, statusRoute, session(a), 404, unused)
	r.post(t, statusRoute, session(a), 404, orphan)
	if !r.objectGone(t, orphanKey) || !r.objectGone(t, orphanCopy) {
		t.Error("the bytes of a lapsed upload are still stored")
	}
	if r.objectGone(t, key) || r.objectGone(t, copyKey) {
		t.Fatal("no stored objects to remove")
	}
	// A report that waits for support stays open; one that support resolved
	// closes after seven days without an answer.
	r.sweep(t, now.Add(40*day))
	if got := statusOf(); got != "WAITING_SUPPORT" {
		t.Fatal(got)
	}
	r.exec(t, `UPDATE helpdesk_reports SET status='RESOLVED' WHERE id=$1`, withFile)
	r.sweep(t, now.Add(6*day))
	if got := statusOf(); got != "RESOLVED" {
		t.Fatal(got)
	}
	r.sweep(t, now.Add(8*day))
	if got := statusOf(); got != "CLOSED" {
		t.Fatal(got)
	}
	// One that waits for the person closes after thirty days of silence.
	quiet := reportID(r.post(t, reportsRoute, session(a, newReport(operationID(t), "Sem retorno")), 201))
	r.exec(t, `UPDATE helpdesk_reports SET status='WAITING_USER' WHERE id=$1`, quiet)
	r.sweep(t, now.Add(29*day))
	if got := reportStatus(r.post(t, readRoute, session(a), 200, quiet)); got != "WAITING_USER" {
		t.Fatal(got)
	}
	r.sweep(t, now.Add(31*day))
	if got := reportStatus(r.post(t, readRoute, session(a), 200, quiet)); got != "CLOSED" {
		t.Fatal(got)
	}
	// Files leave thirty days after closing, the text after a year.
	r.sweep(t, now.Add(8*day+29*day))
	r.get(t, link, nil, 200)
	r.sweep(t, now.Add(8*day+31*day))
	if got := r.post(t, statusRoute, session(a), 200, picture); got["state"] != "REMOVED" {
		t.Fatalf("aged file %v", got)
	}
	r.get(t, link, nil, 404)
	if !r.objectGone(t, key) || !r.objectGone(t, copyKey) {
		t.Error("the bytes of a removed file are still stored")
	}
	// A file of a report that stays open leaves after 180 days.
	kept := r.upload(t, a, "PICTURE", syntheticPicture(t))
	r.process(t)
	open := reportID(r.post(t, reportsRoute, session(a, newReport(operationID(t), "Ainda aberto", kept)), 201))
	_, keptCopy := r.storedKeys(t, kept)
	r.sweep(t, now.Add(179*day))
	if got := r.post(t, statusRoute, session(a), 200, kept); got["state"] != "READY" {
		t.Fatalf("young file %v", got)
	}
	r.sweep(t, now.Add(181*day))
	if got := r.post(t, statusRoute, session(a), 200, kept); got["state"] != "REMOVED" || got["thumbnail_url"] != nil {
		t.Fatalf("old file of an open report %v", got)
	}
	if !r.objectGone(t, keptCopy) {
		t.Error("the small copy of an old file is still stored")
	}
	r.exec(t, `DELETE FROM helpdesk_reports WHERE id=$1`, open)

	r.sweep(t, now.Add(31*day+366*day)) // a year after the last one closed
	r.post(t, readRoute, session(a), 404, withFile)
	if n := r.count(t, `SELECT (SELECT count(*) FROM helpdesk_reports)+(SELECT count(*) FROM helpdesk_messages)+(SELECT count(*) FROM helpdesk_files)+(SELECT count(*) FROM helpdesk_purge)+(SELECT count(*) FROM helpdesk_web_codes)+(SELECT count(*) FROM helpdesk_web_sessions)`); n != 0 {
		t.Errorf("%d rows left after a year", n)
	}
}

func (r *helpdeskRig) accountDeletion(t *testing.T) {
	accountID, a := r.account(t)
	picture := r.upload(t, a, "PICTURE", syntheticPicture(t))
	r.process(t)
	r.post(t, reportsRoute, session(a, newReport(operationID(t), "Antes de excluir", picture)), 201)
	code := r.post(t, codesRoute, session(a), 201)["code"].(string)
	token := r.post(t, sessionsRoute, map[string]any{"code": code}, 201)["helpdesk_token"].(string)
	r.post(t, codesRoute, session(a), 201)
	key, copyKey := r.storedKeys(t, picture)
	if r.objectGone(t, key) || r.objectGone(t, copyKey) {
		t.Fatal("no stored object to remove")
	}

	raw, _ := json.Marshal(session(a))
	r.h.call(r.h.req(http.MethodPost, "/v1/accounts/deletion", raw), 200)
	for _, table := range []string{"helpdesk_reports", "helpdesk_messages", "helpdesk_files", "helpdesk_web_codes", "helpdesk_web_sessions"} {
		if n := r.count(t, `SELECT count(*) FROM `+table+` WHERE account_id=$1`, accountID); n != 0 {
			t.Errorf("%s keeps %d rows of a deleted account", table, n)
		}
	}
	r.post(t, listRoute, map[string]any{"helpdesk_token": token}, 401)
	r.post(t, listRoute, session(a), 401)
	r.sweep(t, time.Now().Add(time.Minute))
	if !r.objectGone(t, key) || !r.objectGone(t, copyKey) {
		t.Error("the stored file of a deleted account remains")
	}
}

// atOnce sends every request together and counts the answers by status.
func (r *helpdeskRig) atOnce(t *testing.T, requests []*http.Request) (map[int]int, []string) {
	t.Helper()
	var group sync.WaitGroup
	var guard sync.Mutex
	statuses, bodies := map[int]int{}, make([]string, len(requests))
	start := make(chan struct{})
	for i, request := range requests {
		group.Go(func() {
			<-start
			response, err := r.h.client.Do(request)
			if err != nil {
				t.Error(err)
				return
			}
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)
			guard.Lock()
			defer guard.Unlock()
			statuses[response.StatusCode]++
			bodies[i] = string(body)
		})
	}
	close(start)
	group.Wait()
	return statuses, bodies
}

func (r *helpdeskRig) posts(t *testing.T, count int, path string, body func() map[string]any) []*http.Request {
	t.Helper()
	out := make([]*http.Request, count)
	for i := range out {
		raw, err := json.Marshal(body())
		if err != nil {
			t.Fatal(err)
		}
		out[i] = r.h.req(http.MethodPost, path, raw)
	}
	return out
}

func (r *helpdeskRig) concurrentLimits(t *testing.T) {
	_, a := r.account(t)
	got, _ := r.atOnce(t, r.posts(t, 8, reportsRoute, func() map[string]any {
		return session(a, newReport(operationID(t), "Todos juntos"))
	}))
	if got[201] != 3 || got[409] != 5 {
		t.Errorf("open reports: %v", got)
	}

	_, b := r.account(t)
	token := operationID(t)
	got, bodies := r.atOnce(t, r.posts(t, 6, reportsRoute, func() map[string]any { return session(b, newReport(token, "Mesmo envio")) }))
	ids := map[string]bool{}
	for _, body := range bodies {
		if got[201] == 6 {
			ids[reportID(decoded(t, []byte(body)))] = true
		}
	}
	if got[201] != 6 || len(ids) != 1 {
		t.Errorf("one send repeated: %v, %d reports", got, len(ids))
	}

	var id string
	for value := range ids {
		id = value
	}
	for range 25 {
		r.post(t, messagesRoute, session(b, reply(operationID(t), "antes")), 201, id)
	}
	got, _ = r.atOnce(t, r.posts(t, 8, filled(messagesRoute, id), func() map[string]any { return session(b, reply(operationID(t), "juntas")) }))
	if got[201] != 4 || got[429] != 4 {
		t.Errorf("messages in one hour: %v", got)
	}

	// Two recordings wait for bytes at a time, and a hundred mebibytes pass in
	// one day.
	uploader, c := r.account(t)
	for _, granted := range []int{2, 2, 1} {
		got, _ = r.atOnce(t, r.posts(t, 8, filesRoute, func() map[string]any {
			return session(c, map[string]any{"client_token": operationID(t), "kind": "RECORDING", "bytes": 20 << 20, "sha256": strings.Repeat("a", 64)})
		}))
		if got[201] != granted || got[429] != 8-granted {
			t.Errorf("bytes at once: %v, want %d", got, granted)
		}
		r.exec(t, `UPDATE helpdesk_files SET state = 'UPLOADED' WHERE account_id = $1`, uploader)
	}

	_, d := r.account(t)
	for range 15 {
		r.post(t, filesRoute, session(d, declaration(operationID(t), "RECORDING", []byte("x"))), 201)
	}
	got, _ = r.atOnce(t, r.posts(t, 9, filesRoute, func() map[string]any {
		return session(d, declaration(operationID(t), "RECORDING", []byte("x")))
	}))
	if got[201] != 5 || got[429] != 4 {
		t.Errorf("reservations in one hour: %v", got)
	}

	// A code opens one session, whoever arrives first.
	code := r.post(t, codesRoute, session(a), 201)["code"].(string)
	got, _ = r.atOnce(t, r.posts(t, 6, sessionsRoute, func() map[string]any { return map[string]any{"code": code} }))
	if got[201] != 1 || got[401] != 5 {
		t.Errorf("one code: %v", got)
	}

	// The budget of all reports holds across accounts.
	held, err := qhelpdesk.New(r.f.Admin).HeldBytes(t.Context(), qhelpdesk.HeldBytesParams{
		PictureBytes: helpdeskdomain.MaxPictureBytes, Now: pgtype.Timestamptz{Time: time.Now(), Valid: true}})
	if err != nil {
		t.Fatal(err)
	}
	service := &helpdeskapp.Service{Store: helpdeskpg.Store{Pool: r.worker}, Objects: helpdeskpg.Objects{Config: r.bucket},
		Secret: []byte(strings.Repeat("synthetic", 8)), NewID: newUUID, Budget: held + 40<<20}
	owners := []string{}
	for range 4 {
		owner, _ := r.account(t)
		owners = append(owners, owner)
	}
	errs := make([]error, len(owners))
	var group sync.WaitGroup
	for i, owner := range owners {
		group.Go(func() {
			token, _ := newUUID()
			_, errs[i] = service.Reserve(context.Background(), owner, helpdeskapp.Declaration{
				ClientToken: token, Kind: "RECORDING", Bytes: 20 << 20, SHA256: strings.Repeat("a", 64)})
		})
	}
	group.Wait()
	stored, full := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			stored++
		case errors.Is(err, helpdeskapp.ErrStorageFull):
			full++
		default:
			t.Error(err)
		}
	}
	if stored != 2 || full != 2 {
		t.Errorf("budget: %d stored, %d refused", stored, full)
	}
	// Over the budget, text still works.
	r.post(t, reportsRoute, session(d, newReport(operationID(t), "Sem anexos")), 201)
}

// SRV-03: a request reads from storage only what it answers with.
func (r *helpdeskRig) filesAreStreamed(t *testing.T) {
	_, a := r.account(t)
	recording := syntheticRecording(t)
	video := r.upload(t, a, "RECORDING", recording)
	r.process(t)
	r.post(t, reportsRoute, session(a, newReport(operationID(t), "Leitura em partes", video)), 201)
	link := r.post(t, linkRoute, session(a), 200, video)["url"].(string)
	_, whole := r.get(t, link, nil, 200)
	size := len(whole)
	r.storage.processed()

	for asked, want := range map[string][]byte{
		"bytes=4-11": whole[4:12], "bytes=-4": whole[size-4:], fmt.Sprintf("bytes=%d-", size-6): whole[size-6:],
		fmt.Sprintf("bytes=8-%d", size+100): whole[8:],
	} {
		response, piece := r.get(t, link, map[string]string{"Range": asked}, 206)
		if !bytes.Equal(piece, want) {
			t.Fatalf("%s answered %d bytes, want %d", asked, len(piece), len(want))
		}
		if !strings.HasSuffix(response.Header.Get("Content-Range"), fmt.Sprintf("/%d", size)) {
			t.Errorf("%s: Content-Range %q", asked, response.Header.Get("Content-Range"))
		}
		if reads := r.storage.processed(); len(reads) != 1 || reads[0].bytes != int64(len(want)) || reads[0].asked == "" {
			t.Errorf("%s: storage was asked %+v", asked, reads)
		}
	}
	response, _ := r.get(t, link, map[string]string{"Range": fmt.Sprintf("bytes=%d-", size)}, 416)
	if got := response.Header.Get("Content-Range"); got != fmt.Sprintf("bytes */%d", size) {
		t.Errorf("Content-Range %q", got)
	}
	if reads := r.storage.processed(); len(reads) != 0 {
		t.Errorf("a range outside the file read %+v", reads)
	}
	// Without a validator to compare, a conditional range is the whole file.
	for _, header := range []map[string]string{{"Range": "bytes=4-11", "If-Range": `"x"`}, {"Range": "items=1-2"}, {"Range": "bytes=9-2"}} {
		if _, got := r.get(t, link, header, 200); !bytes.Equal(got, whole) {
			t.Errorf("%v: %d bytes", header, len(got))
		}
	}
}

// slowPart starts sending a part and holds its last byte until released.
func (r *helpdeskRig) slowPart(t *testing.T, url string, length int, release <-chan struct{}, status chan<- int) {
	t.Helper()
	body, writer := io.Pipe()
	req := r.h.req(http.MethodPut, url, nil)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Body, req.ContentLength, req.GetBody = body, int64(length), nil
	go func() {
		_, _ = writer.Write(make([]byte, length-1))
		<-release
		_, _ = writer.Write([]byte{0})
		_ = writer.Close()
	}()
	go func() {
		response, err := r.h.client.Do(req)
		if err != nil {
			status <- 0
			return
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
		status <- response.StatusCode
	}()
}

// SRV-01 and OPS-02: a part that is still arriving keeps one of many places,
// and one account holds only two of them.
func (r *helpdeskRig) oneSenderCannotTakeEveryPlace(t *testing.T) {
	_, a := r.account(t)
	_, b := r.account(t)
	reserve := func(proof map[string]any) []any {
		return r.post(t, filesRoute, session(proof, map[string]any{"client_token": operationID(t), "kind": "RECORDING",
			"bytes": 8 << 20, "sha256": strings.Repeat("a", 64)}), 201)["parts"].([]any)
	}
	mine := reserve(a)
	release, answers := make(chan struct{}), make(chan int, len(mine))
	const sent = 6
	for _, item := range mine[:sent] {
		r.slowPart(t, item.(map[string]any)["url"].(string), 1<<20, release, answers)
	}
	// The ones over the account's share are refused at once.
	refused := 0
	deadline := time.After(10 * time.Second)
	for refused < sent-2 {
		select {
		case status := <-answers:
			if status != http.StatusServiceUnavailable {
				t.Fatalf("a part over the share answered %d", status)
			}
			refused++
		case <-deadline:
			t.Fatalf("%d parts refused, want %d", refused, sent-2)
		}
	}
	// Another account sends while they are still arriving.
	other := reserve(b)
	r.putPart(t, other[0].(map[string]any)["url"].(string), make([]byte, 1<<20), "application/octet-stream", 204)
	close(release)
	for range 2 {
		if status := <-answers; status != http.StatusNoContent {
			t.Errorf("a slow part answered %d", status)
		}
	}
	r.exec(t, `DELETE FROM helpdesk_files`)
}

// SRV-02, OPS-03 and SRV-04: what is only declared holds room for a short
// time, per account and in all.
func (r *helpdeskRig) reservationsWithoutBytesLetGo(t *testing.T) {
	r.exec(t, `DELETE FROM helpdesk_files`)
	now := time.Now()
	clock := func() time.Time { return now }
	service := func(budget int64) *helpdeskapp.Service {
		return &helpdeskapp.Service{Store: helpdeskpg.Store{Pool: r.worker}, Objects: helpdeskpg.Objects{Config: r.bucket},
			Secret: []byte(strings.Repeat("synthetic", 8)), NewID: newUUID, Budget: budget, Clock: clock}
	}
	declare := func(budget int64, account, kind string, size int64, token string) (helpdeskapp.Upload, error) {
		if token == "" {
			token, _ = newUUID()
		}
		return service(budget).Reserve(t.Context(), account, helpdeskapp.Declaration{
			ClientToken: token, Kind: kind, Bytes: size, SHA256: strings.Repeat("a", 64)})
	}
	want := func(what string, err, refusal error) {
		t.Helper()
		if !errors.Is(err, refusal) {
			t.Errorf("%s: %v, want %v", what, err, refusal)
		}
	}
	const room = int64(5 << 30)

	// Forty mebibytes of one account wait for bytes at a time, whoever asks.
	a, _ := r.account(t)
	results := make([]error, 4)
	var group sync.WaitGroup
	for i := range results {
		group.Go(func() { _, results[i] = declare(room, a, "RECORDING", 20<<20, "") })
	}
	group.Wait()
	granted := 0
	for _, err := range results {
		if err == nil {
			granted++
		} else {
			want("over the share", err, helpdeskapp.ErrStorageFull)
		}
	}
	if granted != 2 {
		t.Errorf("%d reservations of 20 MiB wait at once", granted)
	}
	now = now.Add(31 * time.Minute)
	if _, err := declare(room, a, "RECORDING", 20<<20, ""); err != nil {
		t.Errorf("after the others lapsed: %v", err)
	}

	// The room of all reports is free again once a reservation lapses, and the
	// bytes it declared still count for its account that day.
	r.exec(t, `DELETE FROM helpdesk_files`)
	b, _ := r.account(t)
	c, _ := r.account(t)
	token, _ := newUUID()
	first, err := declare(20<<20, b, "RECORDING", 20<<20, token)
	if err != nil {
		t.Fatal(err)
	}
	_, err = declare(20<<20, c, "RECORDING", 20<<20, "")
	want("a full budget", err, helpdeskapp.ErrStorageFull)
	now = now.Add(31 * time.Minute)
	second, err := declare(20<<20, c, "RECORDING", 20<<20, "")
	if err != nil {
		t.Fatalf("a lapsed reservation kept its room: %v", err)
	}
	// Sending the token again is a new reservation, under the same limits.
	_, err = declare(20<<20, b, "RECORDING", 20<<20, token)
	want("renewed into a full budget", err, helpdeskapp.ErrStorageFull)
	renewed, err := declare(room, b, "RECORDING", 20<<20, token)
	if err != nil || renewed.FileID == first.FileID || renewed.Parts[0].URL == "" {
		t.Fatalf("renewal %v %+v", err, renewed)
	}
	if n := r.count(t, `SELECT count(*) FROM helpdesk_files WHERE account_id=$1`, b); n != 2 {
		t.Errorf("%d rows of the account count toward its day", n)
	}

	// A part keeps the room for two hours.
	now = time.Now()
	r.exec(t, `DELETE FROM helpdesk_files`)
	partial, err := declare(20<<20, b, "RECORDING", 20<<20, "")
	if err != nil {
		t.Fatal(err)
	}
	r.putPart(t, partial.Parts[0].URL, make([]byte, 1<<20), "application/octet-stream", 204)
	now = now.Add(31 * time.Minute)
	_, err = declare(20<<20, c, "RECORDING", 20<<20, "")
	want("an upload under way", err, helpdeskapp.ErrStorageFull)
	objects := helpdeskpg.Objects{Config: r.bucket}
	part := func() error {
		_, err := objects.Part(t.Context(), partial.FileID, 0, 1<<20)
		return err
	}
	r.sweep(t, now)
	if err := part(); err != nil {
		t.Errorf("the sweep took the part of an upload under way: %v", err)
	}
	now = now.Add(2 * time.Hour)
	if _, err := declare(20<<20, c, "RECORDING", 20<<20, ""); err != nil {
		t.Errorf("an abandoned upload kept its room: %v", err)
	}
	// Its part no longer counts, so it leaves the storage.
	r.sweep(t, now)
	want("the part of a lapsed reservation", part(), helpdeskapp.ErrNotFound)
	if n := r.count(t, `SELECT count(*) FROM helpdesk_files WHERE id=$1 AND received_mask=0`, partial.FileID); n != 1 {
		t.Errorf("the lapsed row still says it has parts")
	}
	// A lapsed reservation takes no more bytes.
	lapsed, err := declare(room, b, "RECORDING", 20<<20, "")
	if err != nil {
		t.Fatal(err)
	}
	r.exec(t, `UPDATE helpdesk_files SET held_until = now() - interval '1 second' WHERE id=$1`, lapsed.FileID)
	r.putPart(t, lapsed.Parts[0].URL, make([]byte, 1<<20), "application/octet-stream", 409)

	// A picture counts as the largest one until it is processed, so that
	// processing never goes over a limit.
	now = time.Now()
	r.exec(t, `DELETE FROM helpdesk_files`)
	if _, err := declare(4<<20, a, "PICTURE", 1, ""); err != nil {
		t.Fatal(err)
	}
	_, err = declare(4<<20, c, "PICTURE", 1, "")
	want("a second picture in four mebibytes", err, helpdeskapp.ErrStorageFull)
	_ = second
	r.exec(t, `DELETE FROM helpdesk_files`)
}

// OPS-06: a processing job that used every attempt runs again when its owner
// sends the file once more.
func (r *helpdeskRig) deadProcessingRunsAgain(t *testing.T) {
	_, a := r.account(t)
	picture := syntheticPicture(t)
	token := operationID(t)
	reserved := r.post(t, filesRoute, session(a, declaration(token, "PICTURE", picture)), 201)
	r.sendParts(t, reserved, picture)
	id := reserved["file_id"].(string)
	r.post(t, completeRoute, session(a), 202, id)
	die := func() {
		r.exec(t, `UPDATE job_queue SET status='dead', attempts=5 WHERE dedupe_key='helpdesk-process:'||$1`, id)
	}
	queued := func() int {
		return r.count(t, `SELECT count(*) FROM job_queue WHERE dedupe_key='helpdesk-process:'||$1 AND status='queued' AND attempts=0`, id)
	}

	die()
	got, _ := r.atOnce(t, r.posts(t, 6, filled(completeRoute, id), func() map[string]any { return session(a) }))
	if got[202] != 6 || queued() != 1 {
		t.Errorf("sent again: %v, %d queued", got, queued())
	}
	// The same through a repeated reservation, as a client that lost the
	// answer does.
	die()
	if again := r.post(t, filesRoute, session(a, declaration(token, "PICTURE", picture)), 201); again["state"] != "UPLOADED" || queued() != 1 {
		t.Errorf("reserved again: %v, %d queued", again, queued())
	}
	r.process(t)
	if state := r.post(t, statusRoute, session(a), 200, id)["state"]; state != "READY" {
		t.Errorf("state %v", state)
	}
}

// hotQueries are the statements that run for a person waiting or on a timer.
var hotQueries = []string{
	"ReportByToken", "CountOpenReports", "RecentReports", "RecentOwnerMessages", "OwnerReport", "ListReports", "MessageByToken",
	"ReportMessages", "ReportFiles", "CountReportFiles", "FileByToken", "OwnerFile", "AccountUploads", "HeldBytes", "DuePurge",
	"CloseQuietReports", "ExpireUploads", "RemoveAgedFiles", "RemoveClosedFiles", "DeleteOldReports", "DeleteExpiredCodes",
	"DeleteExpiredSessions", "CodeAccount", "SessionAccount", "SupportQueue", "CountWaitingSupport", "ReleaseLapsedUploads",
}

// Over a few years of history the planner must reach these statements' rows
// through an index, never by reading a whole helpdesk table.
func (r *helpdeskRig) hotQueriesUseAnIndex(t *testing.T) {
	r.exec(t, `DELETE FROM helpdesk_files`)
	r.exec(t, `DELETE FROM helpdesk_reports`)
	r.exec(t, `DELETE FROM helpdesk_purge`)
	for _, seed := range []string{
		`INSERT INTO accounts (id, alias, status) SELECT md5('a'||n)::uuid, 'plan-'||n, 'active' FROM generate_series(1, 4000) n`,
		`INSERT INTO helpdesk_reports (id, account_id, client_token, request_sha256, category, subject, status, created_at, status_changed_at, last_message_at, closed_at)
		 SELECT md5('r'||n)::uuid, md5('a'||(n % 4000 + 1))::uuid, md5('t'||n)::uuid, sha256('x'), 'OTHER', 'Synthetic subject',
		   CASE WHEN n % 100 = 0 THEN 'WAITING_SUPPORT' WHEN n % 100 = 1 THEN 'WAITING_USER' WHEN n % 100 = 2 THEN 'RESOLVED' ELSE 'CLOSED' END,
		   at, at, at, CASE WHEN n % 100 > 2 THEN at END
		 FROM generate_series(1, 20000) n, LATERAL (SELECT now() - (n % 500) * interval '1 day' AS at) t`,
		`INSERT INTO helpdesk_messages (id, report_id, account_id, author, client_token, request_sha256, body, created_at)
		 SELECT md5('m'||r.id||g)::uuid, r.id, r.account_id, 'OWNER', md5('k'||r.id||g)::uuid, sha256('x'), 'synthetic', r.created_at
		 FROM helpdesk_reports r, generate_series(1, 3) g`,
		`INSERT INTO helpdesk_files (id, account_id, report_id, message_id, client_token, kind, declared_bytes, declared_sha256, state, final_key, final_bytes, created_at, held_until)
		 SELECT md5('f'||m.id)::uuid, m.account_id, m.report_id, m.id, md5('c'||m.id)::uuid, 'PICTURE', 100, repeat('a', 64),
		   CASE WHEN ready THEN 'READY' ELSE 'REMOVED' END, CASE WHEN ready THEN 'helpdesk/'||m.id END, 100, m.created_at, m.created_at
		 FROM (SELECT *, created_at > now() - interval '20 days' AS ready FROM helpdesk_messages) m`,
		`INSERT INTO helpdesk_purge (object_key, due_at) SELECT 'plan/'||n, now() + (n - 50) * interval '1 hour' FROM generate_series(1, 20000) n`,
		`INSERT INTO helpdesk_web_codes (code_sha256, account_id, created_at, expires_at)
		 SELECT encode(sha256(('c'||n)::bytea), 'hex'), md5('a'||n)::uuid, now(), now() + (n - 20) * interval '1 minute' FROM generate_series(1, 4000) n`,
		`INSERT INTO helpdesk_web_sessions (token_sha256, account_id, created_at, expires_at)
		 SELECT encode(sha256(('s'||n)::bytea), 'hex'), md5('a'||n)::uuid, now(), now() + (n - 20) * interval '1 minute' FROM generate_series(1, 4000) n`,
		`ANALYZE`,
	} {
		r.exec(t, seed)
	}
	source, err := os.ReadFile("../../db/queries/helpdesk/queries.sql")
	if err != nil {
		t.Fatal(err)
	}
	queries := map[string]string{}
	for _, block := range strings.Split(string(source), "-- name: ")[1:] {
		header, body, _ := strings.Cut(block, "\n")
		queries[strings.Fields(header)[0]] = strings.TrimSpace(body)
	}
	var account, report string
	if err := r.f.Admin.QueryRow(t.Context(), `SELECT account_id::text, id::text FROM helpdesk_reports WHERE status='WAITING_SUPPORT' LIMIT 1`).Scan(&account, &report); err != nil {
		t.Fatal(err)
	}
	// Values as the module binds them: the cutoffs of the sweep select the few
	// rows that have just become due.
	ago := func(d time.Duration) string { return "'" + time.Now().Add(-d).UTC().Format(time.RFC3339) + "'" }
	day := 24 * time.Hour
	values := map[string]string{
		"account_id": "'" + account + "'", "report_id": "'" + report + "'", "id": "'" + report + "'", "ids": "ARRAY['" + report + "']",
		"client_token": "'" + report + "'", "token_sha256": "'" + strings.Repeat("a", 64) + "'", "code_sha256": "'" + strings.Repeat("a", 64) + "'",
		"since": ago(time.Hour), "hour_ago": ago(time.Hour), "day_ago": ago(day), "now": ago(0), "status": "'WAITING_SUPPORT'", "batch": "100",
		"after_at": "'infinity'", "after_id": "'ffffffff-ffff-ffff-ffff-ffffffffffff'", "resolved_before": ago(495 * day),
		"waiting_before": ago(495 * day), "before": ago(498 * day), "picture_bytes": "3145728",
	}
	named := regexp.MustCompile(`@([a-z0-9_]+)`)
	for _, name := range hotQueries {
		sql, ok := queries[name]
		if !ok {
			t.Errorf("no query %s", name)
			continue
		}
		own := map[string]string{}
		switch name {
		case "SupportQueue":
			own["after_at"], own["after_id"] = "'-infinity'", "'00000000-0000-0000-0000-000000000000'"
		case "ExpireUploads", "RemoveAgedFiles":
			own["before"] = ago(499 * day)
		}
		sql = named.ReplaceAllStringFunc(strings.TrimSuffix(sql, ";"), func(word string) string {
			if value, ok := own[word[1:]]; ok {
				return value
			}
			value, ok := values[word[1:]]
			if !ok {
				t.Fatalf("%s: no value for %s", name, word)
			}
			return value
		})
		rows, err := r.f.Admin.Query(t.Context(), "EXPLAIN "+sql)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var plan strings.Builder
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			plan.WriteString(line + "\n")
		}
		if err := rows.Err(); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if strings.Contains(plan.String(), "Seq Scan on helpdesk_") {
			t.Errorf("%s reads a whole table:\n%s", name, plan.String())
		}
	}
}

// The help reports stay off without private storage, and with it until the
// release switches them on (B-BR-HELP).
func TestHelpdeskAnswersUnavailableUntilItIsSetUp(t *testing.T) {
	storage := []string{"ANPFUEL_R2_ENDPOINT=http://127.0.0.1:9", "ANPFUEL_R2_BUCKET=unused",
		"ANPFUEL_R2_ACCESS_KEY_ID=synthetic", "ANPFUEL_R2_SECRET_ACCESS_KEY=synthetic-secret"}
	for name, environment := range map[string][]string{
		"without storage":          {"ANPFUEL_HELPDESK_ENABLED=true"},
		"with the switch unset":    storage,
		"with the switch at false": append([]string{"ANPFUEL_HELPDESK_ENABLED=false"}, storage...),
	} {
		t.Run(name, func(t *testing.T) {
			f := orgtest.New(t)
			role, secret := f.ProvisionScriptRole(t)
			h, _ := startAPIProcess(t, runtimeLogin{role: role, secret: secret}.dsn(t, f.AdminDSN), environment...)
			r := &helpdeskRig{t: t, h: h, f: f, contract: contractDocument(t)}
			_, a := h.accountLogin("help" + syntheticHex(t, 6))
			for path, body := range map[string]map[string]any{
				reportsRoute: session(a, newReport(operationID(t), "Sem atendimento")),
				listRoute:    session(a),
				filesRoute:   session(a, declaration(operationID(t), "PICTURE", []byte("x"))),
				codesRoute:   session(a),
			} {
				if got := errorCode(r.post(t, path, body, 503)); got != "helpdesk.unavailable" {
					t.Error(path, got)
				}
			}
			// The rest of the account keeps working.
			raw, _ := json.Marshal(session(a))
			h.call(h.req(http.MethodPost, "/v1/notifications/list", raw), 200)
		})
	}
}

// storedKeys names the two objects of a ready picture.
func (r *helpdeskRig) storedKeys(t *testing.T, fileID string) (file, small string) {
	t.Helper()
	if err := r.f.Admin.QueryRow(t.Context(), `SELECT final_key, thumbnail_key FROM helpdesk_files WHERE id=$1`, fileID).Scan(&file, &small); err != nil {
		t.Fatal(err)
	}
	return file, small
}

// B-BR-HELP-06: the owner's list, the report and the support queue say who
// wrote last and how that message starts, on one line.
func (r *helpdeskRig) summariesShowTheLastMessage(t *testing.T) {
	r.exec(t, `DELETE FROM helpdesk_files`)
	r.exec(t, `DELETE FROM helpdesk_reports`)
	_, a := r.account(t)
	owner := r.signIn(t, r.ownerKey)
	says := func(where string, summary any, author, preview string) {
		t.Helper()
		got := summary.(map[string]any)
		if got["last_message_author"] != author || got["last_message_preview"] != preview {
			t.Errorf("%s: %v %q, want %s %q", where, got["last_message_author"], got["last_message_preview"], author, preview)
		}
	}
	both := func(status, author, preview string) {
		t.Helper()
		says("list", r.post(t, listRoute, session(a), 200)["items"].([]any)[0], author, preview)
		queue, raw := r.panel(t, owner, "GET", queueRoute, queueRoute+"?status="+status, operationID(t), nil, 200)
		if len(queue["items"].([]any)) != 1 {
			t.Fatalf("queue %s", raw)
		}
		says("queue", queue["items"].([]any)[0], author, preview)
	}

	body := newReport(operationID(t), "Última mensagem")
	body["body"] = "  Abri o mapa.\n\n\nNada   aparece.\t "
	created := r.post(t, reportsRoute, session(a, body), 201)
	id := reportID(created)
	says("new report", created["report"], "OWNER", "Abri o mapa. Nada aparece.")
	both("WAITING_SUPPORT", "OWNER", "Abri o mapa. Nada aparece.")

	sent, long := operationID(t), strings.Repeat("x", 119)+"\n🚗 fim"
	says("reply", r.post(t, messagesRoute, session(a, reply(sent, long)), 201, id)["report"], "OWNER", strings.Repeat("x", 119))
	says("resent reply", r.post(t, messagesRoute, session(a, reply(sent, long)), 201, id)["report"], "OWNER", strings.Repeat("x", 119))
	both("WAITING_SUPPORT", "OWNER", strings.Repeat("x", 119))

	answer := map[string]any{"reason": "atendimento do chamado", "body": strings.Repeat("é🚗", 100), "resolve": false}
	r.panel(t, owner, "POST", answerRoute, filled(answerRoute, id), operationID(t), answer, 200)
	both("WAITING_USER", "SUPPORT", strings.Repeat("é🚗", 60))
	says("read", r.post(t, readRoute, session(a), 200, id)["report"], "SUPPORT", strings.Repeat("é🚗", 60))
	says("closed", r.post(t, closeRoute, session(a), 200, id)["report"], "SUPPORT", strings.Repeat("é🚗", 60))
}

// phonePicture has the shape of a screenshot of a phone.
func phonePicture(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1080, 2400))
	for x := range 1080 {
		for y := range 2400 {
			img.SetRGBA(x, y, color.RGBA{uint8(x / 5), uint8(y / 10), 128, 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func smallCopyOf(file any) string {
	address, _ := file.(map[string]any)["thumbnail_url"].(string)
	return address
}

// attached lists the files of every message of a report.
func attached(report map[string]any) []any {
	var out []any
	for _, item := range report["messages"].([]any) {
		out = append(out, item.(map[string]any)["files"].([]any)...)
	}
	return out
}

// B-BR-HELP-03/04: a ready picture has a small copy that its owner alone is
// offered, on an address that opens that copy and nothing else.
func (r *helpdeskRig) picturesHaveASmallCopy(t *testing.T) {
	_, a := r.account(t)
	picture := r.upload(t, a, "PICTURE", phonePicture(t))
	other := r.upload(t, a, "PICTURE", syntheticPicture(t))
	video := r.upload(t, a, "RECORDING", syntheticRecording(t))
	if got := r.post(t, statusRoute, session(a), 200, picture); got["thumbnail_url"] != nil {
		t.Fatalf("a picture that is not processed %v", got)
	}
	r.process(t)
	small := smallCopyOf(r.post(t, statusRoute, session(a), 200, picture))
	if !strings.HasPrefix(small, "/v1/helpdesk/content/"+picture+"?") || !strings.HasSuffix(small, "&variant=thumbnail") {
		t.Fatalf("address of the small copy %q", small)
	}
	if got := r.post(t, completeRoute, session(a), 202, picture); smallCopyOf(got) == "" {
		t.Errorf("complete of a ready picture %v", got)
	}
	if got := r.post(t, statusRoute, session(a), 200, video); got["thumbnail_url"] != nil {
		t.Errorf("a recording %v", got)
	}

	created := r.post(t, reportsRoute, session(a, newReport(operationID(t), "Com miniaturas", picture, video)), 201)
	id := reportID(created)
	answers := []map[string]any{created, r.post(t, readRoute, session(a), 200, id),
		r.post(t, messagesRoute, session(a, reply(operationID(t), "Mais uma.", other)), 201, id), r.post(t, closeRoute, session(a), 200, id)}
	for _, answer := range answers {
		for _, item := range attached(answer) {
			if item := item.(map[string]any); (smallCopyOf(item) != "") != (item["kind"] == "PICTURE") {
				t.Errorf("small copy of %v", item)
			}
		}
	}

	response, served := r.get(t, small, nil, 200)
	for header, want := range map[string]string{"Content-Type": "image/jpeg", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store",
		"Content-Security-Policy": "default-src 'none'; sandbox", "Cross-Origin-Resource-Policy": "same-origin",
		"Content-Disposition": `inline; filename="arquivo.jpg"`} {
		if got := response.Header.Get(header); got != want {
			t.Errorf("%s: %q", header, got)
		}
	}
	size, err := jpeg.DecodeConfig(bytes.NewReader(served))
	if err != nil || size.Width != 144 || size.Height != 320 || len(served) > helpdeskdomain.MaxThumbnailBytes {
		t.Fatalf("small copy %dx%d, %d bytes, %v", size.Width, size.Height, len(served), err)
	}
	if _, piece := r.get(t, small, map[string]string{"Range": "bytes=0-1"}, 206); !bytes.Equal(piece, served[:2]) {
		t.Errorf("range of the small copy %x", piece)
	}

	// The address opens the small copy of that file, and nothing else.
	whole := r.post(t, linkRoute, session(a), 200, picture)["url"].(string)
	address, err := url.Parse(small)
	if err != nil {
		t.Fatal(err)
	}
	forged := address.Query()
	forged.Set("token", tampered(forged.Get("token")))
	for name, forbidden := range map[string]string{
		"another signature":          address.Path + "?" + forged.Encode(),
		"as the file":                strings.TrimSuffix(small, "&variant=thumbnail"),
		"the file as the small copy": whole + "&variant=thumbnail",
		"a variant nobody defines":   whole + "&variant=original",
		"an empty variant":           whole + "&variant=",
		"the small copy of another":  strings.Replace(small, picture, other, 1),
	} {
		if response, _ := r.get(t, forbidden, nil, 403); response.Header.Get("Cache-Control") != "no-store" {
			t.Error(name)
		}
	}

	// Gone with its file, although the address has not expired.
	file, copyKey := r.storedKeys(t, picture)
	r.sweep(t, time.Now().Add(31*24*time.Hour))
	r.get(t, small, nil, 404)
	if got := r.post(t, statusRoute, session(a), 200, picture); got["state"] != "REMOVED" || got["thumbnail_url"] != nil {
		t.Errorf("removed picture %v", got)
	}
	if !r.objectGone(t, file) || !r.objectGone(t, copyKey) {
		t.Error("the bytes of a removed picture are still stored")
	}
}

// B-BR-HELP-05: the most pictures one account can send in an hour, 20, show
// their small copies two at a time within the download shares and the allowance
// of one client address, also when the report is opened twice in a row. The
// allowances are on as deployed.
func TestHelpdeskLoadsTwentySmallCopiesTwoAtATime(t *testing.T) {
	r := newHelpdeskRig(t, "ANPFUEL_PUBLIC_READS_PER_SECOND=20")
	_, a := r.account(t)
	ids := make([]string, 20)
	for i := range ids {
		ids[i] = r.upload(t, a, "PICTURE", syntheticPicture(t))
	}
	r.process(t)
	id := reportID(r.post(t, reportsRoute, session(a, newReport(operationID(t), "Vinte imagens", ids[:5]...)), 201))
	for from := 5; from < len(ids); from += 5 {
		r.post(t, messagesRoute, session(a, reply(operationID(t), "Mais imagens.", ids[from:from+5]...)), 201, id)
	}
	for range 2 {
		files := attached(r.post(t, readRoute, session(a), 200, id))
		if len(files) != len(ids) {
			t.Fatalf("%d files", len(files))
		}
		requests := make(chan *http.Request, len(files))
		for _, item := range files {
			requests <- r.h.req(http.MethodGet, smallCopyOf(item), nil)
		}
		close(requests)
		statuses := make(chan int, len(files))
		var group sync.WaitGroup
		for range 2 {
			group.Go(func() {
				for request := range requests {
					response, err := r.h.client.Do(request)
					if err != nil {
						statuses <- 0
						continue
					}
					_, _ = io.Copy(io.Discard, response.Body)
					response.Body.Close()
					statuses <- response.StatusCode
				}
			})
		}
		group.Wait()
		close(statuses)
		got := map[int]int{}
		for status := range statuses {
			got[status]++
		}
		if got[200] != len(files) {
			t.Fatalf("small copies of one report: %v", got)
		}
	}
	// The allowance was on: one address that keeps asking is refused in the end.
	address := smallCopyOf(attached(r.post(t, readRoute, session(a), 200, id))[0])
	for range 400 {
		response, err := r.h.client.Do(r.h.req(http.MethodGet, address, nil))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode == http.StatusTooManyRequests {
			return
		}
		if response.StatusCode != http.StatusOK {
			t.Fatalf("status %d", response.StatusCode)
		}
	}
	t.Error("the allowance of one client address is off")
}
