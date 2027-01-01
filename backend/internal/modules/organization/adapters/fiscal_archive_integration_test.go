//go:build integration

package adapters_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage/storagetest"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/exports"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	cap "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	reviewpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

const (
	archiveListPath = "/fiscal/archive/list"
	archiveOpenPath = "/fiscal/archive/open"
	archiveHoldPath = "/fiscal/archive/hold"
)

// archiveFixture is one company with a goods and a service document that a
// loopback authority confirmed on 22 December. No request leaves the process.
type archiveFixture struct {
	splitFixture
	bucket     *storagetest.Bucket
	files      *fiscal.ArchiveFiles
	options    enterprisesuite.Options
	nfe        fiscal.NFeWorker
	dps        fiscal.DPSWorker
	p          app.Principal
	goods, svc string
	xml        map[string]string
}

// observedInvoice frames a synthetic NFS-e as the client keeps it. The instant
// is already the next day in UTC.
func observedInvoice(xml []byte) []byte {
	head := []byte(`{"kind":"DOCUMENT","route":"SUBMIT","http_status":201,"processed_at":"2026-12-22T23:30:00-04:00"}`)
	return slices.Concat([]byte{2}, binary.BigEndian.AppendUint32(nil, uint32(len(head))), head, xml)
}

// newExportFixture is the company with its export job, a loopback bucket and no
// document.
func newExportFixture(t *testing.T) *archiveFixture {
	t.Helper()
	x := &archiveFixture{splitFixture: expenseSplitFixture(t), xml: map[string]string{}}
	exportGrant(t, x.deviceFixtureState)
	x.bucket = (&storagetest.Bucket{}).Start(t)
	credentials := storage.Credentials{AccessKeyID: storagetest.AccessKey, SecretAccessKey: storagetest.SecretKey}
	files, err := fiscal.NewArchiveFiles(storage.Service{Endpoint: x.bucket.URL, Bucket: storagetest.Name, Region: storagetest.Region, Credentials: credentials})
	if err != nil {
		t.Fatal(err)
	}
	x.files = files
	x.options = enterprisesuite.Options{Enabled: true, Fiscal: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{49}, 32), Pool: x.f.RuntimePool(t, 6), Accounts: x.accounts,
		ExportStorage: &exportpg.StorageConfig{Endpoint: x.bucket.URL, Bucket: storagetest.Name, Region: storagetest.Region, Credentials: credentials, AllowLoopback: true}}
	x.mount(t, x.options)
	return x
}

func newArchiveFixture(t *testing.T) *archiveFixture {
	t.Helper()
	x := newExportFixture(t)
	m := goodsRequest(t, x.splitFixture, "55")
	goodsDeclaration(t, x.splitFixture, 0, "94033000", "Mesa & suporte")
	x.nfe, _, x.p, _ = nfeWorkers(t, x.splitFixture)
	c := nfeApproval(t, x.splitFixture, m, 42)
	x.goods = c.a.OperationID
	nfeReserve(t, x.nfe, x.p, c)
	x.nfe.Submit = func(context.Context, []byte) ([]byte, error) { return nfeTestSOAP(c.key, c.ref, false), nil }

	service := previewInputAt(t, x.splitFixture, m["legal_entity_id"].(string), m["establishment_id"].(string))
	x.dps, _, _ = syntheticDPSWorker(t, x.splitFixture)
	a, in := dpsApproval(t, x.splitFixture, service, x.dps.LeafDER)
	x.svc = a.OperationID
	if _, err := x.dps.Reserve(t.Context(), x.p, a, in); err != nil {
		t.Fatal(err)
	}
	x.dps.Transport = syntheticExchange(func(_ context.Context, raw []byte, _ bool) (dispatch.State, []byte) {
		x.xml[x.svc] = string(matchingInvoice(raw))
		return dispatch.Matched, observedInvoice(matchingInvoice(raw))
	})
	// Only the restricted operator may add a document.
	for _, w := range []fiscal.Store{x.nfe.Store, x.dps.Store} {
		login := pgx.Identifier{w.Pool.Config().ConnConfig.User}.Sanitize()
		if _, err := x.f.Admin.Exec(t.Context(), "GRANT INSERT ON org_fiscal_archive TO "+login); err != nil {
			t.Fatal(err)
		}
	}
	x.xml[x.goods] = string(c.processed())
	return x
}

func (x *archiveFixture) mount(t *testing.T, o enterprisesuite.Options) {
	t.Helper()
	x.router = chi.NewRouter()
	if err := enterprisesuite.Register(x.router, o); err != nil {
		t.Fatal(err)
	}
}

// store finishes both documents and archives them.
func (x *archiveFixture) store(t *testing.T) {
	t.Helper()
	for range 2 {
		_, first := x.nfe.Advance(t.Context(), x.p, x.goods)
		_, second := x.dps.Advance(t.Context(), x.p, x.svc)
		if err := errors.Join(first, second); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(x.nfe.Archive(t.Context(), x.p, x.goods, x.files), x.dps.Archive(t.Context(), x.p, x.svc, x.files)); err != nil {
		t.Fatal("archive the confirmed documents", err)
	}
}

func (x *archiveFixture) count(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	if err := x.f.Admin.QueryRow(t.Context(), sql, append([]any{x.scope.OrgID().String()}, args...)...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (x *archiveFixture) audited(t *testing.T, action string) int {
	t.Helper()
	return x.count(t, `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action=$2`, action)
}

func (x *archiveFixture) list(t *testing.T, p matrixPerson) []any {
	t.Helper()
	return x.valid(t, "EnterpriseFiscalArchiveList", x.call(t, p, archiveListPath, map[string]any{"month": "2026-12"}, 200, "", ""))["items"].([]any)
}

func holdBody(t *testing.T, id, action string, revision int) map[string]any {
	t.Helper()
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "document_id": id, "action": action, "reason": "TAX_AUDIT", "expected_hold_revision": revision}
}

// B-BR-FIS-251. A consumer receipt uses the model 65 vault throughout.
func TestFiscalArchiveConsumerReceipt(t *testing.T) {
	x := newExportFixture(t)
	ctx := t.Context()
	m := goodsRequest(t, x.splitFixture, "65")
	goodsDeclaration(t, x.splitFixture, 0, "94033000", "Mesa & suporte")
	w, _, p, _ := nfeWorkers(t, x.splitFixture)
	login := pgx.Identifier{w.Store.Pool.Config().ConnConfig.User}.Sanitize()
	if _, err := x.f.Admin.Exec(ctx, "GRANT INSERT ON org_fiscal_archive TO "+login); err != nil {
		t.Fatal("grant archive insert to the test operator")
	}
	c := nfeApproval(t, x.splitFixture, m, 42)
	nfeReserve(t, w, p, c)
	w.Submit = func(context.Context, []byte) ([]byte, error) { return nfeTestSOAP(c.key, c.ref, false), nil }
	nfeProgress(t, w, p, c.a.OperationID, dispatch.Signed)
	nfeProgress(t, w, p, c.a.OperationID, dispatch.Matched)
	for range 2 {
		if err := w.Archive(ctx, p, c.a.OperationID, x.files); err != nil {
			t.Fatal("archive consumer receipt", err)
		}
	}
	rows := x.list(t, x.finance)
	if len(rows) != 1 || rows[0].(fiscalBody)["model"] != "65" || x.audited(t, "fiscal.archive.stored") != 1 {
		t.Fatal("the archived consumer receipt was duplicated or changed model")
	}
	file := x.call(t, x.finance, archiveOpenPath, fiscalBody{"document_id": c.a.OperationID}, 200, "", "")
	if file["xml"] != string(c.processed()) {
		t.Fatal("the archived consumer receipt changed")
	}
}

// B-BR-FIS-251. Only a document that the authority confirmed is stored, one
// time, with its exact bytes. The reads are of one company, by role, audited,
// and refuse a file that is not the stored one.
func TestFiscalArchiveStoresAndReads(t *testing.T) {
	x := newArchiveFixture(t)
	ctx := t.Context()
	for name, err := range map[string]error{
		"unfinished goods":   x.nfe.Archive(ctx, x.p, x.goods, x.files),
		"unfinished service": x.dps.Archive(ctx, x.p, x.svc, x.files),
	} {
		if !errors.Is(err, app.ErrConflict) {
			t.Fatal(name, err)
		}
	}
	if len(x.bucket.Files()) != 0 {
		t.Fatal("a file was stored for an unfinished document")
	}
	x.bucket.Before(func(r *http.Request) int { return http.StatusServiceUnavailable })
	nfeProgress(t, x.nfe, x.p, x.goods, dispatch.Signed)
	nfeProgress(t, x.nfe, x.p, x.goods, dispatch.Matched)
	authority, _ := previewAuthority(x.splitFixture)
	process, actor := x.nfe, x.p
	process.Store.Authority = orgpg.NewFiscalProcessAuthority(authority)
	actor.Actor.SessionID = ""
	if err := process.Archive(ctx, actor, x.goods, x.files); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("the journal process attempted to archive a document", err)
	}
	if err := x.nfe.Archive(ctx, x.p, x.goods, x.files); !errors.Is(err, app.ErrUnavailable) || x.count(t, `SELECT count(*) FROM org_fiscal_archive WHERE org_id=$1`) != 0 {
		t.Fatal("a row was written without its file", err)
	}
	x.bucket.Before(nil)
	x.store(t)
	// Repeats and races finish as the same command.
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() {
			if err := x.dps.Archive(ctx, x.p, x.svc, x.files); err != nil {
				t.Errorf("repeat: %v", err)
			}
		})
	}
	wait.Wait()
	files := x.bucket.Files()
	if len(files) != 2 || x.audited(t, "fiscal.archive.stored") != 2 || x.count(t, `SELECT count(*) FROM org_fiscal_archive WHERE org_id=$1`) != 2 {
		t.Fatal("a repeat stored something again", len(files))
	}
	other := secondCheckoutCompany(t, x.splitFixture)
	_, foreign := previewAuthority(other)
	if err := x.nfe.Archive(ctx, foreign, x.goods, x.files); !errors.Is(err, app.ErrMissing) {
		t.Fatal("another company archived the document", err)
	}

	rows := x.list(t, x.finance)
	if len(rows) != 2 {
		t.Fatal("the month lists", len(rows))
	}
	for _, row := range rows {
		item := row.(map[string]any)
		id := item["document_id"].(string)
		// The day is the one that the receipt shows, not the day in UTC.
		if item["starts_on"] != "2026-12-22" || item["retention_state"] != "NO_TERM" || item["retention_until"] != nil || item["hold_revision"] != float64(0) {
			t.Fatal("stored document", item)
		}
		if stored := files["fiscal/"+x.scope.OrgID().String()+"/"+id+"/"+item["sha256"].(string)]; stored.Body != x.xml[id] || stored.Type != "application/xml" || float64(len(stored.Body)) != item["bytes"] {
			t.Fatal("the stored file is not the exact document")
		}
		file := x.valid(t, "EnterpriseFiscalArchiveFile", x.call(t, x.finance, archiveOpenPath, map[string]any{"document_id": id}, 200, "", ""))
		if file["xml"] != x.xml[id] || file["sha256"] != item["sha256"] {
			t.Fatal("the opened document differs")
		}
	}
	if x.audited(t, "fiscal.archive.listed") != 1 || x.audited(t, "fiscal.archive.opened") != 2 {
		t.Fatal("a read is missing from the audit")
	}
	if got := x.call(t, x.owner, archiveListPath, map[string]any{"month": "2027-01"}, 200, "", ""); len(got["items"].([]any)) != 0 {
		t.Fatal("another month lists the documents")
	}
	x.call(t, x.owner, archiveListPath, map[string]any{"month": "2026-13"}, 422, "VALIDATION_FAILED", "")
	x.call(t, x.owner, archiveListPath, map[string]any{"month": "2026-12", "cursor": "forged"}, 400, "MALFORMED", "")
	x.call(t, x.owner, archiveOpenPath, map[string]any{"document_id": onboardingID(t)}, 404, "NOT_FOUND", "")

	// Another company sees neither the list nor the content.
	other.router = x.router
	if got := other.call(t, other.owner, archiveListPath, map[string]any{"month": "2026-12"}, 200, "", ""); len(got["items"].([]any)) != 0 {
		t.Fatal("documents of another company are listed")
	}
	other.call(t, other.owner, archiveOpenPath, map[string]any{"document_id": x.goods}, 404, "NOT_FOUND", "")
	other.call(t, other.owner, archiveHoldPath, holdBody(t, x.goods, "PLACE", 0), 404, "NOT_FOUND", "")

	auditor := x.as(t, "AUDITOR", "ORG")
	for _, path := range []string{archiveListPath, archiveOpenPath} {
		body := map[string]any{"month": "2026-12"}
		if path == archiveOpenPath {
			body = map[string]any{"document_id": x.goods}
		}
		x.call(t, auditor, path, body, 403, "FORBIDDEN", "fiscal.document.read")
	}

	// A lost or changed file is refused, and the attempt stays in the audit.
	for key, file := range files {
		x.bucket.StoreFile(key, storagetest.File{Body: strings.Replace(file.Body, "<", " ", 1), Type: file.Type})
	}
	refused := func() {
		t.Helper()
		if code := x.post(t, x.owner, archiveOpenPath, map[string]any{"document_id": x.goods})(); code != 503 {
			t.Fatal("a file that is not the stored one was served", code)
		}
	}
	refused()
	if err := x.nfe.Archive(ctx, x.p, x.goods, x.files); !errors.Is(err, app.ErrUnavailable) {
		t.Fatal("a repeat accepted a changed file", err)
	}
	for key := range files {
		x.bucket.Remove(key)
	}
	refused()
	if x.audited(t, "fiscal.archive.opened") != 4 {
		t.Fatal("a refused file is missing from the audit")
	}
	if n := x.bucket.Requests(http.MethodDelete); n != 0 {
		t.Fatal("the archive removed a file", n)
	}

	// The serving login cannot add, change or remove a row.
	for _, sql := range []string{
		`INSERT INTO org_fiscal_archive SELECT * FROM org_fiscal_archive`, `UPDATE org_fiscal_archive SET content_bytes=1`, `DELETE FROM org_fiscal_archive`,
		`UPDATE org_fiscal_archive_holds SET reason='LITIGATION'`, `DELETE FROM org_fiscal_archive_holds`,
	} {
		if _, err := x.options.Pool.Exec(ctx, sql); err == nil || !strings.Contains(err.Error(), "42501") {
			t.Fatal("the serving login changed the archive", sql, err)
		}
	}

	// B-BR-FIS-190: a closed Fiscal has no archive.
	closed := x.options
	closed.Fiscal = false
	x.mount(t, closed)
	for path, body := range map[string]map[string]any{archiveListPath: {"month": "2026-12"}, archiveOpenPath: {"document_id": x.goods}, archiveHoldPath: holdBody(t, x.goods, "PLACE", 0)} {
		if code := x.post(t, x.owner, path, body)(); code != 404 {
			t.Fatal("a closed Fiscal still answers", path, code)
		}
	}
}

// B-BR-FIS-252, 253 and 255. A hold is a history that only an approver writes.
// Neither a hold nor a read asks for a paid plan, and no state deletes.
func TestFiscalArchiveHoldsAndRetention(t *testing.T) {
	x := newArchiveFixture(t)
	x.store(t)
	state := func(id string) (string, float64, any) {
		for _, row := range x.list(t, x.owner) {
			if item := row.(map[string]any); item["document_id"] == id {
				return item["retention_state"].(string), item["hold_revision"].(float64), item["retention_until"]
			}
		}
		t.Fatal("document missing")
		return "", 0, nil
	}
	x.call(t, x.finance, archiveHoldPath, holdBody(t, x.goods, "PLACE", 0), 403, "FORBIDDEN", "fiscal.document.approve")
	x.call(t, x.owner, archiveHoldPath, holdBody(t, x.goods, "RELEASE", 0), 409, "CONFLICT", "")
	for key, value := range map[string]any{"reason": "Case of a person", "action": "DELETE", "expected_hold_revision": -1} {
		bad := holdBody(t, x.goods, "PLACE", 0)
		bad[key] = value
		x.call(t, x.owner, archiveHoldPath, bad, 422, "VALIDATION_FAILED", "")
	}
	missing := holdBody(t, x.goods, "PLACE", 0)
	delete(missing, "expected_hold_revision")
	x.call(t, x.owner, archiveHoldPath, missing, 400, "MALFORMED", "")

	// Two approvers place one hold: one wins, the other must look again.
	codes := x.race(t, []matrixPerson{x.owner, x.as(t, "ADMIN", "ORG")}, []map[string]any{holdBody(t, x.goods, "PLACE", 0), holdBody(t, x.goods, "PLACE", 0)})
	if codes[200] != 1 || codes[409] != 1 {
		t.Fatal("concurrent holds", codes)
	}
	if got, revision, _ := state(x.goods); got != "HELD" || revision != 1 {
		t.Fatal("hold not in force", got, revision)
	}
	lift := holdBody(t, x.goods, "RELEASE", 1)
	x.call(t, x.owner, archiveHoldPath, lift, 200, "", "")
	if again := x.call(t, x.owner, archiveHoldPath, lift, 200, "", ""); again["replayed"] != true {
		t.Fatal("a repeat was not recognised", again)
	}
	changed := map[string]any{}
	for k, v := range lift {
		changed[k] = v
	}
	changed["reason"] = "LITIGATION"
	x.call(t, x.owner, archiveHoldPath, changed, 409, "OPERATION_ID_REUSED", "")
	if got, revision, _ := state(x.goods); got != "NO_TERM" || revision != 2 || x.count(t, `SELECT count(*) FROM org_fiscal_archive_holds WHERE org_id=$1`) != 2 {
		t.Fatal("hold history", got, revision)
	}
	if x.audited(t, "fiscal.archive.hold_placed") != 1 || x.audited(t, "fiscal.archive.hold_released") != 1 {
		t.Fatal("hold audit")
	}

	// The term is a setting. Its end is information: the document stays.
	term := x.options
	term.FiscalArchiveMonths = 60
	x.mount(t, term)
	if got, _, until := state(x.goods); got != "KEPT" || until != "2031-12-22" {
		t.Fatal("configured term", got, until)
	}
	if page := x.call(t, x.owner, archiveListPath, map[string]any{"month": "2026-12"}, 200, "", ""); page["retention_months"] != float64(60) {
		t.Fatal("the term is not shown", page["retention_months"])
	}
	term.FiscalArchiveMonths = 1201
	x.mount(t, term)
	x.call(t, x.owner, archiveListPath, map[string]any{"month": "2026-12"}, 422, "VALIDATION_FAILED", "")
	x.mount(t, x.options)

	// The plan ended. Ordinary writes stop; reads, holds and packages go on.
	revision := x.count(t, `SELECT revision FROM org_capabilities WHERE org_id=$1 AND capability='organizations'`)
	if _, err := x.flags.Set(t.Context(), x.scope, cap.Actor{AccountID: x.owner.account}, cap.Change{OperationID: onboardingID(t), Capability: "organizations", ExpectedRevision: int64(revision)}); err != nil {
		t.Fatal(err)
	}
	x.call(t, x.owner, fiscalPost, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 100}, 403, "ENTITLEMENT_REQUIRED", "")
	x.call(t, x.owner, archiveOpenPath, map[string]any{"document_id": x.goods}, 200, "", "")
	x.call(t, x.owner, archiveHoldPath, holdBody(t, x.svc, "PLACE", 0), 200, "", "")
	if got, revision, _ := state(x.svc); got != "HELD" || revision != 1 {
		t.Fatal("hold after the plan", got, revision)
	}
}

// post prepares one request and returns only its status.
func (x *archiveFixture) post(t *testing.T, p matrixPerson, path string, body map[string]any) func() int {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+x.base+path, bytes.NewReader(mustJSON(t, body)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", deviceTestOrigin)
	r.Header.Set("X-CSRF", p.csrf)
	r.AddCookie(p.cookie)
	return func() int {
		w := httptest.NewRecorder()
		x.router.ServeHTTP(w, r)
		return w.Code
	}
}

// race sends every hold at the same time, each by its own person.
func (x *archiveFixture) race(t *testing.T, people []matrixPerson, bodies []map[string]any) map[int]int {
	t.Helper()
	start, done := make(chan struct{}), make(chan int, len(bodies))
	for i, fields := range bodies {
		send := x.post(t, people[i], archiveHoldPath, fields)
		go func() {
			<-start
			done <- send()
		}()
	}
	close(start)
	codes := map[int]int{}
	for range bodies {
		codes[<-done]++
	}
	return codes
}

const exportsPath = "/reports/exports"

func exportOf(t *testing.T, kind string, parameters map[string]any) map[string]any {
	t.Helper()
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": kind, "parameters": parameters}
}

func (x *archiveFixture) request(t *testing.T, p matrixPerson, kind string, parameters map[string]any) string {
	t.Helper()
	return x.call(t, p, exportsPath+"/request", exportOf(t, kind, parameters), 202, "", "")["export"].(map[string]any)["export_id"].(string)
}

// archivePackage asks for the month, runs the worker and downloads the file.
func (x *archiveFixture) archivePackage(t *testing.T, p matrixPerson, parameters map[string]any) (id, state string, raw []byte) {
	t.Helper()
	id = x.request(t, p, exports.ArchiveMonthKind, parameters)
	state, raw = x.deliver(t, p, id)
	return id, state, raw
}

// deliver builds the oldest waiting file and downloads this one. The state is
// the failure when there is no file.
func (x *archiveFixture) deliver(t *testing.T, p matrixPerson, id string) (string, []byte) {
	t.Helper()
	const base = exportsPath
	x.build(t)
	state, failure := exportState(t, x.deviceFixtureState, id)
	if state != "READY" {
		return failure, nil
	}
	granted := x.call(t, p, base+"/"+id+"/access", map[string]any{}, 200, "", "")
	content := x.call(t, p, base+"/"+id+"/content", map[string]any{"capability": granted["capability"]}, 200, "", "")
	raw, err := base64.StdEncoding.DecodeString(fmt.Sprint(content["content_base64"]))
	if err != nil {
		t.Fatal(err)
	}
	return state, raw
}

func (x *archiveFixture) build(t *testing.T) {
	t.Helper()
	handlers, err := enterprisesuite.ExportHandlers(x.options)
	if err != nil {
		t.Fatal(err)
	}
	registered := map[string]jobs.Handler{}
	for _, h := range handlers {
		registered[h.Kind()] = h
	}
	dispatcher := jobs.Dispatcher{Queue: jobs.NewQueue(x.options.Pool), Handlers: registered, WorkerID: "fiscal-archive-test", Kind: exportpg.BuildKind, LeaseTTL: time.Minute, RetryDelay: time.Millisecond}
	if found, err := dispatcher.RunOnce(t.Context()); err != nil || !found {
		t.Fatal("package not built", found, err)
	}
}

// B-BR-FIS-254. The package has the exact documents, and the offline verifier
// accepts it and refuses a changed one. Rights are checked at the request, at
// the build and at the delivery.
func TestFiscalArchivePackage(t *testing.T) {
	x := newArchiveFixture(t)
	x.store(t)
	month := map[string]any{"month": "2026-12"}
	request := func(p matrixPerson, parameters map[string]any, status int, code, permission string) {
		t.Helper()
		x.call(t, p, "/reports/exports/request", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": exports.ArchiveMonthKind, "parameters": parameters}, status, code, permission)
	}
	// FINANCE reads each document and cannot take the month.
	request(x.finance, month, 403, "FORBIDDEN", "fiscal.document.export")
	request(x.as(t, "AUDITOR", "ORG"), month, 403, "FORBIDDEN", "rpt.export.run")
	for _, bad := range []map[string]any{{}, {"month": "2026-13"}, {"month": "2026-12", "day": "2026-11-30"}, {"month": "2026-12", "day": ""}, {"month": "2026-12", "org_id": x.scope.OrgID().String()}} {
		request(x.owner, bad, 422, "VALIDATION_FAILED", "")
	}

	id, state, raw := x.archivePackage(t, x.owner, month)
	if state != "READY" {
		t.Fatal("package", state)
	}
	pack, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(pack.File) != 3 {
		t.Fatal("package content", err)
	}
	documents := map[string]bool{}
	for _, f := range pack.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "manifest.json" {
			var manifest map[string]any
			if json.Unmarshal(body, &manifest) != nil || manifest["export_id"] != id || manifest["document_count"] != float64(2) ||
				manifest["environment"] != "RESTRICTED_TEST" || manifest["organization_id"] != x.scope.OrgID().String() {
				t.Fatal("manifest", string(body))
			}
			continue
		}
		documents[string(body)] = true
	}
	if !documents[x.xml[x.goods]] || !documents[x.xml[x.svc]] {
		t.Fatal("a document of the month is missing or changed")
	}
	verify := func(raw []byte) (string, error) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "month.zip")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.CommandContext(t.Context(), "python3", "-I", "../../../../../scripts/fiscal_archive/verify.py", path).CombinedOutput()
		return string(out), err
	}
	if out, err := verify(raw); err != nil {
		t.Fatal("the verifier refused the package", out)
	}
	if out, err := verify(bytes.Replace(raw, []byte("manifest.json"), []byte("manifest.jsoN"), 1)); err == nil {
		t.Fatal("the verifier accepted a changed package", out)
	}
	if _, state, raw := x.archivePackage(t, x.owner, map[string]any{"month": "2026-12", "day": "2026-12-23"}); state != "READY" || len(raw) == 0 {
		t.Fatal("an empty day is still a complete package", state)
	}

	// The right ended between the request and the build.
	admin := x.as(t, "ADMIN", "ORG")
	lost := x.call(t, admin, "/reports/exports/request", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": exports.ArchiveMonthKind, "parameters": month}, 202, "", "")["export"].(map[string]any)["export_id"].(string)
	matrixAssign(t, x.deviceFixtureState, admin, "ADMIN", "ORG", "NONE")
	x.build(t)
	if state, failure := exportState(t, x.deviceFixtureState, lost); state != "FAILED" || failure != "EXPORT_RIGHTS_LOST" {
		t.Fatal("a package was built without the right", state, failure)
	}
	// A right that ended after the build refuses the delivery.
	x.call(t, x.owner, "/reports/exports/"+lost+"/access", map[string]any{}, 404, "NOT_FOUND", "")

	// One lost file: no partial package.
	for key := range x.bucket.Files() {
		if strings.HasPrefix(key, "fiscal/") && strings.Contains(key, x.goods) {
			x.bucket.Remove(key)
		}
	}
	created := x.call(t, x.owner, "/reports/exports/request", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": exports.ArchiveMonthKind, "parameters": month}, 202, "", "")
	x.build(t)
	if state, _ := exportState(t, x.deviceFixtureState, created["export"].(map[string]any)["export_id"].(string)); state == "READY" {
		t.Fatal("an incomplete package was published")
	}

	// B-BR-FIS-190: with Fiscal closed nobody can name the file kind.
	closed := x.options
	closed.Fiscal = false
	x.mount(t, closed)
	request(x.owner, month, 422, "EXPORT_FORMAT_UNAVAILABLE", "")
}

// refusesStep is the company authority without one step of a document.
type refusesStep struct {
	app.Authority
	step string
}

func (a refusesStep) CheckFiscalTx(ctx context.Context, tx pgx.Tx, p app.Principal, policy access.Policy) error {
	if policy == app.DocumentPolicy(a.step) {
		return permissions.ErrPermissionDenied
	}
	return a.Authority.CheckFiscalTx(ctx, tx, p, policy)
}

func (a refusesStep) FiscalReachTx(ctx context.Context, tx pgx.Tx, p app.Principal, policy access.Policy) (site.Reach, error) {
	if policy == app.DocumentPolicy(a.step) {
		return site.Reach{}, permissions.ErrPermissionDenied
	}
	return a.Authority.FiscalReachTx(ctx, tx, p, policy)
}

type preparesElsewhere struct {
	app.Authority
	place string
}

func (a preparesElsewhere) FiscalReachTx(ctx context.Context, tx pgx.Tx, p app.Principal, policy access.Policy) (site.Reach, error) {
	if policy == app.DocumentPolicy(app.PrepareDocument) {
		return site.Reach{IDs: []string{a.place}}, nil
	}
	return a.Authority.FiscalReachTx(ctx, tx, p, policy)
}

// B-BR-FIS-250. Each step of a document is a right of its own. Who may keep the
// ledger does not prepare a document with it, and nobody issues or cancels.
func TestFiscalDocumentStepsAreSeparateRights(t *testing.T) {
	x := expenseSplitFixture(t)
	ctx := t.Context()
	catalog, err := audit.NewCatalog(fiscal.Definitions())
	if err != nil {
		t.Fatal(err)
	}
	authority, p := previewAuthority(x)
	store := fiscal.Store{Pool: x.f.Runtime, BetaWrites: true, Reads: fiscal.NewReadSlots(), Periods: reviewpg.PeriodGate{}, Authority: refusesStep{authority, app.PrepareDocument}, Audit: auditpg.NewStore(x.f.Runtime, catalog)}
	amount := int64(500)
	sale, draft := onboardingID(t), onboardingID(t)
	if _, err := store.Post(ctx, p, sale, app.Input{Kind: "SERVICE", Amount: &amount}); err != nil {
		t.Fatal("ledger right", err)
	}
	if _, err := store.PrepareDraft(ctx, p, draft, app.Prepare{SaleID: sale, Model: "NFSE"}); !errors.Is(err, app.ErrDocumentDenied) {
		t.Fatal("prepared without the right", err)
	}
	if _, err := store.PrepareDraft(ctx, p, draft, app.Prepare{SaleID: onboardingID(t), Model: "NFSE"}); !errors.Is(err, app.ErrMissing) {
		t.Fatal("a missing sale revealed the preparation check", err)
	}
	store.Authority = preparesElsewhere{authority, onboardingID(t)}
	if _, err := store.PrepareDraft(ctx, p, draft, app.Prepare{SaleID: sale, Model: "NFSE"}); !errors.Is(err, app.ErrDocumentDenied) {
		t.Fatal("prepared with rights over a different establishment", err)
	}
	var drafts int
	if err := x.f.Admin.QueryRow(ctx, `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND operation_id=$2`, x.scope.OrgID().String(), draft).Scan(&drafts); err != nil || drafts != 0 {
		t.Fatal("a refused draft left a trace", drafts, err)
	}
	store.Authority = authority
	if _, err := store.PrepareDraft(ctx, p, draft, app.Prepare{SaleID: sale, Model: "NFSE"}); err != nil {
		t.Fatal("prepare with the right", err)
	}
	// The composition knows no policy for the closed steps, even for the owner.
	for _, step := range []string{"issue", "cancel", ""} {
		policy := app.DocumentPolicy(step)
		if policy != (access.Policy{}) || policy.Validate() == nil {
			t.Fatal("a closed step has a policy", step)
		}
		policy = access.Policy{Permission: permissions.Permission("fiscal.document." + step), Capability: "organizations", Effect: access.OperationalWrite, Fresh: true}
		if err := database.WithOrgTx(ctx, x.f.Runtime, x.scope, func(tx pgx.Tx) error { return authority.CheckFiscalTx(ctx, tx, p, policy) }); err == nil {
			t.Fatal("the owner passed a closed step", step)
		}
	}
}
