//go:build integration

package migrate

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
)

// B-BR-FIS-195. Each case is counted once, a healthy one is not counted, and
// the login that reads the counts can read nothing else.
func TestFiscalHealthCountsOnlyWhatWaits(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	if _, err := Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatal(sql, err)
		}
	}
	const org, member = "00000000-0000-4000-8000-000000000101", "00000000-0000-4000-8000-000000000102"
	run(`INSERT INTO accounts(id,alias,status) VALUES ($1,'synthetic-fiscal-owner','active')`, member)
	seedFiscalJournalUpgrade(t, ctx, conn, org, member)

	suffix := strings.ToLower(rand.Text())
	monitor, owner := pgx.Identifier{"fiscal_mon_" + suffix}.Sanitize(), pgx.Identifier{"fiscal_owner_" + suffix}.Sanitize()
	run("CREATE ROLE " + monitor + " NOINHERIT")
	run("CREATE ROLE " + owner + " NOINHERIT")
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		admin, err := pgx.Connect(clean, dsn)
		if err != nil {
			t.Error(err)
			return
		}
		defer admin.Close(clean)
		if _, err := admin.Exec(clean, "RESET ROLE; ALTER FUNCTION public.fiscal_health() OWNER TO CURRENT_USER; DROP OWNED BY "+
			monitor+","+owner+"; DROP ROLE "+monitor+","+owner); err != nil {
			t.Error(err)
		}
	})
	as := func(role, sql string) error {
		t.Helper()
		run("SET ROLE " + role)
		_, err := conn.Exec(ctx, sql)
		run("RESET ROLE")
		return err
	}
	if as(monitor, "SELECT * FROM public.fiscal_health()") == nil {
		t.Fatal("PUBLIC may read the health counts")
	}
	run("GRANT USAGE ON SCHEMA public TO " + monitor)
	run("GRANT EXECUTE ON FUNCTION public.fiscal_health() TO " + monitor)
	for _, table := range slices.Concat(fiscalHistory, fiscalResolutions, fiscalClosed, slices.Collect(maps.Keys(fiscalLater))) {
		if as(monitor, "SELECT count(*) FROM public."+table) == nil {
			t.Errorf("the monitoring login reads %s", table)
		}
	}

	names := []string{"nfe_review", "nfe_stuck", "dps_review", "dps_stuck", "event_review", "event_stuck",
		"billing_unmatched", "billing_unsettled", "billing_overdue", "billing_rejected", "billing_abandoned"}
	health := func(step string, want map[string]int64) {
		t.Helper()
		run("SET ROLE " + monitor)
		defer run("RESET ROLE")
		rows, err := conn.Query(ctx, "SELECT signal,cases,oldest_seconds FROM public.fiscal_health()")
		if err != nil {
			t.Fatal(step, err)
		}
		if columns := rows.FieldDescriptions(); len(columns) != 3 {
			t.Fatal(step, "columns", len(columns))
		}
		at := 0
		for rows.Next() {
			var signal string
			var cases, oldest int64
			if err := rows.Scan(&signal, &cases, &oldest); err != nil {
				t.Fatal(step, err)
			}
			if at >= len(names) || signal != names[at] || cases != want[signal] || cases == 0 && oldest != 0 || cases > 0 && oldest <= 0 {
				t.Errorf("%s: %s cases %d want %d, oldest %d", step, signal, cases, want[signal], oldest)
			}
			at++
		}
		if err := rows.Err(); err != nil || at != len(names) {
			t.Fatal(step, at, err)
		}
	}
	health("fresh journals", nil)

	// The clock of the stored evidence moves back; the product cannot do this.
	age := func(table, column string, by string) {
		t.Helper()
		run("SET session_replication_role=replica")
		run(fmt.Sprintf("UPDATE public.%s SET %s=%s-$1::interval", table, column, column), by)
		run("RESET session_replication_role")
	}
	age("org_fiscal_nfe_steps", "recorded_at", "10 minutes")
	health("inside the planned wait", nil)
	age("org_fiscal_nfe_steps", "recorded_at", "10 minutes")
	health("one job past it", map[string]int64{"nfe_stuck": 1})
	age("org_fiscal_dps_steps", "recorded_at", "20 minutes")
	health("one job in each journal", map[string]int64{"nfe_stuck": 1, "dps_stuck": 1})

	remove := func(sql string) {
		t.Helper()
		run("SET session_replication_role=replica")
		run("DELETE FROM public." + sql)
		run("RESET session_replication_role")
	}
	step := func(table, stage string, check int, evidence any) {
		t.Helper()
		run(fmt.Sprintf(`INSERT INTO public.%[1]s(org_id,operation_id,actor_membership_id,revision,stage,checks,
			prior_revision,prior_stage,prior_checks,evidence_box,recorded_at)
			SELECT org_id,operation_id,actor_membership_id,revision+1,$1,checks+$2,revision,stage,checks,$3,now()-interval '2 minutes'
			FROM public.%[1]s ORDER BY revision DESC LIMIT 1`, table), stage, check, evidence)
	}
	sealed := make([]byte, 36)
	for range 3 {
		step("org_fiscal_nfe_steps", "CHECKING", 1, nil)
	}
	health("a check moved the job again", map[string]int64{"dps_stuck": 1})
	step("org_fiscal_nfe_steps", "REVIEW", 0, nil)
	health("review waits at once", map[string]int64{"nfe_review": 1, "dps_stuck": 1})
	step("org_fiscal_dps_steps", "MATCHED", 0, sealed)
	health("matched does not wait", map[string]int64{"nfe_review": 1})
	remove("org_fiscal_dps_steps WHERE stage='MATCHED'")
	remove("org_fiscal_document_states WHERE state='MATCHED'")
	step("org_fiscal_dps_steps", "REJECTED", 0, sealed)
	age("org_fiscal_dps_steps", "recorded_at", "2 days")
	health("rejected does not wait", map[string]int64{"nfe_review": 1})
	// An audited abandonment is final too. This one follows a fresh reservation;
	// the replica role skips the audit reference of its command.
	run("SET session_replication_role=replica")
	for _, table := range []string{"org_fiscal_nfe", "org_fiscal_dps"} {
		run("DELETE FROM public." + table + "_steps")
		run(fmt.Sprintf(`INSERT INTO public.%[1]s_steps(org_id,operation_id,actor_membership_id,revision,stage,checks,recorded_at)
			SELECT org_id,operation_id,$1,1,'RESERVED',0,now()-interval '3 days' FROM public.%[1]s_jobs`, table), member)
		run(fmt.Sprintf(`INSERT INTO public.%[1]s_steps(org_id,operation_id,actor_membership_id,revision,stage,checks,
			prior_revision,prior_stage,prior_checks,command_id,recorded_at)
			SELECT org_id,operation_id,actor_membership_id,2,'ABANDONED',0,1,'RESERVED',0,gen_random_uuid(),now()-interval '2 days'
			FROM public.%[1]s_steps`, table))
	}
	run("RESET session_replication_role")
	health("abandoned does not wait", nil)
	remove("org_fiscal_nfe_steps WHERE stage='ABANDONED'")
	step("org_fiscal_nfe_steps", "SIGNING", 0, nil)
	remove("org_fiscal_dps_steps")
	health("a job without any step", map[string]int64{"dps_stuck": 1})
	remove("org_fiscal_dps_jobs")
	remove("org_fiscal_nfe_steps")
	remove("org_fiscal_nfe_jobs")
	health("no journal", nil)

	// B-BR-FIS-222. The replica role skips the references of this event.
	pending := func(stage string, checks int, minutes int) {
		t.Helper()
		run("SET session_replication_role=replica")
		run("DELETE FROM org_fiscal_event_steps")
		run(`INSERT INTO org_fiscal_event_jobs(org_id,operation_id,actor_membership_id,document_operation_id,document_revision,document_stage,document_checks,
			issuer_key,model,kind,sequence,attempt,lot_no,source_box) VALUES($1,$2,$2,$1,5,'MATCHED',0,repeat('a',64),'65','110111',1,1,1,$3) ON CONFLICT DO NOTHING`, org, member, sealed)
		if stage != "" {
			prior := map[string]string{"SENDING": "SIGNED", "REVIEW": "CHECKING", "ABANDONED": "SIGNED"}[stage]
			run(`INSERT INTO org_fiscal_event_steps(org_id,operation_id,actor_membership_id,revision,stage,checks,prior_revision,prior_stage,prior_checks,command_id,recorded_at)
				VALUES($1,$2,$2,4,$3,$4,3,$5,$4,CASE WHEN $3::text='ABANDONED' THEN gen_random_uuid() END,now()-make_interval(mins=>$6))`, org, member, stage, checks, prior, minutes)
		}
		run("RESET session_replication_role")
	}
	pending("SENDING", 0, 10)
	health("event inside the planned wait", nil)
	pending("SENDING", 0, 16)
	health("event past it", map[string]int64{"event_stuck": 1})
	pending("REVIEW", 3, 1)
	health("event waits for a person", map[string]int64{"event_review": 1})
	pending("ABANDONED", 0, 60)
	health("abandoned event does not wait", nil)
	pending("", 0, 0)
	health("an event without any step", map[string]int64{"event_stuck": 1})
	remove("org_fiscal_event_jobs")
	health("no event", nil)

	digest := func(value string) string {
		if value == "" {
			return ""
		}
		sum := sha256.Sum256([]byte(value))
		return hex.EncodeToString(sum[:])
	}
	reserve := func(id, operation string, minutes int) {
		t.Helper()
		run("SELECT set_config('anpfuel.org_id',$1,false)", org)
		run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
			VALUES ($1,$2,$3,'fiscal.ledger','fiscal',$2,repeat('a',64))`, org, operation, member)
		run(`INSERT INTO fiscal_checkouts(org_id,operation_id,actor_membership_id,plan,reference_digest,nonce,link_digest,link_url_digest,created_at)
			VALUES ($1,$2,$3,'STARTER',$4,decode(repeat('07',32),'hex'),$5,$6,now()-make_interval(mins=>$7))`,
			org, operation, member, digest("reference"+id), digest("link"+id), digest("url"+id), minutes)
	}
	event := func(kind, id string, minutes int, valid bool, end time.Time, status string) {
		t.Helper()
		link, session, invoice, subscription := "", "", digest("invoice"+id), digest("subscription"+id)
		if strings.HasPrefix(kind, "checkout.session.") {
			link, session = digest("link"+id), digest("session"+id)
		}
		if kind == "invoice_payment.paid" {
			subscription = ""
		}
		run(`INSERT INTO fiscal_stripe_events(event_digest,payload_hash,event_type,reference_digest,session_digest,subscription_digest,customer_digest,
			invoice_digest,intent_digest,charge_digest,dispute_digest,plan,status,created_unix,start_unix,end_unix,paid_unix,amount,refunded,
			valid,initial,cancelling,disputed,link_digest,received_at) VALUES ($1,decode(repeat('00',32),'hex'),$2,'',$3,$4,'',$5,'','','','STARTER',$6,
			1,1,$7,1,2990,0,$8,true,false,false,$9,now()-make_interval(mins=>$10))`,
			digest(rand.Text()), kind, session, subscription, invoice, status, end.Unix(), valid, link, minutes)
	}
	soon, past := time.Now().Add(20*24*time.Hour), time.Now().Add(-7*time.Hour)
	const first, second = "00000000-0000-4000-8000-000000000301", "00000000-0000-4000-8000-000000000302"
	reserve("a", first, 50)
	health("reservation still usable", nil)
	reserve("b", second, 70)
	health("nobody finished one", map[string]int64{"billing_abandoned": 1})
	event("checkout.session.expired", "b", 5, true, soon, "expired")
	health("the provider ended it", nil)
	remove("fiscal_stripe_events WHERE event_type='checkout.session.expired'")
	run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
		VALUES ($1,'00000000-0000-4000-8000-000000000303',$2,'fiscal.ledger','fiscal',$3,repeat('b',64))`, org, member, second)
	run(`INSERT INTO fiscal_checkout_resolutions(org_id,checkout_id,operation_id,reason)
		VALUES ($1,$2,'00000000-0000-4000-8000-000000000303','link.unused')`, org, second)
	health("an operator freed it", nil)
	remove("fiscal_checkout_resolutions")
	event("checkout.session.completed", "b", 30, true, soon, "complete")
	health("completed a moment ago", nil)
	event("checkout.session.completed", "b", 61, true, soon, "complete")
	health("completed twice, one case", map[string]int64{"billing_unsettled": 1})
	event("invoice.paid", "b", 60, true, past, "paid")
	event("customer.subscription.created", "b", 60, true, soon, "active")
	health("payment never linked, term ended", map[string]int64{"billing_unsettled": 1, "billing_overdue": 1})
	event("invoice_payment.paid", "b", 60, true, soon, "paid")
	health("term ended without renewal", map[string]int64{"billing_overdue": 1})
	event("invoice.paid", "b", 5, true, soon, "paid")
	health("renewed", nil)
	event("invoice.paid", "c", 59, true, soon, "paid")
	health("another payment just arrived", nil)
	event("invoice.paid", "d", 90, true, soon, "paid")
	event("invoice.paid", "d", 80, true, soon, "paid")
	health("money without a reservation, one case", map[string]int64{"billing_unmatched": 1})
	event("invoice.paid", "e", 60, false, soon, "paid")
	health("a scoped event that was refused", map[string]int64{"billing_unmatched": 1, "billing_rejected": 1})
	event("invoice.paid", "f", 25*60, false, soon, "paid")
	health("refused yesterday", map[string]int64{"billing_unmatched": 1, "billing_rejected": 1})

	// An owner without BYPASSRLS would see no company. That is an error, never
	// a healthy answer.
	run("ALTER FUNCTION public.fiscal_health() OWNER TO " + owner)
	run("GRANT USAGE ON SCHEMA public TO " + owner)
	run("GRANT SELECT ON ALL TABLES IN SCHEMA public TO " + owner)
	run("GRANT EXECUTE ON FUNCTION public.fiscal_health() TO " + monitor)
	if err := as(monitor, "SELECT * FROM public.fiscal_health()"); err == nil || !strings.Contains(err.Error(), "cannot see every company") {
		t.Fatal("an ordinary owner answered:", err)
	}
}
