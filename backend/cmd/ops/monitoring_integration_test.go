//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

// TestScheduledEvaluationOnTheReadOnlyRole drives `ops monitoring eval` the
// way the CronJob does: the role from infra/db/monitoring-role.sql, a ledger
// file and a webhook. A dead job pages once, stays quiet while it keeps
// firing, and resolves once an operator acknowledges it.
func TestScheduledEvaluationOnTheReadOnlyRole(t *testing.T) {
	f := orgtest.New(t)
	ctx := t.Context()
	script, err := os.ReadFile("../../../infra/db/monitoring-role.sql")
	if err != nil {
		t.Fatal(err)
	}
	role := "mon_" + strings.ToLower(rand.Text())
	secret := rand.Text()
	name := pgx.Identifier{role}.Sanitize()
	if _, err := f.Admin.Exec(ctx, "CREATE ROLE "+name+" LOGIN NOINHERIT PASSWORD '"+secret+"'"); err != nil {
		t.Fatal("could not create disposable monitoring role")
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := f.Admin.Exec(cleanup, "DROP OWNED BY "+name+"; DROP ROLE "+name); err != nil {
			t.Error(err)
		}
	})
	provision := strings.NewReplacer(`:'monitoring_role'`, "'"+role+"'", `:"monitoring_role"`, name).Replace(string(script))
	// A login that may write what it judges is refused.
	for _, table := range []string{"job_queue", "job_dead_acknowledgements", "org_platform_index", "coin_visits", "helpdesk_files",
		"source_checks", "module_incidents", "module_signals"} {
		if _, err := f.Admin.Exec(ctx, "GRANT UPDATE ON "+table+" TO "+name); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Admin.Exec(ctx, provision); err == nil || !strings.Contains(err.Error(), "dedicated read-only ordinary login") {
			t.Errorf("a login that writes %s = %v, want a refusal", table, err)
		}
		if _, err := f.Admin.Exec(ctx, "REVOKE UPDATE ON "+table+" FROM "+name); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if _, err := f.Admin.Exec(ctx, provision); err != nil {
			t.Fatal("provision:", err)
		}
	}

	monitor := f.ScriptRuntimePool(t, role, secret, 2)
	for _, stmt := range []string{
		"SELECT payload FROM job_queue LIMIT 1",
		"SELECT last_error FROM job_queue LIMIT 1",
		"SELECT reason FROM job_dead_acknowledgements LIMIT 1",
		"SELECT count(*) FROM organizations",
		"SELECT org_id FROM org_platform_index",
		"SELECT account_id FROM coin_visits",
		"SELECT station_id FROM coin_visits",
		"SELECT account_id FROM helpdesk_files",
		"SELECT final_key FROM helpdesk_files",
		"DELETE FROM helpdesk_files",
		"SELECT edition FROM source_checks",
		"SELECT answer FROM source_checks",
		"SELECT source FROM source_reports",
		"DELETE FROM source_checks",
		"SELECT detail FROM module_signals",
		"SELECT module FROM module_samples",
		"UPDATE module_signals SET open = false",
		"DELETE FROM module_incidents",
		"INSERT INTO job_queue (id, kind) VALUES (gen_random_uuid(), 'x')",
		"UPDATE job_queue SET status = 'done'",
		"INSERT INTO job_dead_acknowledgements (job_id, lease_token, kind, reason, operator_id) VALUES (gen_random_uuid(), 1, 'x', 'bypass', 'x')",
	} {
		if _, err := monitor.Exec(ctx, stmt); err == nil {
			t.Errorf("monitoring role ran %q", stmt)
		}
	}

	// Somebody looks at the modules, so only the rules below speak.
	if _, err := f.Admin.Exec(ctx, `INSERT INTO module_signals (module, signal, open, level, bad, clean, looked_at, look, detail)
		VALUES ('forum', 'http', false, 'HEALTHY', 0, 1, now(), 'HEALTHY', 'answered=1 failed=0 slow=0 refused=0')`); err != nil {
		t.Fatal(err)
	}
	admin := platformjobs.NewQueue(f.Admin)
	if _, err := platformjobs.Enqueue(ctx, f.Admin, "anp-import", []byte(`{}`), "", 1, time.Time{}); err != nil {
		t.Fatal(err)
	}
	job, err := admin.Claim(ctx, "anp-import", "w-1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Fail(ctx, job.ID, job.LeaseToken, 0, "anp: essential columns not found"); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var delivered []alerts.Alert
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var a alerts.Alert
		if err := json.Unmarshal(raw, &a); err != nil {
			t.Errorf("webhook body %q: %v", raw, err)
		}
		mu.Lock()
		delivered = append(delivered, a)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer hook.Close()

	dsn, err := url.Parse(f.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	dsn.User = url.UserPassword(role, secret)
	t.Setenv("ANPFUEL_ENV", "development")
	t.Setenv("ANPFUEL_DATABASE_URL", dsn.String())
	state := filepath.Join(t.TempDir(), "alerts-state.json")
	env := func(key string) string {
		switch key {
		case "ANPFUEL_MONITORING_WEBHOOK":
			return hook.URL
		case "ANPFUEL_MONITORING_STATE":
			return state
		}
		return ""
	}
	eval := func() error { return runMonitoring([]string{"eval"}, env) }
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(delivered)
	}

	if err := eval(); err == nil {
		t.Fatal("dead job evaluated as quiet")
	}
	if count() != 1 || delivered[0].Name != "jobs_dead" || delivered[0].State != alerts.StateFiring || delivered[0].Detail != "dead=1" {
		t.Fatalf("first run delivered %+v", delivered)
	}
	if err := eval(); err == nil || count() != 1 {
		t.Fatalf("second run: err %v, %d notices; want still firing and silent", err, count())
	}
	if err := admin.AcknowledgeDead(ctx, job.ID, "weekly summary, never a station file", "ops-test"); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil {
		t.Fatalf("acknowledged run = %v, want quiet", err)
	}
	if count() != 2 || delivered[1].Name != "jobs_dead" || delivered[1].State != alerts.StateResolved {
		t.Fatalf("resolution delivered %+v", delivered)
	}
	// A company waiting for the pilot reminds the operator until it is approved.
	if _, err := f.Admin.Exec(ctx, `INSERT INTO organizations(org_id) VALUES('7b0e2a54-0000-4000-8000-0000000000a1');
		UPDATE org_platform_index SET pilot=true,state='PENDING_SETUP' WHERE org_id='7b0e2a54-0000-4000-8000-0000000000a1'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 3 || delivered[2].Name != "pilots_waiting" || delivered[2].Detail != "waiting=1" || delivered[2].Severity != alerts.SeverityWarning {
		t.Fatalf("waiting company: err %v, delivered %+v", err, delivered)
	}
	if _, err := f.Admin.Exec(ctx, `UPDATE org_platform_index SET approved=true`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 4 || delivered[3].Name != "pilots_waiting" || delivered[3].State != alerts.StateResolved {
		t.Fatalf("approved company: err %v, delivered %+v", err, delivered)
	}
	// A photo that nobody compared warns the team while there is still time
	// (B-BR-BO-51). A photo with more time left stays quiet.
	if _, err := f.Admin.Exec(ctx, `INSERT INTO accounts(id,alias,status) VALUES('7b0e2a54-0000-4000-8000-0000000000b1','synthetic-driver','active');
		INSERT INTO coin_accounts(account_id,joined_at,terms_version,terms_accepted_at,updated_at) VALUES('7b0e2a54-0000-4000-8000-0000000000b1',now(),'t1',now(),now());
		INSERT INTO directory_stations(id,display_name,municipality_code,state,status) VALUES('7b0e2a54-0000-4000-8000-0000000000b2','Synthetic','5103403','MT','ACTIVE');
		INSERT INTO coin_visits(id,account_id,capture_id,station_id,received_at,coin_day,coin_week,presence,external_camera,state,coins,flags,review_state,review_deadline,settle_after,settled_at,release_at)
		SELECT gen_random_uuid(),'7b0e2a54-0000-4000-8000-0000000000b1',gen_random_uuid(),'7b0e2a54-0000-4000-8000-0000000000b2',t,t::date,t::date-(extract(isodow FROM t)::int-1),'NEAR',false,'PENDING',20,'{sample}','WAITING',t+interval '7 hours',t,t,t+interval '48 hours' FROM (SELECT now() t) x`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 4 {
		t.Fatalf("a photo with seven hours left: err %v, delivered %+v", err, delivered)
	}
	if _, err := f.Admin.Exec(ctx, `UPDATE coin_visits SET review_deadline=now()+interval '5 hours'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 5 || delivered[4].Name != "coin_reviews_due" || delivered[4].Detail != "due=1" || delivered[4].Severity != alerts.SeverityWarning {
		t.Fatalf("photo about to expire: err %v, delivered %+v", err, delivered)
	}
	if _, err := f.Admin.Exec(ctx, `UPDATE coin_visits SET review_state='APPROVED',decided_by='owner',decided_at=now()`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 6 || delivered[5].Name != "coin_reviews_due" || delivered[5].State != alerts.StateResolved {
		t.Fatalf("reviewed photo: err %v, delivered %+v", err, delivered)
	}
	// A coins visit that failed three times warns hours before its job is dead.
	// Fewer attempts, another kind and a finished or dead visit stay quiet.
	if _, err := f.Admin.Exec(ctx, `DELETE FROM job_queue;
		INSERT INTO job_queue(id,kind,status,attempts,max_attempts) VALUES
		('7b0e2a54-0000-4000-8000-0000000000c1','coins-visit','queued',2,24),(gen_random_uuid(),'anp-import','queued',3,8),
		(gen_random_uuid(),'coins-sweep','queued',4,5),(gen_random_uuid(),'coins-visit','done',5,24)`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 6 {
		t.Fatalf("no visit with three attempts: err %v, delivered %+v", err, delivered)
	}
	if _, err := f.Admin.Exec(ctx, `UPDATE job_queue SET attempts=3 WHERE id='7b0e2a54-0000-4000-8000-0000000000c1'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 7 || delivered[6].Name != "coin_visits_waiting" || delivered[6].State != alerts.StateFiring ||
		delivered[6].Detail != "waiting=1" || delivered[6].Severity != alerts.SeverityWarning {
		t.Fatalf("visit with three attempts: err %v, delivered %+v", err, delivered)
	}
	// More visits join while the fault lasts. They do not notify again each time.
	if _, err := f.Admin.Exec(ctx, `INSERT INTO job_queue(id,kind,status,attempts,max_attempts) VALUES(gen_random_uuid(),'coins-visit','queued',4,24)`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 7 {
		t.Fatalf("second waiting visit: err %v, delivered %+v", err, delivered)
	}
	// A dead visit belongs to jobs_dead.
	if _, err := f.Admin.Exec(ctx, `UPDATE job_queue SET status='dead',attempts=24 WHERE kind='coins-visit' AND status='queued'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 9 || delivered[7].Name != "jobs_dead" || delivered[7].Detail != "dead=2" ||
		delivered[8].Name != "coin_visits_waiting" || delivered[8].State != alerts.StateResolved {
		t.Fatalf("dead visits: err %v, delivered %+v", err, delivered)
	}
	// Attachments of help reports warn from 80% of their budget on
	// (B-BR-HELP-05).
	t.Setenv("ANPFUEL_HELPDESK_STORAGE_BUDGET_BYTES", "1000")
	if _, err := f.Admin.Exec(ctx, `DELETE FROM job_queue;
		INSERT INTO helpdesk_files(id,account_id,client_token,kind,declared_bytes,declared_sha256,state,created_at,held_until)
		VALUES(gen_random_uuid(),'7b0e2a54-0000-4000-8000-0000000000b1',gen_random_uuid(),'RECORDING',799,repeat('a',64),'RESERVED',now(),now()+interval '1 hour'),
			-- A reservation that lapsed holds nothing.
			(gen_random_uuid(),'7b0e2a54-0000-4000-8000-0000000000b1',gen_random_uuid(),'RECORDING',900,repeat('a',64),'RESERVED',now(),now()-interval '1 second')`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 10 || delivered[9].Name != "jobs_dead" || delivered[9].State != alerts.StateResolved {
		t.Fatalf("below the warning share: err %v, delivered %+v", err, delivered)
	}
	if _, err := f.Admin.Exec(ctx, `UPDATE helpdesk_files SET declared_bytes=800 WHERE declared_bytes=799`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 11 || delivered[10].Name != "helpdesk_storage_high" || delivered[10].Detail != "used_percent=80" ||
		delivered[10].Severity != alerts.SeverityWarning {
		t.Fatalf("at the warning share: err %v, delivered %+v", err, delivered)
	}
	if _, err := f.Admin.Exec(ctx, `DELETE FROM helpdesk_files`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 12 || delivered[11].Name != "helpdesk_storage_high" || delivered[11].State != alerts.StateResolved {
		t.Fatalf("space freed: err %v, delivered %+v", err, delivered)
	}
	// A login that still has the grants of an older role script loses the newer
	// rule only, and says so: the rules before it keep working.
	if _, err := f.Admin.Exec(ctx, `REVOKE SELECT (state, kind, declared_bytes, final_bytes, thumbnail_bytes, held_until) ON helpdesk_files FROM `+name); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 13 || delivered[12].Name != evalFailedRule || delivered[12].Detail != "code=check_failed rule=helpdesk_storage_high" {
		t.Fatalf("older grants: err %v, delivered %+v", err, delivered)
	}
	if _, err := f.Admin.Exec(ctx, `GRANT SELECT (state, kind, declared_bytes, final_bytes, thumbnail_bytes, held_until) ON helpdesk_files TO `+name); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 14 || delivered[13].Name != evalFailedRule || delivered[13].State != alerts.StateResolved {
		t.Fatalf("grants again: err %v, delivered %+v", err, delivered)
	}
	// What the daily check of the sources found is told only once somebody turned it
	// on (B-BR-HEALTH-09), and an older login loses only these rules.
	if _, err := f.Admin.Exec(ctx, `INSERT INTO source_checks (source, checked_on, state, reason, since, edition, edition_on, detail, answer, failure, failed_days, checked_at)
		SELECT v.source, current_date - v.age, v.state, v.reason, current_date - v.age, '', NULL, v.detail, 'ok', '', 0, now() - make_interval(days => v.age)
		FROM (VALUES ('anp-survey', 0, 'HELD', 'price-jump', '2026-12-13 price-jump'), ('road-tolls', 1, 'HEALTHY', '', ''),
			('road-tolls', 0, 'LATE', 'older-than-limit', ''), ('anp-fines', 0, 'OFF', 'switched-off', ''),
			('left-the-list', 3, 'LATE', 'older-than-limit', '')) AS v(source, age, state, reason, detail)`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 14 {
		t.Fatalf("the source alerts are off: err %v, delivered %+v", err, delivered[14:])
	}
	t.Setenv("ANPFUEL_SOURCE_ALERTS_ENABLED", "true")
	if err := eval(); err == nil || count() != 16 || delivered[14].Name != "sources_unhealthy" || delivered[14].Detail != "road-tolls=LATE" ||
		delivered[15].Name != "survey_held" || delivered[15].Detail != "2026-12-13 price-jump" {
		t.Fatalf("source alerts: err %v, delivered %+v", err, delivered[14:])
	}
	if err := eval(); err == nil || count() != 16 {
		t.Fatalf("the same list again: err %v, delivered %+v", err, delivered[14:])
	}
	if _, err := f.Admin.Exec(ctx, `UPDATE source_checks SET checked_at = now() - interval '31 hours', state = 'HEALTHY', reason = ''`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 19 || delivered[16].State != alerts.StateResolved || delivered[17].State != alerts.StateResolved ||
		delivered[18].Name != "source_health_stale" || delivered[18].Detail != "age_hours=31" {
		t.Fatalf("no check for 31 hours: err %v, delivered %+v", err, delivered[16:])
	}
	if _, err := f.Admin.Exec(ctx, `REVOKE SELECT (source, checked_on, state, reason, detail, checked_at) ON source_checks FROM `+name); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 20 || delivered[19].Detail != "code=check_failed rule=sources_unhealthy" {
		t.Fatalf("without the grant of the checks: err %v, delivered %+v", err, delivered[19:])
	}
	if _, err := f.Admin.Exec(ctx, `GRANT SELECT (source, checked_on, state, reason, detail, checked_at) ON source_checks TO `+name); err != nil {
		t.Fatal(err)
	}
	// The open incidents of the modules are told by level, once (B-BR-MODULE-04).
	if _, err := f.Admin.Exec(ctx, `INSERT INTO module_incidents (id, module, signal, level, detail, revision, opened_at, closed_at) VALUES
		(gen_random_uuid(), 'forum', 'http', 'BROKEN', 'answered=9 failed=9 slow=0 refused=0', 'synthetic', now(), NULL),
		(gen_random_uuid(), 'prices', 'jobs', 'DEGRADED', 'anp-import:dead=1,failing=0,late=0', 'synthetic', now(), NULL),
		(gen_random_uuid(), 'coins', 'http', 'BROKEN', 'answered=9 failed=9 slow=0 refused=0', 'synthetic', now(), now())`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 23 || delivered[20].Name != "modules_broken" || delivered[20].Detail != "forum/http" ||
		delivered[20].Severity != alerts.SeverityCritical || delivered[21].Name != "modules_degraded" || delivered[21].Detail != "prices/jobs" ||
		delivered[22].Name != evalFailedRule || delivered[22].State != alerts.StateResolved {
		t.Fatalf("open incidents: err %v, delivered %+v", err, delivered[20:])
	}
	if err := eval(); err == nil || count() != 23 {
		t.Fatalf("the same incidents again: err %v, delivered %+v", err, delivered[23:])
	}
	// They end, and then nobody looks any more (B-BR-MODULE-07).
	if _, err := f.Admin.Exec(ctx, `UPDATE module_incidents SET closed_at = now() WHERE closed_at IS NULL;
		UPDATE module_signals SET looked_at = now() - interval '21 minutes'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 26 || delivered[23].Name != "modules_broken" || delivered[23].State != alerts.StateResolved ||
		delivered[24].Name != "modules_degraded" || delivered[24].State != alerts.StateResolved ||
		delivered[25].Name != "modules_unwatched" || delivered[25].Detail != "age_minutes=21" {
		t.Fatalf("nobody looks: err %v, delivered %+v", err, delivered[23:])
	}
	// A check that failed twice is no news; its fresh looked_at resolves
	// modules_unwatched. The third time in a row fires modules_blind
	// (B-BR-MODULE-10), which ends once it answers.
	if _, err := f.Admin.Exec(ctx, `INSERT INTO module_signals (module, signal, open, level, bad, clean, looked_at, look, detail, blind)
		VALUES ('coins', 'balance-differs', false, 'HEALTHY', 0, 0, now(), 'UNKNOWN', 'code=sql_42501', 2)`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 27 || delivered[26].Name != "modules_unwatched" || delivered[26].State != alerts.StateResolved {
		t.Fatalf("two failed looks: err %v, delivered %+v", err, delivered[26:])
	}
	if _, err := f.Admin.Exec(ctx, `UPDATE module_signals SET blind = 3 WHERE module = 'coins'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 28 || delivered[27].Name != "modules_blind" || delivered[27].Severity != alerts.SeverityWarning ||
		delivered[27].State != alerts.StateFiring || delivered[27].Detail != "coins/balance-differs" {
		t.Fatalf("blind check: err %v, delivered %+v", err, delivered[26:])
	}
	if _, err := f.Admin.Exec(ctx, `UPDATE module_signals SET look = 'HEALTHY', detail = 'rows=0', blind = 0 WHERE module = 'coins' AND signal = 'balance-differs'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 29 || delivered[28].Name != "modules_blind" || delivered[28].State != alerts.StateResolved {
		t.Fatalf("blind resolved: err %v, delivered %+v", err, delivered[28:])
	}
	// An older role without module/signal/blind on module_signals still evaluates
	// modules_broken, modules_degraded and modules_unwatched.
	if _, err := f.Admin.Exec(ctx, `REVOKE SELECT (module, signal, blind) ON module_signals FROM `+name); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 30 || delivered[29].Name != evalFailedRule || delivered[29].Detail != "code=check_failed rule=modules_blind" {
		t.Fatalf("without blind column grants: err %v, delivered %+v", err, delivered[29:])
	}
	if _, err := f.Admin.Exec(ctx, `GRANT SELECT (module, signal, blind) ON module_signals TO `+name); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 31 || delivered[30].Name != evalFailedRule || delivered[30].State != alerts.StateResolved {
		t.Fatalf("blind column grants restored: err %v, delivered %+v", err, delivered[30:])
	}
	if _, err := f.Admin.Exec(ctx, `REVOKE SELECT (id, module, signal, level, detail, revision, opened_at, closed_at) ON module_incidents FROM `+name); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 32 || delivered[31].Detail != "code=check_failed rule=modules_broken" {
		t.Fatalf("without the grant of the modules: err %v, delivered %+v", err, delivered[31:])
	}
	info, err := os.Stat(state)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("ledger file = %v, %v", info, err)
	}
}
