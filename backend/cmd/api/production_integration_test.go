//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/auth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/profile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/jackc/pgx/v5"
)

func TestAPIHelperProcess(t *testing.T) {
	if os.Getenv("ANPFUEL_API_HELPER") != "1" {
		return
	}
	if limit := os.Getenv("ANPFUEL_TEST_MAX_REPLAY_AGE"); limit != "" {
		var err error
		if maxReplayAge, err = time.ParseDuration(limit); err != nil {
			t.Fatal(err)
		}
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
}

type apiHarness struct {
	t      *testing.T
	base   string
	client *http.Client
	conn   *pgx.Conn
	log    string // file with the output of the process
}
type apiKey struct {
	priv                  *ecdsa.PrivateKey
	fp, x, y, contributor string
}
type apiChallenge struct {
	ID    string `json:"challenge_id"`
	Nonce string `json:"nonce"`
}

// becomesReady waits like the probe of the cluster: a process is ready only with
// its nearby index loaded, tries again by itself and never waits longer than 20
// seconds for it.
func (h apiHarness) becomesReady() {
	h.t.Helper()
	for deadline := time.Now().Add(25 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		resp, err := h.client.Get(h.base + "/health/ready")
		if err != nil {
			h.t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("still not ready: %d", resp.StatusCode)
		}
	}
}

func (h apiHarness) call(req *http.Request, want int) map[string]any {
	h.t.Helper()
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatal(err)
	}
	if resp.StatusCode != want {
		h.t.Fatalf("%s %s: got %d want %d: %s", req.Method, req.URL.Path, resp.StatusCode, want, body)
	}
	if want >= 400 && resp.Header.Get("Cache-Control") != "no-store" {
		h.t.Error("error is cacheable")
	}
	var out map[string]any
	if len(body) > 0 && json.Unmarshal(body, &out) != nil {
		h.t.Fatalf("non-JSON response: %s", body)
	}
	return out
}
func (h apiHarness) req(method, path string, body []byte) *http.Request {
	h.t.Helper()
	req, err := http.NewRequest(method, h.base+path, bytes.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}
func (h apiHarness) challenge(fp, purpose string) apiChallenge {
	raw, _ := json.Marshal(map[string]string{"fingerprint": fp, "purpose": purpose})
	out := h.call(h.req("POST", "/v1/identity/challenges", raw), 201)
	return apiChallenge{out["challenge_id"].(string), out["nonce"].(string)}
}
func newAPIKey(t *testing.T) apiKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	x := base64.RawURLEncoding.EncodeToString(k.X.FillBytes(make([]byte, 32)))
	y := base64.RawURLEncoding.EncodeToString(k.Y.FillBytes(make([]byte, 32)))
	fp, err := profile.Thumbprint(x, y)
	if err != nil {
		t.Fatal(err)
	}
	return apiKey{priv: k, fp: fp, x: x, y: y}
}
func signAPI(t *testing.T, key apiKey, lines []string) string {
	t.Helper()
	sum := sha512.Sum512([]byte(strings.Join(lines, "\n")))
	r, s, err := ecdsa.Sign(rand.Reader, key.priv, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...))
}
func publicAPIKey(k apiKey) map[string]string {
	return map[string]string{"kty": "EC", "crv": "P-256", "x": k.x, "y": k.y}
}
func (h apiHarness) enroll(k apiKey) apiKey {
	ch := h.challenge(k.fp, "REGISTER")
	req := h.req("POST", "/v1/contributors", nil)
	created, expires := fmt.Sprint(time.Now().Unix()-1), fmt.Sprint(time.Now().Unix()+240)
	lines := auth.BaseLines(req, "test.invalid", created, expires, k.fp, ch.Nonce, nil, false)
	raw, _ := json.Marshal(map[string]any{"public_jwk": publicAPIKey(k), "challenge_id": ch.ID, "proof": map[string]any{"lines": lines, "signature": signAPI(h.t, k, lines)}})
	out := h.call(h.req("POST", "/v1/contributors", raw), 201)
	k.contributor = out["contributor_id"].(string)
	return k
}
func (h apiHarness) signed(k apiKey, method, path string, body []byte) *http.Request {
	ch := h.challenge(k.fp, "SIGN")
	req := h.req(method, path, body)
	created, expires := fmt.Sprint(time.Now().Unix()-1), fmt.Sprint(time.Now().Unix()+240)
	lines := auth.BaseLines(req, "test.invalid", created, expires, k.fp, ch.Nonce, body, len(body) > 0)
	for name, value := range map[string]string{auth.HeaderSignature: signAPI(h.t, k, lines), auth.HeaderCreated: created, auth.HeaderExpires: expires, auth.HeaderKeyID: k.fp, auth.HeaderNonce: ch.Nonce} {
		req.Header.Set(name, value)
	}
	return req
}

func TestPublicProcessIdentityAndSignedWrites(t *testing.T) {
	testPublicProcessIdentityAndSignedWrites(t, false)
}
func TestPublicProcessDevelopmentPhotoPreview(t *testing.T) {
	testPublicProcessIdentityAndSignedWrites(t, true)
}

func TestPublicProcessCommunityActions(t *testing.T) {
	testPublicProcessIdentityAndSignedWrites(t, false, true)
}

func testPublicProcessIdentityAndSignedWrites(t *testing.T, development bool, communityActions ...bool) {
	ctx := context.Background()
	dsn := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("ANPFUEL_TEST_DATABASE_URL must name disposable test infrastructure")
	}
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	dbName := fmt.Sprintf("api_validation_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{dbName}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP DATABASE "+pgx.Identifier{dbName}.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + dbName
	testDSN := parsed.String()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	// EDR-365: in script mode the API and the worker it starts log in as a
	// role provisioned only by infra/db/runtime-role.sql after migration.
	processDSN := testDSN
	var scriptLogin runtimeLogin
	if runtimeScriptMode() {
		scriptLogin = newRuntimeLogin(t, conn)
		processDSN = scriptLogin.dsn(t, testDSN)
		t.Log("API and worker log in as the script-provisioned runtime role")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestAPIHelperProcess$")
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "ANPFUEL_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	storageEndpoint := os.Getenv("ANPFUEL_TEST_STORAGE_ENDPOINT")
	if storageEndpoint != "" {
		for _, name := range []string{"ENDPOINT", "BUCKET", "ACCESS_KEY_ID", "SECRET_ACCESS_KEY", "REGION"} {
			value := os.Getenv("ANPFUEL_TEST_STORAGE_" + name)
			if value == "" {
				t.Fatalf("missing test storage %s", name)
			}
			cmd.Env = append(cmd.Env, "ANPFUEL_R2_"+name+"="+value)
		}
	}
	cmd.Env = append(cmd.Env, "ANPFUEL_ANP_DISCOVERY_ENABLED=false", "ANPFUEL_API_HELPER=1", "ANPFUEL_ENV=development", "ANPFUEL_DATABASE_URL="+processDSN, "ANPFUEL_HTTP_ADDR="+addr, "ANPFUEL_METRICS_ADDR=", "ANPFUEL_CANONICAL_HOST=test.invalid", "ANPFUEL_CURSOR_SECRET="+strings.Repeat("synthetic", 8))
	if storageEndpoint != "" {
		// Synthetic fixture budget, not a deployment-capacity recommendation.
		cmd.Env = append(cmd.Env, "ANPFUEL_EVIDENCE_MAX_PENDING_PHOTOS=8")
	}
	if development {
		cmd.Env = append(cmd.Env, "ANPFUEL_DEV_PHOTO_PREVIEW_UNTIL="+time.Now().UTC().Add(time.Hour).Format(time.RFC3339))
	}
	log, err := os.Create(filepath.Join(t.TempDir(), "api.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		if err := cmd.Wait(); err != nil {
			t.Errorf("API did not drain: %v", err)
		}
	})
	h := apiHarness{t: t, base: "http://" + addr, client: &http.Client{Timeout: 5 * time.Second}, conn: conn}
	deadline := time.Now().Add(15 * time.Second)
	for {
		resp, err := h.client.Get(h.base + "/health/live")
		if err == nil {
			resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("API did not start")
		}
		time.Sleep(25 * time.Millisecond)
	}
	h.call(h.req("GET", "/health/live", nil), 200)
	h.call(h.req("GET", "/health/ready", nil), 503)
	if _, err := migratetest.Apply(ctx, testDSN, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	if runtimeScriptMode() {
		applyRuntimeScript(t, conn, scriptLogin)
	}
	h.becomesReady()
	station := "c0000000-0000-4000-8000-000000000001"
	if _, err := conn.Exec(ctx, "INSERT INTO directory_stations(id,display_name,municipality_code,state) VALUES ($1,'Validation Station','3550308','SP')", station); err != nil {
		t.Fatal(err)
	}
	a := h.enroll(newAPIKey(t))
	b := h.enroll(newAPIKey(t))
	h.premiumSourceChecks(conn)
	again := h.enroll(a)
	if again.contributor != a.contributor {
		t.Fatal("duplicate registration changed identity")
	}
	// Every public read mounts in the actual process; nearby needs real coordinates.
	for _, path := range []string{"/v1/community/summary?state=SP&municipality_code=3550308", "/v1/community/feed?state=SP&municipality_code=3550308&fuel_product=GASOLINE_REGULAR", "/v1/stations?q=Validation", "/v1/stations/" + station, "/v1/stations/" + station + "/prices?fuel_product=GASOLINE_REGULAR", "/v1/stations/" + station + "/official-prices", "/v1/stations/nearby?lat=-23.55&lon=-46.63&radius_m=1000"} {
		h.call(h.req("GET", path, nil), 200)
	}
	// MAP-02: charging command/history/ranking surfaces are mounted by the
	// real process. Empty/invalid bodies prove routing without pre-seeding
	// public data; a forged session must not reach storage.
	h.call(h.req("POST", "/v1/charging/tariffs/rank", []byte(`{"tariffs":[],"scenario":{}}`)), 400)
	h.call(h.req("GET", "/v1/charging/observations/history?place_id=11111111-1111-4111-8111-111111111111&limit=10", nil), 200)
	h.call(h.req("POST", "/v1/charging/observations", []byte(`{"session":{"family_id":"bbbbbbbb-1111-4111-8111-000000000001","access_token":"forged"},"id":"cccccccc-1111-4111-8111-000000000001","connector_code":"TYPE2","condition":"STANDARD","observed_day":"2026-10-22"}`)), 401)
	// Incomplete private representation never reaches its token-only handlers.
	claimID := "c0000000-0000-4000-8000-000000000002"
	privatePaths := []string{
		"/v1/stations/" + station + "/claims", "/v1/profile/claims/mine",
		"/v1/profile/claims/" + claimID + "/status", "/v1/profile/claims/" + claimID + "/reissue",
		"/v1/profile/claims/" + claimID + "/cancel", "/v1/profile/claims/" + claimID + "/proof",
		"/v1/stations/" + station + "/profile", "/v1/stations/" + station + "/profile/replies",
	}
	privateBody := []byte(`{"family_id":"synthetic-session","access_token":"synthetic-token"}`)
	for _, path := range privatePaths {
		h.call(h.req("POST", path, privateBody), 503)
		signed := h.signed(a, "POST", path, privateBody)
		if out := h.call(signed, 503); out["error"].(map[string]any)["code"] != "profile.integration-pending" {
			t.Fatalf("wrong private refusal: %v", out)
		}
		replay := h.req("POST", path, privateBody)
		replay.Header = signed.Header.Clone()
		h.call(replay, 503)
	}
	for _, table := range []string{"profile_claims", "claim_proofs"} {
		var count int
		if err := conn.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&count); err != nil || count != 0 {
			t.Fatalf("private containment changed %s: count=%d error=%v", table, count, err)
		}
	}
	raw := []byte(fmt.Sprintf(`{"client_submission_id":"process-submit-1","station_id":%q,"fuel_product":"GASOLINE_REGULAR","price":{"amount_milli_brl":5900,"currency":"BRL","unit":"L"},"condition":{"kind":"STANDARD"}}`, station))
	req := h.signed(a, "POST", "/v1/observations", raw)
	req.Header.Set("Idempotency-Key", "process-key-1")
	out := h.call(req, 201)
	id := out["id"].(string)
	retry := h.signed(a, "POST", "/v1/observations", raw)
	retry.Header.Set("Idempotency-Key", "process-key-1")
	if h.call(retry, 201)["id"] != id {
		t.Fatal("idempotent retry forked fact")
	}
	// A replayed nonce is denied even with a valid permanent client operation ID.
	replay := h.req("POST", "/v1/observations", raw)
	replay.Header = req.Header.Clone()
	h.call(replay, 401)
	conflict := h.signed(a, "POST", "/v1/observations", bytes.ReplaceAll(raw, []byte("5900"), []byte("6000")))
	conflict.Header.Set("Idempotency-Key", "process-key-1")
	h.call(conflict, 409)
	wrongUnit := h.signed(a, "POST", "/v1/observations", bytes.ReplaceAll(raw, []byte(`"unit":"L"`), []byte(`"unit":"KG"`)))
	wrongUnit.Header.Set("Idempotency-Key", "unit-key")
	h.call(wrongUnit, 400)
	h.call(h.signed(a, "GET", "/v1/observations/"+id, nil), 200)
	h.call(h.signed(b, "GET", "/v1/observations/"+id, nil), 404)
	h.call(h.signed(a, "GET", "/v1/contributors/me/observations", nil), 200)
	h.call(h.signed(a, "POST", "/v1/observations/"+id+"/confirmations", []byte(`{"client_submission_id":"self-vote"}`)), 409)
	// RECEIVED is not published/eligible; a second contributor cannot manufacture validation.
	h.call(h.signed(b, "POST", "/v1/observations/"+id+"/confirmations", []byte(`{"client_submission_id":"early-vote"}`)), 409)
	upload := []byte(`{"client_submission_id":"upload-1","content_type":"image/jpeg","size_bytes":1024,"sha256":"` + strings.Repeat("a", 64) + `"}`)
	if storageEndpoint == "" {
		h.call(h.signed(a, "POST", "/v1/uploads", upload), 503)
	} else {
		// Storage availability alone cannot admit photos before a successful worker pass.
		h.call(h.signed(a, "POST", "/v1/uploads", upload), 503)
		workerPath := filepath.Join(t.TempDir(), "worker")
		build := exec.Command("go", "build", "-race", "-o", workerPath, "../worker")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("worker build: %v: %s", err, out)
		}
		worker := exec.Command(workerPath)
		worker.Env = cmd.Env
		worker.Stdout, worker.Stderr = log, log
		if err := worker.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = worker.Process.Signal(syscall.SIGTERM)
			if err := worker.Wait(); err != nil {
				t.Errorf("worker did not drain: %v", err)
			}
		})
		waitSQL := func(query string, args ...any) {
			deadline := time.Now().Add(20 * time.Second)
			for {
				var ready bool
				if err := conn.QueryRow(ctx, query, args...).Scan(&ready); err != nil {
					t.Fatal(err)
				}
				if ready {
					return
				}
				if time.Now().After(deadline) {
					t.Fatalf("worker timeout: %s", query)
				}
				time.Sleep(50 * time.Millisecond)
			}
		}
		waitSQL("SELECT EXISTS(SELECT 1 FROM evidence_sweep_observation WHERE healthy AND finished_at IS NOT NULL)")
		waitSQL("SELECT EXISTS(SELECT 1 FROM community_observation_decisions WHERE observation_id=$1 AND to_state='VALIDATED')", id)
		h.call(h.signed(a, "POST", "/v1/observations/"+id+"/confirmations", []byte(`{"client_submission_id":"validated-self"}`)), 403)
		h.call(h.signed(b, "POST", "/v1/observations/"+id+"/confirmations", []byte(`{"client_submission_id":"independent-vote"}`)), 201)
		var img bytes.Buffer
		if err := jpeg.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 4)), &jpeg.Options{Quality: 85}); err != nil {
			t.Fatal(err)
		}
		reserve := func(clientID string, contents []byte) (string, string) {
			sum := sha256.Sum256(contents)
			intent := []byte(fmt.Sprintf(`{"client_submission_id":%q,"content_type":"image/jpeg","size_bytes":%d,"sha256":"%x"}`, clientID, len(contents), sum))
			out := h.call(h.signed(a, "POST", "/v1/uploads", intent), 201)
			uploadURL := out["url"].(string)
			// Preserve the signed path/query while routing the canonical-origin
			// capability through the isolated loopback process under test.
			capability, err := url.Parse(uploadURL)
			if err != nil || capability.Host != "test.invalid" || !strings.HasSuffix(capability.Path, "/bytes") {
				t.Fatalf("unsafe ingress capability: %v", err)
			}
			local, _ := url.Parse(h.base)
			capability.Scheme, capability.Host = local.Scheme, local.Host
			uploadURL = capability.String()
			put, _ := http.NewRequest("PUT", uploadURL, bytes.NewReader(contents))
			put.Header.Set("Content-Type", "image/jpeg")
			// Reject before storage, then recover the same reservation with the
			// exact payload. The failed transfer consumes one durable attempt.
			oversize, _ := http.NewRequest("PUT", uploadURL, bytes.NewReader(append(append([]byte{}, contents...), 0)))
			oversize.Header.Set("Content-Type", "image/jpeg")
			refused, err := h.client.Do(oversize)
			if err != nil {
				t.Fatal(err)
			}
			refused.Body.Close()
			if refused.StatusCode != 413 {
				t.Fatalf("oversize transfer accepted: %d", refused.StatusCode)
			}
			resp, err := h.client.Do(put)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 204 {
				t.Fatalf("bounded PUT: %d", resp.StatusCode)
			}
			// The transfer capability exposes no object read route.
			public, _ := url.Parse(uploadURL)
			public.RawQuery = ""
			resp, err = h.client.Get(public.String())
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 405 {
				t.Fatalf("upload route read: %d", resp.StatusCode)
			}
			session := out["upload_id"].(string)
			h.call(h.signed(b, "GET", "/v1/uploads/"+session, nil), 404)
			h.call(h.signed(a, "POST", "/v1/uploads/"+session+"/complete", []byte(`{}`)), 202)
			return session, uploadURL
		}
		session, _ := reserve("valid-jpeg", img.Bytes())
		waitSQL("SELECT EXISTS(SELECT 1 FROM evidence_sessions WHERE id=$1 AND status='READY')", session)
		view := h.call(h.signed(a, "GET", "/v1/uploads/"+session, nil), 200)
		evidenceID, ok := view["evidence_id"].(string)
		if !ok {
			t.Fatal("missing verified evidence")
		}
		photoBody := bytes.ReplaceAll(raw, []byte(`"process-submit-1"`), []byte(`"photo-submit"`))
		photoBody = append(photoBody[:len(photoBody)-1], []byte(fmt.Sprintf(`,"evidence_id":%q}`, evidenceID))...)
		photoReq := h.signed(a, "POST", "/v1/observations", photoBody)
		photoReq.Header.Set("Idempotency-Key", "photo-operation")
		photoID := h.call(photoReq, 201)["id"].(string)
		waitSQL("SELECT EXISTS(SELECT 1 FROM community_observation_decisions WHERE observation_id=$1 AND to_state='VALIDATED')", photoID)
		h.call(h.signed(b, "POST", "/v1/observations/"+photoID+"/disputes", []byte(`{"client_submission_id":"process-dispute","reason":"PRICE_CHANGED"}`)), 201)
		{ // Both normal no-GPS and isolated development capture use the actual media pipeline.
			// A distinct photo must not reuse evidence already bound above.
			img.Reset()
			if err := jpeg.Encode(&img, image.NewRGBA(image.Rect(0, 0, 6, 6)), &jpeg.Options{Quality: 85}); err != nil {
				t.Fatal(err)
			}
			captureBody := []byte(fmt.Sprintf(`{"client_capture_id":"development-camera","station_id":%q,"development_preview":%t}`, station, development))
			captureRequest := h.signed(a, "POST", "/v1/photo-captures", captureBody)
			captureRequest.Header.Set("Idempotency-Key", "development-camera")
			capture := h.call(captureRequest, 201)
			expectedPolicy := "photo-capture-community-v2"
			if development {
				expectedPolicy = "photo-capture-ui-test-v1"
			}
			if capture["policy_version"] != expectedPolicy {
				t.Fatal("wrong capture policy")
			}
			captureID := capture["capture_id"].(string)
			capturedAt := time.Now().UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano)
			sum := sha256.Sum256(img.Bytes())
			intent := []byte(fmt.Sprintf(`{"client_submission_id":"development-upload","content_type":"image/jpeg","size_bytes":%d,"sha256":"%x","photo_capture_id":%q,"station_id":%q,"captured_at":%q}`, img.Len(), sum, captureID, station, capturedAt))
			up := h.call(h.signed(a, "POST", "/v1/uploads", intent), 201)
			devCapability, err := url.Parse(up["url"].(string))
			if err != nil || devCapability.Host != "test.invalid" || !strings.HasSuffix(devCapability.Path, "/bytes") {
				t.Fatalf("unsafe development capability: %v", err)
			}
			local, _ := url.Parse(h.base)
			devCapability.Scheme, devCapability.Host = local.Scheme, local.Host
			put, _ := http.NewRequest("PUT", devCapability.String(), bytes.NewReader(img.Bytes()))
			put.Header.Set("Content-Type", "image/jpeg")
			response, err := h.client.Do(put)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != 204 {
				t.Fatal("development PUT", response.StatusCode)
			}
			uploadID := up["upload_id"].(string)
			h.call(h.signed(b, "GET", "/v1/uploads/"+uploadID, nil), 404)
			h.call(h.signed(a, "POST", "/v1/uploads/"+uploadID+"/complete", []byte(`{}`)), 202)
			waitSQL("SELECT EXISTS(SELECT 1 FROM evidence_sessions WHERE id=$1 AND status='READY')", uploadID)
			ev := h.call(h.signed(a, "GET", "/v1/uploads/"+uploadID, nil), 200)["evidence_id"].(string)
			for _, product := range []string{"GASOLINE_REGULAR", "ETHANOL"} {
				row := []byte(fmt.Sprintf(`{"client_submission_id":%q,"station_id":%q,"fuel_product":%q,"price":{"amount_milli_brl":5899,"currency":"BRL","unit":"L"},"condition":{"kind":"STANDARD"},"evidence_id":%q,"photo_capture_id":%q,"claimed_captured_at":%q}`, "development-"+product, station, product, ev, captureID, capturedAt))
				request := h.signed(a, "POST", "/v1/observations", row)
				request.Header.Set("Idempotency-Key", "development-"+product)
				observation := h.call(request, 201)["id"].(string)
				waitSQL("SELECT EXISTS(SELECT 1 FROM community_observation_decisions WHERE observation_id=$1 AND to_state='VALIDATED')", observation)
				if product == "ETHANOL" && !development {
					waitSQL("SELECT EXISTS(SELECT 1 FROM community_current_prices WHERE station_id=$1 AND fuel_product='ETHANOL' AND availability='AVAILABLE' AND amount_milli_brl=5899)", station)
					summary := h.call(h.req("GET", "/v1/community/summary?state=SP&municipality_code=3550308", nil), 200)
					found := false
					for _, raw := range summary["items"].([]any) {
						item := raw.(map[string]any)
						if item["fuel_product"] == "ETHANOL" {
							found = true
							if item["source"] != "COMMUNITY" || item["unit"] != "L" || item["average_milli_brl"] != float64(5899) || item["minimum_milli_brl"] != float64(5899) || item["maximum_milli_brl"] != float64(5899) || item["station_count"] != float64(1) {
								t.Fatal("normal contribution not consolidated", item)
							}
						}
					}
					if !found {
						t.Fatal("normal validated contribution absent from municipal summary")
					}
					groups := h.call(h.req("GET", "/v1/stations/"+station+"/prices?fuel_product=ETHANOL", nil), 200)["items"].([]any)
					if len(groups) != 1 || groups[0].(map[string]any)["official"] != nil || groups[0].(map[string]any)["community"].(map[string]any)["amount_milli_brl"] != float64(5899) {
						t.Fatal("community-only station group missing", groups)
					}
				}
				if len(communityActions) > 0 && communityActions[0] && product == "ETHANOL" {
					var sequence int64
					if err := conn.QueryRow(ctx, `SELECT max(sequence) FROM community_observation_decisions WHERE observation_id=$1`, observation).Scan(&sequence); err != nil {
						t.Fatal(err)
					}
					for index, choice := range []string{"HELPFUL", "NOT_HELPFUL"} {
						vote := []byte(fmt.Sprintf(`{"client_submission_id":%q,"choice":%q,"decision_sequence":%d}`, fmt.Sprintf("community-vote-%d", index), choice, sequence))
						request := h.signed(b, "POST", "/v1/observations/"+observation+"/helpfulness", vote)
						request.Header.Set("Idempotency-Key", fmt.Sprintf("community-vote-%d", index))
						h.call(request, 201)
						tally := h.call(h.signed(b, "GET", fmt.Sprintf("/v1/observations/%s/helpfulness?decision_sequence=%d", observation, sequence), nil), 200)
						if tally["my_choice"] != choice || tally["total"] != float64(1) {
							t.Fatal("signed tally/choice did not converge", tally)
						}
					}
					remove := []byte(fmt.Sprintf(`{"decision_sequence":%d}`, sequence))
					removed := h.call(h.signed(b, "POST", "/v1/observations/"+observation+"/helpfulness/remove", remove), 200)
					if removed["total"] != float64(0) {
						t.Fatal("signed remove did not converge", removed)
					}
					report := []byte(`{"client_submission_id":"community-report","reason":"WRONG_PRODUCT"}`)
					h.call(h.signed(b, "POST", "/v1/observations/"+observation+"/disputes", report), 201)
					var queued int
					if err := conn.QueryRow(ctx, `SELECT count(*) FROM moderation_cases WHERE target_type='OBSERVATION' AND target_id=$1 AND status='OPEN' AND reason='WRONG_PRODUCT'`, observation).Scan(&queued); err != nil || queued != 1 {
						t.Fatalf("accepted report missing from operator queue: count=%d error=%v", queued, err)
					}
					reviewed := h.call(h.req("GET", fmt.Sprintf("/v1/observations/%s/helpfulness?decision_sequence=%d", observation, sequence), nil), 200)
					if reviewed["under_review"] != true || reviewed["my_choice"] != nil {
						t.Fatal("public review annotation missing or private choice leaked", reviewed)
					}
					h.call(h.signed(b, "GET", "/v1/observations/"+observation, nil), 404)
					return // Dedicated action campaign retains production challenge quotas; baseline rotation suite runs separately.
				}
				h.call(h.signed(b, "GET", "/v1/observations/"+observation, nil), 404)
			}
		}
		badSession, _ := reserve("malformed-jpeg", []byte("not a JPEG"))
		waitSQL("SELECT EXISTS(SELECT 1 FROM evidence_sessions WHERE id=$1 AND status='REJECTED')", badSession)
		badView := h.call(h.signed(a, "GET", "/v1/uploads/"+badSession, nil), 200)
		if badView["evidence_id"] != nil {
			t.Fatal("malformed bytes granted evidence")
		}
	}
	h.call(h.signed(b, "GET", "/v1/uploads/00000000-0000-4000-8000-000000000000", nil), 404)
	h.call(h.signed(b, "POST", "/v1/uploads/00000000-0000-4000-8000-000000000000/complete", []byte(`{}`)), 404)
	t.Run("rotation-binds-both-keys", func(t *testing.T) {
		fresh := newAPIKey(t)
		oldCH, newCH := h.challenge(a.fp, "SIGN"), h.challenge(fresh.fp, "SIGN")
		created, expires := fmt.Sprint(time.Now().Unix()-1), fmt.Sprint(time.Now().Unix()+240)
		jwk := publicAPIKey(fresh)
		// Field order is the documented canonical rotation-intent order.
		intent := []byte(fmt.Sprintf(`{"new_jwk":{"kty":"EC","crv":"P-256","x":%q,"y":%q},"old_challenge_id":%q,"new_challenge_id":%q}`, fresh.x, fresh.y, oldCH.ID, newCH.ID))
		req := h.req("POST", "/v1/contributors/me/keys/rotate", []byte(`{}`))
		oldLines := auth.BaseLines(req, "test.invalid", created, expires, a.fp, oldCH.Nonce, intent, true)
		newLines := auth.BaseLines(req, "test.invalid", created, expires, fresh.fp, newCH.Nonce, intent, true)
		payload := map[string]any{"new_jwk": jwk, "old": map[string]any{"challenge_id": oldCH.ID, "lines": oldLines, "signature": signAPI(t, a, oldLines)}, "new": map[string]any{"challenge_id": newCH.ID, "lines": newLines, "signature": signAPI(t, fresh, newLines)}}
		substituted := newAPIKey(t)
		payload["new_jwk"] = publicAPIKey(substituted)
		bad, _ := json.Marshal(payload)
		h.call(h.req("POST", req.URL.Path, bad), 401)
		payload["new_jwk"] = jwk
		valid, _ := json.Marshal(payload)
		rot := h.call(h.req("POST", req.URL.Path, valid), 200)
		if rot["contributor_id"] != a.contributor {
			t.Fatal("rotation changed contributor")
		}
		h.call(h.signed(a, "GET", "/v1/contributors/me/observations", nil), 401)
		h.call(h.signed(fresh, "GET", "/v1/contributors/me/observations", nil), 200)
	})
}

// Exercise the actual production router/session/key/store composition with
// payments absent. Test-only setup binds enrolled public identities through SQL.
func (h apiHarness) premiumSourceChecks(conn *pgx.Conn) {
	a := h.enroll(newAPIKey(h.t))
	b := h.enroll(newAPIKey(h.t))
	h.t.Helper()
	ctx := context.Background()
	login := func(username string) (string, []byte) {
		raw, _ := json.Marshal(map[string]string{"username": username})
		created := h.call(h.req("POST", "/v1/accounts/keys", raw), 201)
		raw, _ = json.Marshal(map[string]string{"account_key": created["account_key"].(string)})
		logged := h.call(h.req("POST", "/v1/accounts/keys/login", raw), 200)
		session := logged["session"].(map[string]any)
		raw, _ = json.Marshal(map[string]any{"family_id": session["family_id"], "access_token": session["access_token"]})
		return logged["account"].(map[string]any)["account_id"].(string), raw
	}
	owner, body := login("premiumowner")
	foreign, foreignBody := login("premiumforeign")
	for _, binding := range []struct {
		account string
		key     apiKey
	}{{owner, a}, {foreign, b}} {
		if _, err := conn.Exec(ctx, "INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint) VALUES($1,$2,$3)", binding.account, binding.key.contributor, binding.key.fp); err != nil {
			h.t.Fatal(err)
		}
	}
	status := h.call(h.req("POST", "/v1/premium/status", body), 200)
	if status["payments_configured"] != false || status["retained_data_access"] != true || len(status["capabilities"].([]any)) != 0 || status["reason"] != "payments-disabled" {
		h.t.Fatal("production payment ports enabled")
	}
	h.call(h.req("POST", "/v1/premium/status", bytes.Replace(body, []byte("access_token"), []byte("account_id"), 1)), 400)
	// Export exposes only owned expired metadata. No provider token is created.
	if _, err := conn.Exec(ctx, "INSERT INTO subscription_purchases(token_digest,account_id,environment,package_name,product_id,base_plan_id,state,valid_until,verified_at,acknowledged) VALUES($1,$2,'test','com.anpfuel','synthetic.premium','synthetic.monthly','EXPIRED',clock_timestamp()-interval '1 day',clock_timestamp(),true)", strings.Repeat("d", 64), owner); err != nil {
		h.t.Fatal(err)
	}
	req := h.req("POST", "/v1/premium/export", body)
	req.Header.Set("If-None-Match", "*")
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("ETag") != "" || strings.Contains(string(raw), strings.Repeat("d", 64)) {
		h.t.Fatal("private/free response cached or token disclosed", err)
	}
	var exported struct {
		Items []map[string]any `json:"items"`
	}
	if json.Unmarshal(raw, &exported) != nil || len(exported.Items) != 1 || exported.Items[0]["state"] != "EXPIRED" {
		h.t.Fatal("expired data not exported")
	}
	if out := h.call(h.req("POST", "/v1/premium/export", foreignBody), 200); len(out["items"].([]any)) != 0 {
		h.t.Fatal("IDOR export")
	}
	purchase := append(append([]byte{}, body[:len(body)-1]...), []byte(`,"operation_id":"eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee","purchase_token":"synthetic-test-purchase"}`)...)
	for _, path := range []string{"/v1/premium/purchases/verify", "/v1/premium/purchases/restore"} {
		h.call(h.req("POST", path, purchase), 401)
		h.call(h.signed(b, "POST", path, purchase), 401)
		signed := h.signed(a, "POST", path, purchase)
		h.call(signed, 503)
		replay := h.req("POST", path, purchase)
		replay.Header = signed.Header.Clone()
		h.call(replay, 401)
	}
	h.call(h.req("POST", "/v1/premium/provider-notifications", []byte("{}")), 503)
	h.cloudSourceChecks(conn, owner, body, foreignBody, a, b)
	// Existing free deletion remains independent of an expired subscription.
	h.call(h.req("POST", "/v1/accounts/deletion", body), 200)
	h.call(h.req("POST", "/v1/premium/status", body), 401)
	h.call(h.req("POST", "/v1/premium/export", body), 401)
}

func (h apiHarness) cloudSourceChecks(conn *pgx.Conn, owner string, body, foreignBody []byte, a, b apiKey) {
	h.t.Helper()
	for _, path := range []string{"/v1/cloud/status", "/v1/cloud/inventory", "/v1/cloud/devices/list"} {
		h.call(h.req("POST", path, body), 200)
	}
	recordID := "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	if _, err := conn.Exec(context.Background(), `INSERT INTO cloud_records(account_id,dataset,id,payload) VALUES($1,'vehicles',$2,'{"id":"cccccccc-cccc-4ccc-8ccc-cccccccccccc","display_name":"Synthetic private vehicle","capacity_milli":50000,"fuel_product":"ETHANOL","unit":"L","price_source":"CHEAPEST_STATION","price_drop_alert_enabled":false,"sort_order":0,"archived":false}')`, owner, recordID); err != nil {
		h.t.Fatal(err)
	}
	export := append(append([]byte{}, body[:len(body)-1]...), []byte(`,"dataset":"vehicles"}`)...)
	got := h.call(h.req("POST", "/v1/cloud/export", export), 200)
	if len(got["items"].([]any)) != 1 {
		h.t.Fatal("free cloud export missing")
	}
	foreignExport := append(append([]byte{}, foreignBody[:len(foreignBody)-1]...), []byte(`,"dataset":"vehicles"}`)...)
	if got = h.call(h.req("POST", "/v1/cloud/export", foreignExport), 200); len(got["items"].([]any)) != 0 {
		h.t.Fatal("cloud IDOR")
	}
	h.call(h.req("POST", "/v1/cloud/devices", body), 401)
	h.call(h.signed(b, "POST", "/v1/cloud/devices", body), 401)
	h.call(h.signed(a, "POST", "/v1/cloud/devices", body), 403)
	erase := append(append([]byte{}, body[:len(body)-1]...), []byte(`,"dataset":"all"}`)...)
	h.call(h.req("POST", "/v1/cloud/erase", erase), 401)
	h.call(h.signed(a, "POST", "/v1/cloud/erase", erase), 200)
	if got = h.call(h.req("POST", "/v1/cloud/export", export), 200); len(got["items"].([]any)) != 0 {
		h.t.Fatal("erasure left private content")
	}
}
