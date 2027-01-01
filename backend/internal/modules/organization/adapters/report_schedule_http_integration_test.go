//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	exportdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const summaryReport = "rpt.period_summary.pdf"

type scheduleState struct {
	*detectionState
	router, off    chi.Router
	runner         intelpg.ReportScheduler
	builds         *jobs.Dispatcher
	finance, clerk matrixPerson
	now            time.Time
}

func scheduleFixture(t *testing.T) *scheduleState {
	t.Helper()
	x := &scheduleState{detectionState: detectionFixture(t), router: chi.NewRouter(), off: chi.NewRouter()}
	fx := x.deviceFixtureState
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	options := enterprisesuite.Options{Enabled: true, ScheduledWork: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{47}, 32),
		Pool: fx.f.Runtime, Accounts: &accounts, ExportStorage: exportStorageConfig(t)}
	if err := enterprisesuite.Register(x.router, options); err != nil {
		t.Fatal(err)
	}
	switchedOff := options
	switchedOff.ScheduledWork = false
	if err := enterprisesuite.Register(x.off, switchedOff); err != nil {
		t.Fatal(err)
	}
	runners, err := enterprisesuite.ReportScheduleHandlers(options)
	if err != nil || len(runners) != 1 || runners[0].Kind() != intelpg.ReportScheduleKind {
		t.Fatal("schedule handler", err)
	}
	x.runner = runners[0].(intelpg.ReportScheduler)
	x.runner.Now = func() time.Time { return x.now }
	exports, err := enterprisesuite.ExportHandlers(options)
	if err != nil {
		t.Fatal(err)
	}
	registered := map[string]jobs.Handler{}
	for _, h := range exports {
		registered[h.Kind()] = h
	}
	x.builds = &jobs.Dispatcher{Queue: jobs.NewQueue(fx.f.Runtime), Handlers: registered, WorkerID: "schedule-test", Kind: exportpg.BuildKind, LeaseTTL: time.Minute, RetryDelay: time.Millisecond}
	x.finance, x.clerk = matrixNewPerson(t, fx, x.router), matrixNewPerson(t, fx, x.router)
	matrixAssign(t, fx, x.finance, "FINANCE", "ORG", "ACTIVE")
	matrixAssign(t, fx, x.clerk, "FINANCE", "ORG", "ACTIVE")
	return x
}

func (x *scheduleState) call(t *testing.T, router chi.Router, actor matrixPerson, path string, body map[string]any, status int, code, permission string) map[string]any {
	t.Helper()
	return matrixCall(t, x.deviceFixtureState, router, actor, x.base+"/reports/schedules/"+path, body, status, code, permission, nil)
}

func createBody(t *testing.T, cadence string, recipients ...string) map[string]any {
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "CREATE", "report_kind": summaryReport, "cadence": cadence, "recipient_membership_ids": recipients}
}

func (x *scheduleState) change(t *testing.T, action, id string, revision int) map[string]any {
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": action, "schedule_id": id, "revision": revision}
}

// create returns the schedule and sets the clock just after it falls due.
func (x *scheduleState) create(t *testing.T, recipients ...string) string {
	t.Helper()
	out := x.call(t, x.router, x.owner, "save", createBody(t, "WEEKLY", recipients...), 200, "", "")
	schedule := out["schedule"].(map[string]any)
	due, err := time.Parse(time.RFC3339, schedule["next_due_at"].(string))
	if err != nil {
		t.Fatal(out)
	}
	x.now = due.Add(time.Minute)
	return schedule["id"].(string)
}

func (x *scheduleState) run(t *testing.T) {
	t.Helper()
	if err := x.runner.Handle(t.Context(), jobs.Job{Kind: intelpg.ReportScheduleKind, Payload: json.RawMessage(`{"version":1}`)}); err != nil {
		t.Fatal("run", err)
	}
}

func (x *scheduleState) build(t *testing.T) {
	t.Helper()
	for range 20 {
		found, err := x.builds.RunOnce(t.Context())
		if err != nil {
			t.Fatal("build", err)
		}
		if !found {
			return
		}
	}
	t.Fatal("build queue did not drain")
}

// runs renders "member state reason" of the ledger, by period and member.
func (x *scheduleState) runs(t *testing.T) string {
	t.Helper()
	return x.text(t, `SELECT COALESCE(string_agg(CASE recipient_membership_id::text WHEN '`+x.owner.member+`' THEN 'owner' WHEN '`+x.finance.member+`' THEN 'finance' ELSE 'clerk' END
		||':'||state||CASE reason_code WHEN '' THEN '' ELSE ':'||reason_code END,' ' ORDER BY period_start,array_position(ARRAY['`+x.owner.member+`','`+x.finance.member+`','`+x.clerk.member+`'],recipient_membership_id::text)),'')
		FROM org_report_schedule_runs WHERE org_id=$1`)
}

func (x *scheduleState) notices(t *testing.T, member, kind string) int {
	t.Helper()
	var n int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_notification_notices n JOIN org_notification_requests r ON (r.org_id,r.id)=(n.org_id,n.request_id)
		WHERE n.membership_id=$1 AND r.kind=$2`, member, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (x *scheduleState) jobsOf(t *testing.T) string {
	t.Helper()
	return x.text(t, `SELECT count(*)::text FROM org_export_jobs WHERE org_id=$1`)
}

func (x *scheduleState) schedule(t *testing.T, id string) string {
	t.Helper()
	var out string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT state||'/'||pause_reason||'/'||(next_due_at IS NOT NULL)::text||'/'||revision::text FROM org_report_schedules WHERE id=$1`, id).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// B-BR-EMP-857, 859, 860: one file per recipient and period with two runners at
// once, told only when it is ready, gone after a day, no backlog.
func TestReportScheduleDeliversOncePerRecipient(t *testing.T) {
	x := scheduleFixture(t)
	id := x.create(t, x.owner.member, x.finance.member)
	due := x.now
	x.now = due.Add(-time.Hour)
	x.run(t)
	if got := x.jobsOf(t); got != "0" {
		t.Fatal("ran before it was due", got)
	}
	x.now = due
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() { x.run(t) })
	}
	wait.Wait()
	x.run(t)
	if got := x.runs(t) + " " + x.jobsOf(t); got != "owner:REQUESTED finance:REQUESTED 2" {
		t.Fatal("requested", got)
	}
	if x.notices(t, x.finance.member, "rpt.report.ready") != 0 {
		t.Fatal("told before the file exists")
	}
	if got := x.text(t, `SELECT string_agg(DISTINCT kind||' '||retention_seconds::text||' '||(parameters::jsonb ? 'period_start')::text,',') FROM org_export_jobs WHERE org_id=$1`); got != summaryReport+" 86400 true" {
		t.Fatal("export request", got)
	}
	x.build(t)
	// The same schedule runs once per recipient. Evidence is independent,
	// even when the input period, company and permission set are identical.
	if got := x.text(t, `SELECT count(DISTINCT p.serial_hash)::text FROM org_export_jobs e JOIN report_issuances p ON p.file_sha256=e.object_sha256 WHERE e.org_id=$1 AND e.state='READY'`); got != "2" {
		t.Fatal("one issuance per recipient required", got)
	}
	for range 4 {
		wait.Go(func() { x.run(t) })
	}
	wait.Wait()
	if got := x.runs(t); got != "owner:NOTIFIED finance:NOTIFIED" {
		t.Fatal("delivered", got)
	}
	for _, member := range []string{x.owner.member, x.finance.member} {
		if n := x.notices(t, member, "rpt.report.ready"); n != 1 {
			t.Fatal("ready notices", n)
		}
	}
	if got := x.text(t, `SELECT string_agg(DISTINCT (expires_at-ready_at)::text,',') FROM org_export_jobs WHERE org_id=$1`); got != "24:00:00" && got != "1 day" {
		t.Fatal("file life", got)
	}
	// The recipient finds the file among their own exports.
	listed := matrixCall(t, x.deviceFixtureState, x.router, x.finance, x.base+"/reports/exports/list", map[string]any{}, 200, "", "", nil)
	items, _ := listed["items"].([]any)
	if len(items) != 1 {
		t.Fatal("recipient list", listed)
	}
	item := items[0].(map[string]any)
	if item["report_serial"] != exportdomain.ReportSerial(item["export_id"].(string)) {
		t.Fatal("missing registered serial")
	}
	// Five missed weeks give one file each, for the last complete week.
	x.now = due.Add(5*7*24*time.Hour + time.Hour)
	x.run(t)
	x.run(t)
	if got := x.jobsOf(t); got != "4" {
		t.Fatal("backlog", got)
	}
	if got := x.text(t, `SELECT string_agg(DISTINCT period_start::text,',' ORDER BY period_start::text) FROM org_report_schedule_runs WHERE org_id=$1`); len(got) != 21 {
		t.Fatal("periods", got)
	}
	if got := x.schedule(t, id); got != "ACTIVE//true/1" {
		t.Fatal("a run is not an edit", got)
	}
}

// The object store can succeed while the receipt fails. The same job must
// retry with the same serial, without exposing a READY job or stale receipt.
func TestReportScheduleAtomicReceiptOnRetry(t *testing.T) {
	x := scheduleFixture(t)
	x.create(t, x.owner.member)
	x.run(t)
	exportID := x.text(t, `SELECT id::text FROM org_export_jobs WHERE org_id=$1`)
	if _, err := x.f.Admin.Exec(t.Context(), "ALTER TABLE report_issuances ADD CONSTRAINT inject_failure CHECK (false)"); err != nil {
		t.Fatal(err)
	}
	if found, err := x.builds.RunOnce(t.Context()); err != nil || !found {
		t.Fatal("first build", err)
	}
	check := func(state string, count int) {
		t.Helper()
		got := x.text(t, `SELECT state||'/'||(SELECT count(*) FROM report_issuances)::text FROM org_export_jobs WHERE org_id=$1 AND object_sha256 IS NOT NULL`)
		if got != fmt.Sprintf("%s/%d", state, count) {
			t.Fatal("inconsistent publication", got)
		}
	}
	check("QUEUED", 0)
	if _, err := x.f.Admin.Exec(t.Context(), "ALTER TABLE report_issuances DROP CONSTRAINT inject_failure"); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			if _, err := x.builds.RunOnce(t.Context()); err != nil {
				t.Error("retry", err)
			}
		})
	}
	workers.Wait()
	x.build(t)
	check("READY", 1)
	got := x.text(t, `SELECT p.serial_hash FROM org_export_jobs j JOIN report_issuances p ON p.file_sha256=j.object_sha256 AND p.issued_at=j.ready_at WHERE j.org_id=$1 AND j.attempts=2`)
	if got != exportdomain.SerialHash(exportdomain.ReportSerial(exportID)) {
		t.Fatal("retry changed issuance")
	}
}

// B-BR-EMP-859, 860: rights are checked when the file is asked for, when it is
// built and before anyone is told.
func TestReportScheduleChecksRightsAgain(t *testing.T) {
	x := scheduleFixture(t)
	fx := x.deviceFixtureState
	id := x.create(t, x.owner.member, x.finance.member, x.clerk.member)
	due := x.now
	matrixAssign(t, fx, x.clerk, "DRIVER", "SELF", "ACTIVE")
	x.run(t)
	if got := x.runs(t); got != "owner:REQUESTED finance:REQUESTED clerk:SKIPPED:RIGHTS_LOST" {
		t.Fatal("at the claim", got)
	}
	if x.notices(t, x.owner.member, "rpt.schedule.skipped") != 1 || x.notices(t, x.clerk.member, "rpt.report.ready") != 0 {
		t.Fatal("the owner was not told about the skipped recipient")
	}
	// Lost between the request and the build: no file, no ready notice.
	matrixAssign(t, fx, x.finance, "DRIVER", "SELF", "ACTIVE")
	x.build(t)
	x.run(t)
	if got := x.runs(t); got != "owner:NOTIFIED finance:SKIPPED:RIGHTS_LOST clerk:SKIPPED:RIGHTS_LOST" {
		t.Fatal("at the build", got)
	}
	if x.notices(t, x.finance.member, "rpt.report.ready") != 0 {
		t.Fatal("told without a file")
	}
	// Lost between the ready file and the notice.
	matrixAssign(t, fx, x.finance, "FINANCE", "ORG", "ACTIVE")
	x.now = due.Add(7 * 24 * time.Hour)
	x.run(t)
	x.build(t)
	matrixAssign(t, fx, x.finance, "DRIVER", "SELF", "ACTIVE")
	x.run(t)
	if x.notices(t, x.finance.member, "rpt.report.ready") != 0 {
		t.Fatal("told after losing the right")
	}
	// The owner lost the right: paused, told, nothing requested.
	before := x.jobsOf(t)
	admin := matrixNewPerson(t, fx, x.router)
	matrixAssign(t, fx, admin, "ADMIN", "ORG", "ACTIVE")
	matrixAssign(t, fx, x.owner, "DRIVER", "SELF", "ACTIVE")
	x.now = due.Add(14 * 24 * time.Hour)
	x.run(t)
	x.run(t)
	if got := x.schedule(t, id) + " " + x.jobsOf(t); got != "PAUSED/OWNER_RIGHTS_LOST/false/2 "+before {
		t.Fatal("owner lost", got)
	}
	if x.notices(t, admin.member, "rpt.schedule.paused") != 1 {
		t.Fatal("the administrator was not told")
	}
	if x.notices(t, x.owner.member, "rpt.schedule.paused") != 1 {
		t.Fatal("the owner who lost the right was not told")
	}
}

// B-BR-EMP-859: a full queue is waited for one day, then skipped; a suspended
// company runs nothing; a failed export tells nobody that it is ready.
func TestReportScheduleWaitsAndStops(t *testing.T) {
	x := scheduleFixture(t)
	org := x.scope.OrgID().String()
	id := x.create(t, x.finance.member)
	due := x.now
	for range 3 {
		matrixCall(t, x.deviceFixtureState, x.router, x.finance, x.base+"/reports/exports/request",
			map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": summaryReport, "parameters": map[string]any{}}, 202, "", "", nil)
	}
	suspend := func(state string) {
		err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), `UPDATE org_platform_index SET state=$2 WHERE org_id=$1`, org, state)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	suspend("SUSPENDED")
	x.run(t)
	if got := x.runs(t) + x.schedule(t, id); got != "ACTIVE//true/1" {
		t.Fatal("a suspended company ran", got)
	}
	suspend("ACTIVE")
	x.run(t)
	if got := x.runs(t) + x.jobsOf(t); got != "3" {
		t.Fatal("did not wait for room", got)
	}
	x.now = due.Add(24 * time.Hour)
	x.run(t)
	if got := x.runs(t) + " " + x.jobsOf(t); got != "finance:SKIPPED:EXPORT_QUEUE_FULL 3" {
		t.Fatal("after a day", got)
	}
	// A new week with room: the file fails, nobody hears that it is ready.
	x.build(t)
	x.now = due.Add(7 * 24 * time.Hour)
	x.run(t)
	if _, err := x.f.Admin.Exec(t.Context(), `DELETE FROM job_queue WHERE kind=$1`, exportpg.BuildKind); err != nil {
		t.Fatal(err)
	}
	err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `UPDATE org_export_jobs SET state='FAILED',failure_code='EXPORT_ATTEMPTS_EXHAUSTED' WHERE org_id=$1 AND state='QUEUED'`, org)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	x.run(t)
	if got := x.runs(t); got != "finance:SKIPPED:EXPORT_QUEUE_FULL finance:FAILED:EXPORT_ATTEMPTS_EXHAUSTED" {
		t.Fatal("failed export", got)
	}
	if x.notices(t, x.finance.member, "rpt.report.ready") != 0 {
		t.Fatal("told that a failed file is ready")
	}
	// The full queue and the failed file are each told to the owner.
	if n := x.notices(t, x.owner.member, "rpt.schedule.skipped"); n != 2 {
		t.Fatal("the owner was not told about the failed file", n)
	}
}

// B-BR-EMP-858, 853: the closed input, who sees and changes what, the cap, the
// switch and stored schedules that wait for a confirmation.
func TestReportScheduleManagement(t *testing.T) {
	x := scheduleFixture(t)
	fx := x.deviceFixtureState
	driver := matrixNewPerson(t, fx, x.router)
	matrixAssign(t, fx, driver, "DRIVER", "SELF", "ACTIVE")
	for name, edit := range map[string]func(map[string]any){
		"kind":       func(b map[string]any) { b["report_kind"] = "org.full_export.zip" },
		"daily":      func(b map[string]any) { b["cadence"] = "DAILY" },
		"nobody":     func(b map[string]any) { b["recipient_membership_ids"] = []string{} },
		"twice":      func(b map[string]any) { b["recipient_membership_ids"] = []string{x.owner.member, x.owner.member} },
		"no right":   func(b map[string]any) { b["recipient_membership_ids"] = []string{driver.member} },
		"unknown":    func(b map[string]any) { b["recipient_membership_ids"] = []string{onboardingID(t)} },
		"revision":   func(b map[string]any) { b["revision"] = 1 },
		"too many":   func(b map[string]any) { b["recipient_membership_ids"] = manyIDs(t, 11) },
		"bad action": func(b map[string]any) { b["action"] = "DELETE" },
	} {
		body := createBody(t, "WEEKLY", x.owner.member)
		edit(body)
		t.Log(name)
		x.call(t, x.router, x.owner, "save", body, 422, "VALIDATION_FAILED", "")
	}
	x.call(t, x.router, driver, "list", map[string]any{}, 403, "FORBIDDEN", "rpt.export.run")
	x.call(t, x.router, driver, "save", createBody(t, "WEEKLY", x.owner.member), 403, "FORBIDDEN", "rpt.export.run")

	// The switch is off: nothing is created and the list says so.
	x.call(t, x.off, x.owner, "save", createBody(t, "WEEKLY", x.owner.member), 503, "UNAVAILABLE", "")
	if got := x.call(t, x.off, x.owner, "list", map[string]any{}, 200, "", ""); got["enabled"] != false {
		t.Fatal("switch off", got)
	}

	request := createBody(t, "MONTHLY", x.finance.member)
	created := x.call(t, x.router, x.finance, "save", request, 200, "", "")
	id := created["schedule"].(map[string]any)["id"].(string)
	again := x.call(t, x.router, x.finance, "save", request, 200, "", "")
	if again["replayed"] != true || again["schedule"].(map[string]any)["id"] != id {
		t.Fatal("replay", again)
	}
	listed := func(actor matrixPerson) int {
		out := x.call(t, x.router, actor, "list", map[string]any{}, 200, "", "")
		if out["enabled"] != true || len(out["candidates"].([]any)) < 3 || strings.Contains(fmt.Sprint(out["candidates"]), driver.member) {
			t.Fatal("list", out)
		}
		return len(out["schedules"].([]any))
	}
	if got := strconv.Itoa(listed(x.owner)) + strconv.Itoa(listed(x.finance)) + strconv.Itoa(listed(x.clerk)); got != "110" {
		t.Fatal("visibility", got)
	}
	x.call(t, x.router, x.clerk, "save", x.change(t, "PAUSE", id, 1), 404, "NOT_FOUND", "")
	x.call(t, x.router, x.owner, "save", x.change(t, "PAUSE", id, 9), 409, "CONFLICT", "")
	x.call(t, x.router, x.owner, "save", x.change(t, "PAUSE", id, 1), 200, "", "")
	if got := x.schedule(t, id); got != "PAUSED/OWNER_PAUSED/false/2" {
		t.Fatal("paused", got)
	}
	x.call(t, x.router, x.owner, "save", x.change(t, "RESUME", id, 2), 403, "FORBIDDEN", "")
	x.call(t, x.off, x.finance, "save", x.change(t, "RESUME", id, 2), 503, "UNAVAILABLE", "")
	x.call(t, x.router, x.finance, "save", x.change(t, "RESUME", id, 2), 200, "", "")
	if got := x.schedule(t, id); got != "ACTIVE//true/3" {
		t.Fatal("resumed", got)
	}
	x.call(t, x.router, x.finance, "save", x.change(t, "END", id, 3), 200, "", "")
	x.call(t, x.router, x.finance, "save", x.change(t, "RESUME", id, 4), 409, "CONFLICT", "")
	if got := x.schedule(t, id); got != "ENDED//false/4" {
		t.Fatal("ended", got)
	}

	// A schedule stored before this release stays idle until its owner resumes.
	legacy := onboardingID(t)
	x.asCompany(t, x.scope.OrgID().String(), `INSERT INTO org_report_schedules(org_id,id,operation_id,owner_membership_id,report_kind,cadence,recipient_membership_ids_json,state)
		VALUES($1,$2,$3,$4,$5,'WEEKLY',jsonb_build_array(($4::uuid)::text),'ACTIVE')`, x.scope.OrgID().String(), legacy, onboardingID(t), x.owner.member, summaryReport)
	x.now = time.Now().Add(30 * 24 * time.Hour)
	x.run(t)
	if got := x.jobsOf(t); got != "0" {
		t.Fatal("a stored schedule ran", got)
	}
	x.call(t, x.router, x.owner, "save", x.change(t, "RESUME", legacy, 1), 200, "", "")

	// Twenty schedules that are not ended.
	for range 19 {
		x.call(t, x.router, x.owner, "save", createBody(t, "WEEKLY", x.owner.member), 200, "", "")
	}
	x.call(t, x.router, x.owner, "save", createBody(t, "WEEKLY", x.owner.member), 409, "CONFLICT", "")
	// One pass takes five schedules of a company.
	x.now = time.Now().Add(30 * 24 * time.Hour)
	x.run(t)
	// Three files fill the owner's queue; the other two taken wait for room.
	if got := x.text(t, `SELECT (SELECT count(DISTINCT schedule_id) FROM org_report_schedule_runs WHERE org_id=$1)::text||' '||
		(SELECT count(*) FROM org_report_schedules WHERE org_id=$1 AND queue_refused_at IS NOT NULL)::text`); got != "3 2" {
		t.Fatal("schedules per pass", got)
	}
}

func manyIDs(t *testing.T, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = onboardingID(t)
	}
	return out
}

func (x *scheduleState) asCompany(t *testing.T, org, query string, args ...any) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), query, args...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Company B can neither see, change nor receive a schedule of company A, and
// the ledger is closed to it and to an unscoped reader.
func TestReportScheduleStaysInsideItsCompany(t *testing.T) {
	x := scheduleFixture(t)
	fx := x.deviceFixtureState
	org := x.scope.OrgID().String()
	foreign := legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	if _, _, err := foreign.onboarding.Repository.ActivateOrganization(t.Context(), foreign.scope, foreign.actor, foreign.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	other := foreign.scope.OrgID().String()
	otherFx := fx
	otherFx.legalFixtureState = foreign
	stranger := matrixNewPerson(t, otherFx, x.router)
	matrixAssign(t, otherFx, stranger, "OWNER", "ORG", "ACTIVE")

	x.call(t, x.router, x.owner, "save", createBody(t, "WEEKLY", stranger.member), 422, "VALIDATION_FAILED", "")
	id := x.create(t, x.owner.member)
	x.run(t)
	for _, path := range []string{"list", "save"} {
		body := map[string]any{}
		if path == "save" {
			body = x.change(t, "END", id, 1)
		}
		if status := matrixCallStatus(t, fx, x.router, stranger, x.base+"/reports/schedules/"+path, body); status != 403 && status != 404 {
			t.Fatal("foreign member on company A", path, status)
		}
	}
	out := matrixCall(t, otherFx, x.router, stranger, "/v1/orgs/"+other+"/reports/schedules/list", map[string]any{}, 200, "", "", nil)
	if len(out["schedules"].([]any)) != 0 {
		t.Fatal("listed across companies", out)
	}
	matrixCall(t, otherFx, x.router, stranger, "/v1/orgs/"+other+"/reports/schedules/save", x.change(t, "END", id, 1), 404, "NOT_FOUND", "", nil)
	count := func(scope string) int {
		var n int
		err := pgx.BeginFunc(t.Context(), x.f.Runtime, func(tx pgx.Tx) error {
			if scope != "" {
				if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, scope); err != nil {
					return err
				}
			}
			return tx.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_report_schedule_runs)+(SELECT count(*) FROM org_report_schedules)`).Scan(&n)
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(org) != 2 || count(other) != 0 || count("") != 0 {
		t.Fatal("row security", count(org), count(other), count(""))
	}
}
