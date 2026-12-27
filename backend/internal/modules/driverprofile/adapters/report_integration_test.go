//go:build integration

package adapters

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	moderation "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/adapters"
	moderationapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/application"
	moderationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

const (
	bobAccount  = "aaaaaaaa-0000-4000-8000-00000000000b"
	caraAccount = "aaaaaaaa-0000-4000-8000-00000000000f"
	receiptOf   = "/aaaa-2222-aaaa/photo/report"
)

// reportEnv runs every path on the production runtime grants.
type reportEnv struct {
	t           *testing.T
	admin, pool *pgxpool.Pool
	photos      *memoryPhotos
	store       Store
	cases       *moderation.Store
}

func newReportEnv(t *testing.T) *reportEnv {
	t.Helper()
	f := orgtest.New(t)
	exec(t, f.Admin, fixtures)
	role, secret := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, secret, 12)
	e := &reportEnv{t: t, admin: f.Admin, pool: pool, photos: &memoryPhotos{}, cases: moderation.NewStore(pool)}
	e.store = Store{Pool: pool, Photos: e.photos, OpenCase: e.open}
	return e
}

func (e *reportEnv) open(ctx context.Context, tx pgx.Tx, photo, reason string) (string, error) {
	var id string
	if err := tx.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
		return "", err
	}
	c, _, err := moderationdomain.NewCase(moderationdomain.CaseParams{
		ID: id, TargetType: moderationdomain.TargetDriverPhoto, TargetID: photo,
		Priority: moderationdomain.PriorityP2, Reason: reason, Detail: "public driver photo report", OpenedAt: time.Now(),
	})
	if err != nil {
		return "", err
	}
	opened, _, err := e.cases.OpenCaseTx(ctx, tx, c)
	return opened, err
}

func as(account string) Owner {
	return Owner{ID: account, Guard: func(context.Context, pgx.Tx) error { return nil }}
}

func picture(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 64, 64))
	for i := range img.Pix {
		img.Pix[i] = color.Gray{Y: shade}.Y
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func (e *reportEnv) publish(account string, shade uint8) {
	e.t.Helper()
	if _, err := e.store.Publish(e.t.Context(), as(account), picture(e.t, shade)); err != nil {
		e.t.Fatalf("publish: %v", err)
	}
}

func (e *reportEnv) report(account, reason string) Receipt {
	e.t.Helper()
	r, err := e.store.Report(e.t.Context(), as(account), alice, reason)
	if err != nil {
		e.t.Fatalf("report: %v", err)
	}
	return r
}

func (e *reportEnv) text(sql string, args ...any) string {
	e.t.Helper()
	var out string
	if err := e.admin.QueryRow(e.t.Context(), "SELECT COALESCE(("+sql+")::text,'')", args...).Scan(&out); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func (e *reportEnv) want(sql, want string) {
	e.t.Helper()
	if got := e.text(sql); got != want {
		e.t.Errorf("%s = %q, want %q", sql, got, want)
	}
}

func (e *reportEnv) act(action string) error {
	e.t.Helper()
	id := e.text("SELECT id FROM moderation_cases WHERE target_type='DRIVER_PHOTO' ORDER BY opened_at DESC, id LIMIT 1")
	_, err := moderationapp.Act(e.t.Context(), moderationapp.ActPorts{
		Store: e.cases, Clock: time.Now, RemoveDriverPhoto: e.store.RemoveReportedTx,
		NewID: func() (string, error) { return e.text("SELECT gen_random_uuid()"), nil },
		EnqueueJob: func(context.Context, pgx.Tx, string, []byte, string) error {
			e.t.Error("a photo decision queued a job without a consumer")
			return nil
		},
	}, moderationapp.Caller{OperatorID: "op-test"}, moderationapp.ActDTO{CaseID: id, Action: action, Reason: "reviewed"})
	return err
}

const openCases = "SELECT count(*) FROM moderation_cases WHERE status='OPEN'"
const reportRows = "SELECT count(*) FROM community_driver_photo_reports"

// BUC-DRIVER-PHOTO-REPORT over HTTP on the runtime grants.
func TestPhotoReportOpensOnePrivateCase(t *testing.T) {
	e := newReportEnv(t)
	caller := bobAccount
	r := chi.NewRouter()
	Handler{Store: e.store, Authenticate: func(*http.Request, string, string) (Owner, error) { return as(caller), nil }}.RegisterRoutes(r)
	body := func(reason string) string { return "{" + session + `,"reason":"` + reason + `"}` }

	// Nothing to report without a public photo, whatever the account state.
	for _, alias := range []string{alice, bob, "cccc-4444-cccc", "dddd-5555-dddd", "eeee-6666-eeee", "zzzz-9999-zzzz", "not-an-alias"} {
		request(t, r, "POST", "/"+alias+"/photo/report", body("SEXUAL"), 404)
	}
	e.publish(aliceAccount, 40)
	photo := e.text("SELECT id FROM community_driver_photos WHERE state='active'")

	var first, again struct {
		Receipt receipt `json:"receipt"`
	}
	raw := request(t, r, "POST", receiptOf, body("SEXUAL"), 200).Body.String()
	if err := json.Unmarshal([]byte(raw), &first); err != nil || first.Receipt.Replayed || first.Receipt.Reason != "SEXUAL" || first.Receipt.CreatedAt.IsZero() {
		t.Fatalf("receipt %s: %v", raw, err)
	}
	for _, private := range []string{photo, aliceAccount, bobAccount, e.text("SELECT id FROM moderation_cases")} {
		if strings.Contains(raw, private) {
			t.Errorf("receipt reveals %s", private)
		}
	}
	raw = request(t, r, "POST", receiptOf, body("SPAM"), 200).Body.String()
	if err := json.Unmarshal([]byte(raw), &again); err != nil || !again.Receipt.Replayed || again.Receipt.ID != first.Receipt.ID ||
		again.Receipt.Reason != "SEXUAL" || !again.Receipt.CreatedAt.Equal(first.Receipt.CreatedAt) {
		t.Fatalf("replay %s, first %+v: %v", raw, first, err)
	}
	caller = caraAccount
	request(t, r, "POST", receiptOf, body("HATE"), 200)
	e.want("SELECT count(*) FROM moderation_cases", "1")
	e.want("SELECT target_type||' '||target_id||' '||reason||' '||detail||' '||priority FROM moderation_cases",
		"DRIVER_PHOTO "+photo+" SEXUAL public driver photo report P2")
	e.want(reportRows, "2")

	caller = aliceAccount
	if got := request(t, r, "POST", receiptOf, body("OTHER"), 400).Body.String(); !strings.Contains(got, "driver-profile.own-photo") {
		t.Error(got)
	}
	// A report alone changes nothing in public.
	request(t, r, "GET", "/"+alice+"/photo", "", 200)
	if got := request(t, r, "GET", "/"+alice, "", 200).Body.String(); got != `{"public_alias":"aaaa-2222-aaaa","public_name":"Alice Teste","contributions":3,"has_photo":true}` {
		t.Error(got)
	}
	if alias, err := e.store.PublishedAlias(t.Context(), photo); err != nil || alias != alice {
		t.Errorf("operator alias %q, %v", alias, err)
	}
}

func TestEveryFrozenReasonIsAcceptedEndToEnd(t *testing.T) {
	e := newReportEnv(t)
	for i, reason := range []string{"SEXUAL", "VIOLENCE", "HATE", "HARASSMENT", "IMPERSONATION", "ILLEGAL", "SPAM", "OTHER"} {
		e.publish(aliceAccount, uint8(20+i*20))
		if got := e.report(bobAccount, reason); got.Reason != reason || got.Replayed {
			t.Errorf("%s: %+v", reason, got)
		}
	}
	// Every replacement is a different photo, so each one has its own case.
	e.want(openCases, "8")
}

func TestPhotoReportQuotaAndRefusedProofStoreNothing(t *testing.T) {
	e := newReportEnv(t)
	e.publish(aliceAccount, 40)
	refused := as(bobAccount)
	refused.Guard = func(context.Context, pgx.Tx) error { return ErrUnauthorized }
	if _, err := e.store.Report(t.Context(), refused, alice, "SPAM"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revoked proof: %v", err)
	}
	e.want(reportRows, "0")
	exec(t, e.admin, `INSERT INTO moderation_cases(id,target_type,target_id,status,priority,reason,detail,opened_at,policy_version)
 VALUES ('cccccccc-0000-4000-8000-000000000001','DRIVER_PHOTO','cccccccc-0000-4000-8000-0000000000ff','REJECTED','P2','SPAM','',now(),'moderation-v1');
 INSERT INTO community_driver_photo_reports(id,reporter_account_id,photo_id,reason,moderation_case_id,created_at)
 SELECT gen_random_uuid(),'`+bobAccount+`',gen_random_uuid(),'SPAM','cccccccc-0000-4000-8000-000000000001',
  now() - CASE WHEN n=10 THEN interval '23 hours' ELSE interval '1 hour' END FROM generate_series(1,10) n`)
	_, err := e.store.Report(t.Context(), as(bobAccount), alice, "SPAM")
	var quota *QuotaError
	if !errors.As(err, &quota) || quota.RetryAfterSeconds < 3500 || quota.RetryAfterSeconds > 3600 {
		t.Fatalf("eleventh report: %v", err)
	}
	e.want(reportRows, "10")
	e.want(openCases, "0")
	r := chi.NewRouter()
	Handler{Store: e.store, Authenticate: func(*http.Request, string, string) (Owner, error) { return as(bobAccount), nil }}.RegisterRoutes(r)
	if w := request(t, r, "POST", receiptOf, "{"+session+`,"reason":"SPAM"}`, 429); w.Header().Get("Retry-After") == "" {
		t.Error("missing Retry-After")
	}
	// The oldest report leaves the window and frees one slot.
	exec(t, e.admin, "UPDATE community_driver_photo_reports SET created_at=now()-interval '25 hours' WHERE created_at < now()-interval '2 hours'")
	e.report(bobAccount, "SPAM")
}

func TestConcurrentReportsConverge(t *testing.T) {
	e := newReportEnv(t)
	e.publish(aliceAccount, 40)
	var wg sync.WaitGroup
	for i := range 12 {
		account := bobAccount
		if i%2 == 0 {
			account = caraAccount
		}
		wg.Go(func() {
			if _, err := e.store.Report(t.Context(), as(account), alice, "HARASSMENT"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	e.want(reportRows, "2")
	e.want(openCases, "1")
}

// B-BR-DRIVER-PHOTO-03: the photo goes, the account and its ranking stay.
func TestModerationRemovesOnlyTheReportedPhoto(t *testing.T) {
	e := newReportEnv(t)
	ctx := t.Context()
	e.publish(aliceAccount, 40)
	e.report(bobAccount, "SEXUAL")
	if err := e.act("INVALIDATE"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Photo(ctx, alice); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("removed photo still served: %v", err)
	}
	row, err := e.store.Me(ctx, as(aliceAccount), false)
	if err != nil || row.HasPhoto || row.Contributions != 3 || row.Alias != alice {
		t.Fatalf("profile after removal %+v, %v", row, err)
	}
	e.want("SELECT status FROM accounts WHERE id='"+aliceAccount+"'", "active")
	e.want("SELECT status FROM moderation_cases", "RESOLVED")
	e.want("SELECT action||' '||actor_id FROM moderation_actions", "INVALIDATE op-test")
	if err := e.act("INVALIDATE"); !errors.Is(err, moderationdomain.ErrTerminalCase) {
		t.Errorf("second removal: %v", err)
	}

	if _, err := e.store.Publish(ctx, as(aliceAccount), picture(t, 40)); !errors.Is(err, ErrRemovedByModeration) {
		t.Fatalf("same image returned: %v", err)
	}
	e.want("SELECT count(*) FROM community_driver_photos WHERE state<>'retired'", "0")
	r := chi.NewRouter()
	Handler{Store: e.store, Authenticate: func(*http.Request, string, string) (Owner, error) { return as(aliceAccount), nil }}.RegisterRoutes(r)
	upload := fmt.Sprintf(`{%s,"publish":true,"jpeg_base64":%q}`, session, base64.StdEncoding.EncodeToString(picture(t, 40)))
	if got := request(t, r, "POST", "/me/photo", upload, 409).Body.String(); !strings.Contains(got, "driver-profile.photo-removed") {
		t.Error(got)
	}
	// Another image, and the same image from another account, still publish.
	e.publish(aliceAccount, 90)
	e.publish(bobAccount, 40)

	exec(t, e.admin, "UPDATE community_driver_photos SET cleanup_after=now() WHERE state='retired'")
	if err := e.store.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	kept := 0
	e.photos.objects.Range(func(_, _ any) bool { kept++; return true })
	if kept != 2 {
		t.Errorf("%d private objects after cleanup, want the 2 published ones", kept)
	}
}

func TestDecisionsNeverReachANewerPhoto(t *testing.T) {
	e := newReportEnv(t)
	e.publish(aliceAccount, 40)
	e.report(bobAccount, "SEXUAL")
	e.publish(aliceAccount, 90)
	if err := e.act("INVALIDATE"); !errors.Is(err, ErrPhotoGone) {
		t.Fatalf("stale case: %v", err)
	}
	e.want("SELECT status FROM moderation_cases", "OPEN")
	e.want("SELECT count(*) FROM moderation_actions", "0")
	e.want("SELECT count(*) FROM community_driver_photo_removals", "0")
	if _, err := e.store.Photo(t.Context(), alice); err != nil {
		t.Fatalf("newer photo: %v", err)
	}
	if err := e.act("RESOLVE"); err != nil {
		t.Fatal(err)
	}
	// The newer photo is a new target, also for the same reporter.
	if r := e.report(bobAccount, "SEXUAL"); r.Replayed {
		t.Error("a report of another photo replayed the old receipt")
	}
	if err := e.act("DISMISS"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Photo(t.Context(), alice); err != nil {
		t.Fatalf("dismissed photo: %v", err)
	}
	if r := e.report(bobAccount, "HATE"); !r.Replayed {
		t.Error("a dismissed report was filed twice")
	}
	e.want(openCases, "0")
	e.report(caraAccount, "HATE")
	e.want(openCases, "1")
}

// The upload passes its first check, then moderation removes the same image
// while the transfer runs. It must not come back.
func TestRemovalWinsOverAConcurrentReupload(t *testing.T) {
	e := newReportEnv(t)
	ctx := t.Context()
	e.publish(aliceAccount, 40)
	e.report(bobAccount, "SEXUAL")
	photo := e.text("SELECT id FROM community_driver_photos WHERE state='active'")

	transferring, resume := make(chan struct{}), make(chan struct{})
	e.photos.beforePut = func() error { close(transferring); <-resume; return nil }
	uploaded := make(chan error, 1)
	go func() { _, err := e.store.Publish(ctx, as(aliceAccount), picture(t, 40)); uploaded <- err }()
	<-transferring
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := e.store.RemoveReportedTx(ctx, tx, photo); err != nil {
		t.Fatal(err)
	}
	close(resume)
	select {
	case err := <-uploaded:
		t.Fatalf("publication ignored the removal in flight: %v", err)
	case <-time.After(400 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-uploaded; !errors.Is(err, ErrRemovedByModeration) {
		t.Fatalf("reupload: %v", err)
	}
	if _, err := e.store.Photo(ctx, alice); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("removed image is public again: %v", err)
	}
}

// B-BR-DRIVER-PHOTO-04.
func TestDeletionAndRetentionForgetReportsAndDigests(t *testing.T) {
	e := newReportEnv(t)
	e.publish(aliceAccount, 40)
	e.report(bobAccount, "SEXUAL")
	e.report(caraAccount, "SEXUAL")
	if err := e.act("INVALIDATE"); err != nil {
		t.Fatal(err)
	}
	e.want("SELECT count(*) FROM community_driver_photo_removals", "1")
	exec(t, e.pool, "UPDATE accounts SET status='deleted' WHERE id='"+bobAccount+"'")
	e.want("SELECT string_agg(reporter_account_id::text,',') FROM community_driver_photo_reports", caraAccount)
	exec(t, e.pool, "UPDATE accounts SET status='deleted' WHERE id='"+aliceAccount+"'")
	e.want("SELECT count(*) FROM community_driver_photo_removals", "0")
	e.want(reportRows, "1")
	// The year counts from the decision, not from the first report.
	for want, old := range []string{"moderation_cases SET opened_at", "moderation_actions SET occurred_at"} {
		exec(t, e.admin, "UPDATE "+old+"=now()-interval '400 days'")
		if n, _, _, err := e.cases.PurgeClosedCases(t.Context(), time.Now().AddDate(-1, 0, 0), 100); err != nil || n != int64(want) {
			t.Fatalf("purge after %s: %d, want %d: %v", old, n, want, err)
		}
		e.want(reportRows, strconv.Itoa(1-want))
	}
}

// A removal that already holds the photo finishes before the deletion, which
// then still forgets the digest.
func TestDeletionWaitsForARemovalInFlight(t *testing.T) {
	e := newReportEnv(t)
	ctx := t.Context()
	e.publish(aliceAccount, 40)
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := e.store.RemoveReportedTx(ctx, tx, e.text("SELECT id FROM community_driver_photos WHERE state='active'")); err != nil {
		t.Fatal(err)
	}
	deleted := make(chan error, 1)
	go func() {
		_, err := e.pool.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", aliceAccount)
		deleted <- err
	}()
	time.Sleep(300 * time.Millisecond)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	e.want("SELECT count(*) FROM community_driver_photo_removals", "0")
}

// Upgrade from the released schema with live data. A failure in the middle
// leaves the old constraint, tables and trigger in place.
func TestPhotoReportMigrationKeepsDataAndRollsBack(t *testing.T) {
	ctx := t.Context()
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	before, broken := fstest.MapFS{}, fstest.MapFS{}
	for _, name := range files {
		data, err := dbmigrations.Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if name < "000319" {
			before[name] = &fstest.MapFile{Data: data}
			broken[name] = before[name]
		} else if strings.HasPrefix(name, "000319") {
			broken[name] = &fstest.MapFile{Data: append(data, []byte("\nSELECT 1/0;")...)}
		}
	}
	f := orgtest.NewWithMigrations(t, before)
	exec(t, f.Admin, fixtures+`
INSERT INTO moderation_cases(id,target_type,target_id,status,priority,reason,detail,opened_at,policy_version)
 VALUES ('cccccccc-0000-4000-8000-000000000002','COMMUNITY_ACCOUNT','`+bobAccount+`','OPEN','P2','SPAM','',now(),'moderation-v1');
INSERT INTO community_driver_photos(id,account_id,state,digest) VALUES (gen_random_uuid(),'`+aliceAccount+`','active',decode(repeat('ab',32),'hex'))`)
	check := func(sql string) {
		t.Helper()
		var ok bool
		if err := f.Admin.QueryRow(ctx, sql).Scan(&ok); err != nil || !ok {
			t.Errorf("%s: %v", sql, err)
		}
	}
	if _, err := migratetest.Apply(ctx, f.AdminDSN, broken); err == nil {
		t.Fatal("injected failure committed")
	}
	check("SELECT to_regclass('community_driver_photo_reports') IS NULL AND to_regclass('community_driver_photo_removals') IS NULL")
	check("SELECT pg_get_constraintdef(oid) NOT LIKE '%DRIVER_PHOTO%' FROM pg_constraint WHERE conname='moderation_cases_target_check'")
	check("SELECT prosrc NOT LIKE '%removals%' FROM pg_proc WHERE proname='retire_deleted_driver_photos'")
	if _, err := migratetest.Apply(ctx, f.AdminDSN, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	check("SELECT count(*)=1 FROM moderation_cases WHERE target_type='COMMUNITY_ACCOUNT'")
	check("SELECT count(*)=1 FROM community_driver_photos WHERE state='active'")
}
