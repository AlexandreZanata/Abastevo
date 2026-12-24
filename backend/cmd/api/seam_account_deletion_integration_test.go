//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/e2e"
	privacyadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters"
	privacyjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters/jobs"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// seedLedgerAndAlerts stores what the synced ledger and the alerts of an
// account hold, table by table. The ledger is larger than one erasure pass.
func (s seam) seedLedgerAndAlerts(account string, records int) {
	s.t.Helper()
	hash := strings.Repeat("a", 64)
	s.exec(s.t, `INSERT INTO ledger_records(account_id,dataset,id,vehicle_id,occurred_at,payload)
		SELECT $1::uuid,'expense',gen_random_uuid(),$1::uuid,now(),'{"note":"synthetic"}' FROM generate_series(1,$2::int)`, account, records)
	s.exec(s.t, `INSERT INTO ledger_operations(account_id,operation_id,payload_hash,receipt) VALUES($1,gen_random_uuid(),$2,'{}')`, account, hash)
	s.exec(s.t, `INSERT INTO ledger_segments(account_id,vehicle_id,segment_no,reason) VALUES($1::uuid,$1::uuid,2,'reset')`, account)
	s.exec(s.t, `INSERT INTO ledger_gaps(account_id,gap_id,vehicle_id,note) VALUES($1::uuid,gen_random_uuid(),$1::uuid,'synthetic note')`, account)
	s.exec(s.t, `INSERT INTO ledger_reports(account_id,year,month,timezone,totals) VALUES($1,2026,1,'UTC','{}')`, account)
	s.exec(s.t, `INSERT INTO ledger_consent(account_id,mask) VALUES($1,7)`, account)
	s.exec(s.t, `INSERT INTO alert_rules(account_id,rule_id,payload) VALUES($1,gen_random_uuid(),'{"synthetic":1}')`, account)
	s.exec(s.t, `INSERT INTO alert_operations(account_id,operation_id,payload_hash,receipt) VALUES($1,gen_random_uuid(),$2,'{}')`, account, hash)
	s.exec(s.t, `INSERT INTO alert_inbox(account_id,inbox_id,rule_id,payload) VALUES($1,gen_random_uuid(),gen_random_uuid(),'{}')`, account)
	s.exec(s.t, `INSERT INTO alert_push_tokens(account_id,token) VALUES($1::uuid,'synthetic-token-'||$1::text)`, account)
}

// seamCompany is the company both drivers work for.
const seamCompany = "00000000-0000-4000-8000-0000000005ea"

// seamID is the SQL of a stable identifier that does not name the account.
func seamID(kind, account string) string { return "md5('" + kind + ":" + account + "')::uuid" }

// seedSchedule makes the account an active member of a company that owns a
// report schedule, receives it and was once told that a file was ready. The
// replica role skips the composition guards of a real onboarding.
func (s seam) seedSchedule(account string) {
	s.t.Helper()
	member, schedule := seamID("member", account), seamID("schedule", account)
	err := pgx.BeginFunc(s.t.Context(), s.owner, func(tx pgx.Tx) error {
		for _, statement := range []string{
			`SET LOCAL session_replication_role=replica`,
			`INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,suspension_reason)
				VALUES('` + seamCompany + `',true,'Synthetic company','UTC','{OTHER}','ACTIVE','') ON CONFLICT DO NOTHING`,
			`INSERT INTO org_memberships(org_id,id,employee_id,account_id,access_model,state,created_at,started_at)
				VALUES('` + seamCompany + `',` + member + `,gen_random_uuid(),'` + account + `','EXISTING_ACCOUNT','ACTIVE',now(),now())`,
			`INSERT INTO org_report_schedules(org_id,id,operation_id,owner_membership_id,report_kind,cadence,state,recipient_membership_ids_json,next_due_at)
				VALUES('` + seamCompany + `',` + schedule + `,gen_random_uuid(),` + member + `,'rpt.period_summary.pdf','WEEKLY','ACTIVE',jsonb_build_array(` + member + `),now()+interval '1 day')`,
			`INSERT INTO org_report_schedule_runs(org_id,schedule_id,period_start,period_end,recipient_membership_id,state,export_job_id)
				VALUES('` + seamCompany + `',` + schedule + `,'2026-12-14','2026-12-20',` + member + `,'NOTIFIED',gen_random_uuid())`,
		} {
			if _, err := tx.Exec(s.t.Context(), statement); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// export asks for the account data export, has the real worker build it under
// the runtime role and returns the document.
func (s seam) export(account string) []byte {
	s.t.Helper()
	ports := privacyapp.AccountExportPorts{
		NewID: jobs.NewUUIDv4, Store: privacyadapters.AccountExportStore{Pool: s.owner},
		Enqueue: func(ctx context.Context, tx pgx.Tx, id string) error {
			_, err := jobs.Enqueue(ctx, tx, privacyjobs.AccountExportKind, privacyjobs.AccountExportPayload(id), "account-export:"+id, 5, time.Time{})
			return err
		},
	}
	request, _, err := privacyapp.RequestAccountExport(s.t.Context(), ports, account)
	if err != nil {
		s.t.Fatal(err)
	}
	s.until("the account export", "EXISTS (SELECT 1 FROM account_export_requests WHERE id=$1 AND status='READY')", request.ID)
	var document []byte
	if err := s.owner.QueryRow(s.t.Context(), "SELECT string_agg(body,''::bytea ORDER BY seq) FROM account_export_chunks WHERE request_id=$1", request.ID).Scan(&document); err != nil {
		s.t.Fatal(err)
	}
	return document
}

// naming returns every table and column whose value is one of the identifiers,
// with the number of such rows. It reads the whole database, so that a table of
// either branch cannot be forgotten by a list.
func (s seam) naming(identifiers ...string) map[string]int {
	s.t.Helper()
	rows, err := s.owner.Query(s.t.Context(), `SELECT c.table_name, c.column_name FROM information_schema.columns c
		JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE c.table_schema='public' AND t.table_type='BASE TABLE' AND c.data_type IN ('uuid','text','character varying','jsonb')`)
	if err != nil {
		s.t.Fatal(err)
	}
	var columns [][2]string
	for rows.Next() {
		var column [2]string
		if err := rows.Scan(&column[0], &column[1]); err != nil {
			s.t.Fatal(err)
		}
		columns = append(columns, column)
	}
	if err := rows.Err(); err != nil {
		s.t.Fatal(err)
	}
	out := map[string]int{}
	for _, column := range columns {
		if n := s.count(fmt.Sprintf(`%q WHERE EXISTS (SELECT 1 FROM unnest($1::text[]) i WHERE strpos(%q::text, i) > 0)`, column[0], column[1]), identifiers); n > 0 {
			out[column[0]+"."+column[1]] = n
		}
	}
	return out
}

func (s seam) identifiers(m *e2e.Member) []string {
	s.t.Helper()
	var token string
	if err := s.owner.QueryRow(s.t.Context(), "SELECT attribution_token FROM identity_contributors WHERE id::text=$1", m.Device.Contributor).Scan(&token); err != nil {
		s.t.Fatal(err)
	}
	return []string{m.ID, m.Device.Contributor, token}
}

// seamContent is what still carries content of the account after erasure
// must have run (B-BR-PR12a, B-BR-COIN-20). Fences without content are allowed.
var seamContent = map[string]string{
	"coin_accounts": "true", "coin_installations": "true", "coin_visits": "true", "coin_ledger": "true", "premium_coin_balances": "true",
	"ledger_records":    "NOT deleted OR payload<>'{}' OR occurred_at<>'epoch' OR vehicle_id<>'00000000-0000-0000-0000-000000000000'",
	"ledger_operations": "true", "ledger_segments": "true", "ledger_gaps": "true", "ledger_reports": "true", "ledger_consent": "mask<>0",
	"alert_rules": "NOT deleted OR payload<>'{}'", "alert_operations": "true", "alert_inbox": "true", "alert_push_tokens": "true",
	"account_export_requests": "true", "org_memberships": "true",
	"account_notifications": "true", "account_contributor_bindings": "true", "account_key_credentials": "true",
}

func (s seam) held(account string) map[string]int {
	s.t.Helper()
	held := map[string]int{}
	for table, content := range seamContent {
		if n := s.count(table+" WHERE account_id=$1 AND ("+content+")", account); n > 0 {
			held[table] = n
		}
	}
	return held
}

// Deleting an account with coins, visits, Premium coin time, a synced ledger,
// alerts, a push token, a ready data export and a company report schedule: the deletion commits while a coins job holds the
// account, a coins job and a coins pass run while an erasure batch is open, and
// the real worker finishes every scope.
func TestSeamAccountDeletionWithCoinsLedgerAndAlerts(t *testing.T) {
	s := newSeam(t)
	const station = 1
	prepare := func() (*e2e.Member, []shot) {
		m := s.join()
		m.Signed("/v1/coins/settings", e2e.Body{"show_guardian": true}).Want(http.StatusOK)
		if err := s.target.Operator.CoinsPast(t.Context(), m.ID, 5); err != nil {
			t.Fatal(err)
		}
		m.Signed("/v1/coins/redeem", e2e.Body{"operation_id": e2e.NewID(t), "offer": "premium-7d"}).Want(http.StatusOK)
		var shots []shot
		for _, n := range []int{5, 4} {
			p := s.send(m, n, seamBoard(t))
			s.price(p, "GASOLINE_REGULAR", 6190)
			shots = append(shots, p)
		}
		s.threeDays(t, m.ID, coinsStation(station))
		s.seedLedgerAndAlerts(m.ID, 25_000)
		s.seedSchedule(m.ID)
		var document struct {
			Sections map[string]map[string][]any `json:"sections"`
		}
		if err := json.Unmarshal(s.export(m.ID), &document); err != nil {
			t.Fatal(err)
		}
		coins := document.Sections["coins"]
		if len(coins["membership"]) != 1 || len(coins["visits"]) == 0 || len(coins["ledger"]) == 0 ||
			len(document.Sections["subscription"]["coin_balance"]) != 1 || len(document.Sections["alerts"]["rules"]) != 1 {
			t.Fatalf("the export misses data of the account: %v", coins)
		}
		return m, shots
	}
	// What the public sees of the drivers: the station title and the month.
	public := func() (names []string, guardian any) {
		reader := e2e.NewClient(t, s.target)
		month := reader.Get("/v1/community/drivers/monthly?state=MT&municipality_code=5103403").Want(http.StatusOK)
		for i := range month.Size("items") {
			names = append(names, month.Text(fmt.Sprintf("items.%d.public_alias", i)))
		}
		title := reader.Get("/v1/stations/" + coinsStation(station) + "/guardian").Want(http.StatusOK)
		return names, title.Value("guardian")
	}
	gone, shots := prepare()
	alone, title := public()
	if len(alone) != 1 || title == nil {
		t.Fatalf("the driver must be public before the deletion: %v %v", alone, title)
	}
	goneName := alone[0]
	kept, _ := prepare()
	if both, _ := public(); len(both) != 2 || !slices.Contains(both, goneName) {
		t.Fatalf("both drivers must be public before the deletion: %v", both)
	}
	identifiers := s.identifiers(gone)
	before, keptBefore := s.held(gone.ID), s.held(kept.ID)
	for table := range seamContent {
		if before[table] == 0 {
			t.Errorf("the account holds nothing in %s before the deletion: %v", table, before)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	s.drained("validate-observation", "community-consensus", "coins-visit")

	// A coins job holds the account: the visit of the second board is created
	// again while the deletion arrives.
	s.exec(t, "DELETE FROM coin_visits WHERE capture_id=$1", shots[1].capture)
	releaseVisit := s.hold(7002, "INSERT", "coin_visits", "")
	releaseBatch := s.hold(7003, "UPDATE", "ledger_records", "WHEN (OLD.account_id='"+gone.ID+"' AND OLD.payload<>'{}' AND OLD.id::text LIKE '%0')")
	var observation string
	if err := s.owner.QueryRow(t.Context(), "SELECT id FROM community_observations WHERE photo_capture_id=$1", shots[1].capture).Scan(&observation); err != nil {
		t.Fatal(err)
	}
	visitJob := func(dedupe string) {
		s.exec(t, `INSERT INTO job_queue(id,kind,payload,dedupe_key,max_attempts)
			VALUES(gen_random_uuid(),'coins-visit',jsonb_build_object('version',1,'observation_id',$1::text),$2,5)`, observation, dedupe)
	}
	visitJob("seam:held")
	s.waiting(7002)
	request := gone.Request(http.MethodPost, "/v1/accounts/deletion", gone.Session())
	answered := make(chan e2e.Answer, 1)
	go func() { answered <- gone.Send(request) }()
	s.until("the deletion behind the coins job", "EXISTS (SELECT 1 FROM pg_stat_activity WHERE wait_event_type='Lock' AND wait_event<>'advisory' AND query ILIKE '%account%')")
	releaseVisit()
	select {
	case answer := <-answered:
		answer.Want(http.StatusOK).Is("status", "deleted", "erasure_requested", true)
	case <-time.After(20 * time.Second):
		t.Fatal("the deletion did not answer")
	}
	for _, table := range []string{"coin_accounts", "coin_installations", "coin_visits", "coin_ledger", "premium_coin_balances"} {
		if n := s.count(table+" WHERE account_id=$1", gone.ID); n != 0 {
			t.Errorf("%s after the deleting transaction: %d", table, n)
		}
	}

	// An erasure batch is open. The coins work of the same account goes on in
	// the general lane and creates nothing.
	s.waiting(7003)
	visitJob("seam:during-batch")
	if err := s.target.Operator.RunJob(t.Context(), "coins-sweep"); err != nil {
		t.Fatal(err)
	}
	s.drained("coins-visit", "coins-sweep")
	if n := s.count("job_queue WHERE kind='account-erasure-reconcile' AND status='leased'"); n != 1 {
		t.Fatalf("erasure passes running during the coins work: %d", n)
	}
	releaseBatch()

	// The schedule runs a pass a minute; the test does not wait for it.
	passes := 0
	for deadline := time.Now().Add(150 * time.Second); s.count("account_erasure_requests WHERE account_id=$1 AND completed_at IS NOT NULL", gone.ID) == 0; time.Sleep(500 * time.Millisecond) {
		if time.Now().After(deadline) {
			var state string
			_ = s.owner.QueryRow(t.Context(), "SELECT to_jsonb(r)::text FROM account_erasure_requests r WHERE account_id=$1", gone.ID).Scan(&state)
			var failed []string
			_ = s.owner.QueryRow(t.Context(), "SELECT array_agg(kind||' '||status||' '||last_error) FROM job_queue WHERE status<>'done'").Scan(&failed)
			t.Fatalf("the erasure stays pending: %s, held %v, jobs %v", state, s.held(gone.ID), failed)
		}
		if s.count("account_erasure_requests WHERE account_id=$1 AND lease_nonce IS NULL AND completed_at IS NULL", gone.ID) == 1 &&
			s.count("job_queue WHERE kind='account-erasure-reconcile' AND status IN ('queued','leased')") == 0 {
			passes++
			s.exec(t, "UPDATE account_erasure_requests SET next_attempt_at='2000-01-01' WHERE account_id=$1", gone.ID)
			if err := s.target.Operator.RunJob(t.Context(), "account-erasure-reconcile"); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.drained("validate-observation", "community-consensus", "coins-visit", "coins-sweep", "account-erasure-reconcile", "account-export-build")
	t.Logf("completed after %d more passes", passes)

	if held := s.held(gone.ID); len(held) != 0 {
		t.Errorf("content that survived the erasure: %v", held)
	}
	// The export leaves in the deleting transaction, its bytes with it. The
	// company keeps its schedule, which no longer leads to the account.
	if n := s.count("account_export_chunks c JOIN account_export_requests r ON r.id=c.request_id WHERE r.account_id=$1", kept.ID); n == 0 {
		t.Error("the other account lost its export")
	}
	if all, mine := s.count("account_export_chunks"), s.count("account_export_chunks c JOIN account_export_requests r ON r.id=c.request_id WHERE r.account_id=$1", kept.ID); all != mine {
		t.Errorf("export bytes left behind: %d of %d", all-mine, all)
	}
	if n := s.count("org_memberships WHERE id=" + seamID("member", gone.ID) + " AND account_id IS NULL AND state='ENDED' AND end_reason='ACCOUNT_DELETED'"); n != 1 {
		t.Errorf("the membership of the deleted account: %d", n)
	}
	if n := s.count("org_report_schedules WHERE owner_membership_id=" + seamID("member", gone.ID)); n != 1 {
		t.Errorf("the company schedule: %d", n)
	}
	after := s.held(kept.ID)
	for table, n := range keptBefore {
		if after[table] != n {
			t.Errorf("the other account lost %s: %d, had %d", table, after[table], n)
		}
	}
	if n := s.count("account_erasure_intents WHERE account_id=$1 AND completed_at IS NULL", gone.ID); n != 0 {
		t.Errorf("open contributor intents: %d", n)
	}
	if n := s.count("job_queue WHERE status='dead'"); n != 0 {
		t.Errorf("dead jobs: %d", n)
	}
	// Every place of the database that still names the driver, each one a fence,
	// an audit, a receipt or a skeleton without content. A new table of either
	// branch that keeps the account shows up here.
	fences := []string{
		"account_binding_audit.account_id", "account_binding_audit.contributor_id",
		"account_erasure_intents.account_id", "account_erasure_intents.contributor_id", "account_erasure_requests.account_id",
		"account_session_families.account_id", "accounts.id", "alert_rules.account_id", "cloud_state.account_id",
		"driver_earning_owner_state.account_id", "evidence_sessions.contributor_ref", "identity_contributors.id",
		"identity_idempotency.contributor_id", "identity_keys.contributor_id", "identity_rate_windows.subject_digest",
		"ledger_consent.account_id", "ledger_records.account_id", "payment_billing_exits.account_id",
		"privacy_deletion_ledger.contributor_id", "privacy_deletion_ledger.contributor_ref", "privacy_requests.client_submission_id",
		"privacy_requests.contributor_id", "privacy_requests.contributor_ref", "privacy_training_consents.contributor_id",
		"privacy_training_consents.contributor_ref", "privacy_training_revocations.contributor_id",
	}
	left := s.naming(identifiers...)
	for _, name := range slices.Sorted(maps.Keys(left)) {
		if !slices.Contains(fences, name) {
			t.Errorf("%s still names the deleted driver (%d)", name, left[name])
		}
	}
	// The stored copies of the driver's photos are gone, the other's are not.
	photos := func(identity []string) int {
		return s.count(`evidence_objects o JOIN evidence_sessions e ON e.id=o.session_id
			WHERE e.contributor_ref=$1 AND o.final_deleted_at IS NULL`, identity[2])
	}
	if mine, other := photos(identifiers), photos(s.identifiers(kept)); mine != 0 || other != 2 {
		t.Errorf("stored photos after the erasure: %d of the deleted driver, %d of the other", mine, other)
	}
	names, title := public()
	if len(names) != 1 || names[0] == goneName || strings.Contains(fmt.Sprint(title), goneName) {
		t.Errorf("public answers after the erasure: %v %v", names, title)
	}
}
