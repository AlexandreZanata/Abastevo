//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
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

	qviews "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/backoffice"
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
		"SELECT count(*) FROM fiscal_stripe_events",
		"SELECT count(*) FROM fiscal_checkouts",
		"SELECT stage FROM org_fiscal_nfe_steps",
		"SELECT stage FROM org_fiscal_dps_steps",
		"SELECT title FROM forum_posts",
		"SELECT body_text FROM forum_posts",
		"SELECT author_account_id FROM forum_posts",
		"SELECT failure_code FROM forum_post_schedules",
		"SELECT admin_audit_ref FROM forum_post_schedules",
		"DELETE FROM forum_post_schedules",
		"SELECT detail FROM module_signals",
		"SELECT module FROM module_samples",
		"UPDATE module_signals SET open = false",
		"DELETE FROM module_incidents",
		"UPDATE forum_posts SET revision = 1",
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
	broken := true
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var a alerts.Alert
		if err := json.Unmarshal(raw, &a); err != nil {
			t.Errorf("webhook body %q: %v", raw, err)
		}
		mu.Lock()
		defer mu.Unlock()
		if broken {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		delivered = append(delivered, a)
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

	// A run that could tell nobody leaves no ledger, so its age tells the host.
	if err := eval(); err == nil || !strings.Contains(err.Error(), `notify "jobs_dead"`) {
		t.Fatalf("broken route = %v, want the undelivered rule", err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("a run that told nobody kept a ledger: %v", err)
	}
	mu.Lock()
	broken = false
	mu.Unlock()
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
	if _, err := f.Admin.Exec(ctx, `GRANT SELECT (source, checked_on, state, reason, detail, checked_at) ON source_checks TO `+name+`;
		UPDATE source_checks SET checked_at = now()`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 22 {
		t.Fatalf("sources well again: err %v, delivered %+v", err, delivered[20:])
	}
	// A scheduled post that needs a person is told with the number that the start
	// screen of the backoffice shows (B-BR-FOR-20), and never with its text.
	if _, err := f.Admin.Exec(ctx, `INSERT INTO forum_posts(id,kind,category,title,source_id,revision)
		SELECT ('00000000-0000-4000-8000-00000000010'||n)::uuid,'EDITORIAL','FUELS','Synthetic title '||n,'00000000-0000-0000-0000-000000000001',2 FROM generate_series(1,5) n;
		INSERT INTO forum_post_schedules(post_id,publish_at,approved_revision,format,state,failure_code,admin_audit_ref,created_at,updated_at)
		SELECT ('00000000-0000-4000-8000-00000000010'||n)::uuid, now()+delay::interval, approved, 'NEWS', state, code, 'audit', now(), now()
		FROM (VALUES (1,'1 day',2,'SCHEDULED',NULL),    -- waits as approved
		             (2,'-4 minutes',2,'SCHEDULED',NULL), -- the worker may still take it
		             (3,'-1 day',1,'PUBLISHED',NULL)    -- went out and was edited later
		) v(n,delay,approved,state,code)`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 22 {
		t.Fatalf("an agenda in order: err %v, delivered %+v", err, delivered[22:])
	}
	for i, needs := range []struct{ name, stmt string }{
		{"late", `UPDATE forum_post_schedules SET publish_at=now()-interval '6 minutes' WHERE post_id='00000000-0000-4000-8000-000000000102'`},
		{"edited after the approval", `INSERT INTO forum_post_schedules(post_id,publish_at,approved_revision,format,admin_audit_ref,created_at,updated_at)
			VALUES('00000000-0000-4000-8000-000000000104',now()+interval '1 day',1,'NEWS','audit',now(),now())`},
		{"refused", `INSERT INTO forum_post_schedules(post_id,publish_at,approved_revision,format,state,failure_code,admin_audit_ref,created_at,updated_at)
			VALUES('00000000-0000-4000-8000-000000000105',now()-interval '1 day',2,'NEWS','FAILED','missing-rights','audit',now(),now())`},
	} {
		if _, err := f.Admin.Exec(ctx, needs.stmt); err != nil {
			t.Fatal(err)
		}
		backoffice, err := qviews.New(f.Admin).CountForumAgendaProblems(ctx)
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("problems=%d", backoffice)
		if err := eval(); err == nil || backoffice != int64(i+1) || count() != 23+i || delivered[22+i].Name != "forum_agenda_problems" ||
			delivered[22+i].State != alerts.StateFiring || delivered[22+i].Severity != alerts.SeverityWarning || delivered[22+i].Detail != want {
			t.Fatalf("%s: err %v, want %s, delivered %+v", needs.name, err, want, delivered[22:])
		}
	}
	if err := eval(); err == nil || count() != 25 {
		t.Fatalf("the same posts again: err %v, delivered %+v", err, delivered[25:])
	}
	// A login without the new grant loses this rule only: a dead job and a held
	// week are still told.
	if _, err := f.Admin.Exec(ctx, `REVOKE SELECT (post_id, state, approved_revision, publish_at) ON forum_post_schedules FROM `+name+`;
		REVOKE SELECT (id, revision) ON forum_posts FROM `+name+`;
		INSERT INTO job_queue(id,kind,status,attempts,max_attempts) VALUES(gen_random_uuid(),'anp-import','dead',8,8);
		UPDATE source_checks SET state='HELD',reason='price-jump' WHERE source='anp-survey'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 28 || delivered[25].Name != "jobs_dead" || delivered[26].Name != "survey_held" ||
		delivered[27].Name != evalFailedRule || delivered[27].Detail != "code=check_failed rule=forum_agenda_problems" {
		t.Fatalf("without the grant of the agenda: err %v, delivered %+v", err, delivered[25:])
	}
	if _, err := f.Admin.Exec(ctx, provision+`;
		DELETE FROM job_queue; UPDATE source_checks SET state='HEALTHY',reason='';
		DELETE FROM forum_post_schedules WHERE state<>'PUBLISHED'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 32 {
		t.Fatalf("an agenda without problems: err %v, delivered %+v", err, delivered[28:])
	}
	for _, notice := range delivered[28:] {
		if notice.State != alerts.StateResolved {
			t.Errorf("not resolved: %+v", notice)
		}
	}
	// The open incidents of the modules are told by level, once (B-BR-MODULE-04).
	if _, err := f.Admin.Exec(ctx, `INSERT INTO module_incidents (id, module, signal, level, detail, revision, opened_at, closed_at) VALUES
		(gen_random_uuid(), 'forum', 'http', 'BROKEN', 'answered=9 failed=9 slow=0 refused=0', 'synthetic', now(), NULL),
		(gen_random_uuid(), 'prices', 'jobs', 'DEGRADED', 'anp-import:dead=1,failing=0,late=0', 'synthetic', now(), NULL),
		(gen_random_uuid(), 'coins', 'http', 'BROKEN', 'answered=9 failed=9 slow=0 refused=0', 'synthetic', now(), now())`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 34 || delivered[32].Name != "modules_broken" || delivered[32].Detail != "forum/http" ||
		delivered[32].Severity != alerts.SeverityCritical || delivered[33].Name != "modules_degraded" || delivered[33].Detail != "prices/jobs" {
		t.Fatalf("open incidents: err %v, delivered %+v", err, delivered[32:])
	}
	if err := eval(); err == nil || count() != 34 {
		t.Fatalf("the same incidents again: err %v, delivered %+v", err, delivered[34:])
	}
	// They end, and then nobody looks any more (B-BR-MODULE-07).
	if _, err := f.Admin.Exec(ctx, `UPDATE module_incidents SET closed_at = now() WHERE closed_at IS NULL;
		UPDATE module_signals SET looked_at = now() - interval '21 minutes'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 37 || delivered[34].Name != "modules_broken" || delivered[34].State != alerts.StateResolved ||
		delivered[35].Name != "modules_degraded" || delivered[35].State != alerts.StateResolved ||
		delivered[36].Name != "modules_unwatched" || delivered[36].Detail != "age_minutes=21" {
		t.Fatalf("nobody looks: err %v, delivered %+v", err, delivered[34:])
	}
	// A check that failed twice is no news; its fresh looked_at resolves
	// modules_unwatched. The third time in a row fires modules_blind
	// (B-BR-MODULE-10), which ends once it answers.
	if _, err := f.Admin.Exec(ctx, `INSERT INTO module_signals (module, signal, open, level, bad, clean, looked_at, look, detail, blind)
		VALUES ('coins', 'balance-differs', false, 'HEALTHY', 0, 0, now(), 'UNKNOWN', 'code=sql_42501', 2)`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 38 || delivered[37].Name != "modules_unwatched" || delivered[37].State != alerts.StateResolved {
		t.Fatalf("two failed looks: err %v, delivered %+v", err, delivered[37:])
	}
	if _, err := f.Admin.Exec(ctx, `UPDATE module_signals SET blind = 3 WHERE module = 'coins'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 39 || delivered[38].Name != "modules_blind" || delivered[38].Severity != alerts.SeverityWarning ||
		delivered[38].State != alerts.StateFiring || delivered[38].Detail != "coins/balance-differs" {
		t.Fatalf("blind check: err %v, delivered %+v", err, delivered[37:])
	}
	if _, err := f.Admin.Exec(ctx, `UPDATE module_signals SET look = 'HEALTHY', detail = 'rows=0', blind = 0 WHERE module = 'coins' AND signal = 'balance-differs'`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 40 || delivered[39].Name != "modules_blind" || delivered[39].State != alerts.StateResolved {
		t.Fatalf("blind resolved: err %v, delivered %+v", err, delivered[39:])
	}
	// An older role without module/signal/blind on module_signals still evaluates
	// modules_broken, modules_degraded and modules_unwatched.
	if _, err := f.Admin.Exec(ctx, `REVOKE SELECT (module, signal, blind) ON module_signals FROM `+name); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 41 || delivered[40].Name != evalFailedRule || delivered[40].Detail != "code=check_failed rule=modules_blind" {
		t.Fatalf("without blind column grants: err %v, delivered %+v", err, delivered[40:])
	}
	if _, err := f.Admin.Exec(ctx, `GRANT SELECT (module, signal, blind) ON module_signals TO `+name); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 42 || delivered[41].Name != evalFailedRule || delivered[41].State != alerts.StateResolved {
		t.Fatalf("blind column grants restored: err %v, delivered %+v", err, delivered[41:])
	}
	if _, err := f.Admin.Exec(ctx, `REVOKE SELECT (id, module, signal, level, detail, revision, opened_at, closed_at) ON module_incidents FROM `+name); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || count() != 43 || delivered[42].Detail != "code=check_failed rule=modules_broken" {
		t.Fatalf("without the grant of the modules: err %v, delivered %+v", err, delivered[42:])
	}
	if _, err := f.Admin.Exec(ctx, provision+`; UPDATE module_signals SET looked_at = now()`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != 44 {
		t.Fatalf("somebody looks again: err %v, delivered %+v", err, delivered[43:])
	}
	// The role script refuses a login that could change what it judges.
	for _, table := range []string{"forum_posts", "forum_post_schedules", "module_incidents", "module_signals"} {
		if _, err := f.Admin.Exec(ctx, "GRANT UPDATE ON "+table+" TO "+name); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Admin.Exec(ctx, provision); err == nil {
			t.Errorf("the role script accepted a login that writes %s", table)
		}
		if _, err := f.Admin.Exec(ctx, "REVOKE UPDATE ON "+table+" FROM "+name); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ANPFUEL_SOURCE_ALERTS_ENABLED", "false")
	if err := eval(); err != nil {
		t.Fatalf("clean again: err %v, delivered %+v", err, delivered[44:])
	}
	// A signed event that names no company still becomes a count (B-BR-FIS-195),
	// and only after somebody turned the rule on.
	quiet := count()
	if _, err := f.Admin.Exec(ctx, `INSERT INTO fiscal_stripe_events(event_digest,payload_hash,event_type,reference_digest,session_digest,
		subscription_digest,customer_digest,invoice_digest,intent_digest,charge_digest,dispute_digest,plan,status,created_unix,start_unix,end_unix,
		paid_unix,amount,refunded,valid,initial,cancelling,disputed) VALUES(repeat('a',64),decode(repeat('00',32),'hex'),'invoice.paid','','',
		repeat('b',64),'',repeat('c',64),'','','','','',1,0,0,0,0,0,false,false,false,false)`); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err != nil || count() != quiet {
		t.Fatalf("the Fiscal rule is off: err %v, delivered %+v", err, delivered[quiet:])
	}
	t.Setenv("ANPFUEL_FISCAL_ALERTS_ENABLED", "true")
	if err := eval(); err == nil || count() != quiet+1 || delivered[quiet].Name != "fiscal_attention" || delivered[quiet].Detail != "billing_rejected=1" ||
		delivered[quiet].Severity != alerts.SeverityWarning {
		t.Fatalf("Fiscal alert: err %v, delivered %+v", err, delivered[quiet:])
	}
	if _, err := f.Admin.Exec(ctx, `REVOKE EXECUTE ON FUNCTION fiscal_health() FROM `+name); err != nil {
		t.Fatal(err)
	}
	if err := eval(); err == nil || delivered[count()-1].Detail != "code=check_failed rule=fiscal_attention" {
		t.Fatalf("without the Fiscal grant: err %v, delivered %+v", err, delivered[quiet:])
	}
	info, err := os.Stat(state)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("ledger file = %v, %v", info, err)
	}
}
