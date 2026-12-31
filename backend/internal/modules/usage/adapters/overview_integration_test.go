//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestOverviewImportIsAtomicBoundedAndIdempotent(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 19, 2, 59, 59, 0, time.UTC)
	last := "2026-12-18"
	first := domain.AddDays(last, 1-domain.RetentionDays)
	const operator = "synthetic-original"
	rows := map[string]int64{first: 1, last: 0, "2026-12-17": 2147483647}
	if err := e.store.Import(ctx, rows, operator, now); err != nil {
		t.Fatal(err)
	}
	// Replaying the same report must preserve the original import attribution.
	if err := e.store.Import(ctx, rows, "synthetic-replay", now); err != nil {
		t.Fatal(err)
	}
	if err := e.store.Import(ctx, map[string]int64{last: 2}, "synthetic-correction", now); err != nil {
		t.Fatal(err)
	}
	rows[last] = 2
	for _, bad := range []struct {
		rows  map[string]int64
		actor string
	}{
		{nil, operator}, {map[string]int64{last: 1}, "  "}, {map[string]int64{last: 1}, strings.Repeat("x", 101)},
		{map[string]int64{"2026-12-19": 1}, operator}, {map[string]int64{domain.AddDays(first, -1): 1}, operator},
		{map[string]int64{last: -1}, operator}, {map[string]int64{last: 2147483648}, operator},
		// The older valid row is written before pgDay encounters the invalid one.
		{map[string]int64{first: 999, "2026-02-30": 1}, operator},
	} {
		if err := e.store.Import(ctx, bad.rows, bad.actor, now); err == nil {
			t.Fatalf("accepted invalid import: %v", bad.rows)
		}
	}
	if _, _, err := e.store.Summary(ctx, "2026-02-30", last); err == nil {
		t.Fatal("accepted malformed summary day")
	}
	report, got, err := e.store.Summary(ctx, first, last)
	if err != nil || !reflect.DeepEqual(got, rows) || report.LastPlay != last {
		t.Fatalf("summary after corrections and rejected writes: %+v %v %v", report, got, err)
	}
	var original, corrected int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE operator_id=$1),count(*) FILTER(WHERE operator_id='synthetic-correction') FROM usage_play_installs`, operator).Scan(&original, &corrected); err != nil || original != 2 || corrected != 1 {
		t.Fatalf("attribution counts: %d/%d %v", original, corrected, err)
	}
	if err := e.store.Add(ctx, nil, domain.AddDays(first, 1)); err != nil {
		t.Fatal(err)
	}
	delete(rows, first)
	_, got, err = e.store.Summary(ctx, first, last)
	if err != nil || !reflect.DeepEqual(got, rows) {
		t.Fatalf("retention removed wrong dates: %v %v", got, err)
	}
	if err := e.store.Import(ctx, map[string]int64{"2026-12-19": 0}, operator, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"INSERT INTO usage_play_installs(day,installs,operator_id) VALUES('2026-12-12',-1,'synthetic')",
		"INSERT INTO usage_play_installs(day,installs,operator_id) VALUES('2026-12-12',2147483648,'synthetic')",
		"INSERT INTO usage_play_installs(day,installs,operator_id) VALUES('infinity',1,'synthetic')",
		"INSERT INTO usage_daily_counts(day,step,count) VALUES('2026-12-12','visits:city',1)",
		"INSERT INTO usage_daily_counts(day,step,count) VALUES('2026-12-12','visit:/raw',1)",
	} {
		_, err := e.pool.Exec(ctx, query)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23514" {
			t.Fatalf("wanted a SQL constraint refusal for %s, got %v", query, err)
		}
	}
	var privileged bool
	if err := e.pool.QueryRow(ctx, `SELECT rolsuper OR rolbypassrls OR has_table_privilege('usage_play_installs','TRUNCATE') FROM pg_roles WHERE rolname=current_user`).Scan(&privileged); err != nil || privileged {
		t.Fatalf("runtime privilege: %v %v", privileged, err)
	}
}

func TestOverviewConcurrentPlayImportsNeverMixSnapshots(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	now := time.Date(2026, 12, 19, 16, 0, 0, 0, time.UTC)
	const writers = 16
	start := make(chan struct{})
	errs := make(chan error, writers)
	for i := 1; i <= writers; i++ {
		go func() {
			<-start
			counts := map[string]int64{"2026-12-17": int64(i), "2026-12-18": int64(i * 100), "2026-12-19": int64(i * 10)}
			errs <- e.store.Import(ctx, counts, fmt.Sprintf("synthetic-worker-%d", i), now)
		}()
	}
	close(start)
	for range writers {
		if err := <-errs; err != nil {
			t.Errorf("concurrent import: %v", err)
		}
	}
	_, got, err := e.store.Summary(ctx, "2026-12-17", "2026-12-19")
	i := got["2026-12-17"]
	if err != nil || len(got) != 3 || i < 1 || i > writers || got["2026-12-18"] != i*100 || got["2026-12-19"] != i*10 {
		t.Fatalf("torn or added report: %v %v", got, err)
	}
	var matching int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM usage_play_installs WHERE operator_id=$1`, fmt.Sprintf("synthetic-worker-%d", i)).Scan(&matching); err != nil || matching != 3 {
		t.Fatalf("operator mismatch: %d %v", matching, err)
	}
}

func TestOverviewRuntimeAggregationAndPrivacy(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 19, 2, 59, 0, 0, time.UTC)
	const last = "2026-12-18"
	const before = "2026-12-17"
	const outside = "2026-12-16"
	if err := e.store.Import(ctx, map[string]int64{before: 0, outside: 4}, "synthetic-operator", now); err != nil {
		t.Fatal(err)
	}
	if err := e.store.Add(ctx, map[application.Key]int64{
		{Day: last, Step: "visit:home"}: 8, {Day: last, Step: "visit:guide"}: 2, {Day: last, Step: "play_click:guide"}: 5,
		{Day: before, Step: "visit:guide"}: 3, {Day: before, Step: "play_click:pauta"}: 8,
		{Day: last, Step: "requests:MT"}: 2, {Day: before, Step: "requests:MT"}: 3, {Day: before, Step: "requests:PR"}: 1,
		{Day: last, Step: "accounts:MT"}: 4, {Day: before, Step: "accounts:SP"}: 2, {Day: last, Step: "visits:SP"}: 8,
		{Day: last, Step: "visits:unknown"}: 2, {Day: before, Step: "visits:MT"}: 3,
		{Day: last, Step: "errors_5xx"}: 1, {Day: last, Step: "checkouts"}: 2, {Day: before, Step: "editions"}: 1,
		{Day: outside, Step: "requests:SP"}: 500, {Day: outside, Step: "visit:prices"}: 200,
	}, ""); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `INSERT INTO accounts(id,alias,status) VALUES (gen_random_uuid(),'synthetic-alias','active');
 INSERT INTO job_queue(id,kind,status) SELECT gen_random_uuid(),'synthetic-job',state FROM unnest(ARRAY['queued','leased','failed','dead','done']) state`)
	dashboard := application.Dashboard{Store: e.store, Now: func() time.Time { return now }, Schema: func(context.Context) bool { return true }}
	got, err := dashboard.Report(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Health.Database || !got.Health.Schema || got.Health.PoolTotal < 1 || got.Health.Pending != 2 || got.Health.Failed != 2 || got.Accounts != 1 || got.LastPlay != before {
		t.Fatalf("overview health: %+v", got)
	}
	if len(got.Days) != 2 || got.Days[0] != (application.Daily{Day: last, Visits: 10, PlayClicks: 5, Requests: 2, Errors: 1, Checkouts: 2}) || got.Days[1].Installs == nil || *got.Days[1].Installs != 0 || got.Days[1].Requests != 4 || got.Days[1].Editions != 1 || got.Days[1].PlayClicks != 8 {
		t.Fatalf("calendar and Play coverage: %+v", got.Days)
	}
	expected := []application.Region{{Region: "MT", Requests: 5}, {Region: "SP", Visits: 8}, {Region: "other", Visits: 3, Requests: 1, Accounts: 6}, {Region: "unknown", Visits: 2}}
	if !reflect.DeepEqual(got.Regions, expected) {
		t.Fatalf("privacy threshold must apply per indicator over the whole window: %+v", got.Regions)
	}
	byPage := map[string]application.Page{}
	for _, p := range got.Pages {
		byPage[p.Page] = p
	}
	if len(byPage) != 5 || byPage["guide"].Visits != 5 || byPage["guide"].PlayClicks != 5 || byPage["pauta"].PlayClicks != 8 || byPage["prices"].Visits != 0 {
		t.Fatalf("wrong page results: %+v", got.Pages)
	}
	raw, err := json.Marshal(got)
	if err != nil || strings.Contains(string(raw), "synthetic-") || strings.Contains(string(raw), `"PR"`) {
		t.Fatalf("sensitive value escaped overview: %s, %v", raw, err)
	}
}

func TestOverviewPautaUsesTheLiveBoundContractAndLatestStartedTerm(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	e.exec(t, `
 INSERT INTO accounts(id,alias,status) VALUES ('00000000-0000-4000-8000-000000000091','synthetic-owner','active');
 INSERT INTO pauta_checkouts(id,account_id,live,price,payment_link,session_digest,customer_digest,subscription_digest,initial_invoice_digest)
 VALUES ('00000000-0000-4000-8000-000000000092','00000000-0000-4000-8000-000000000091',true,'synthetic-price','synthetic-link','session','customer','sub','invoice');
 INSERT INTO pauta_invoices(invoice_digest,invoice,subscription_digest,customer_digest,price,initial,starts_at,ends_at,paid_at)
 VALUES ('invoice','synthetic-first','sub','customer','synthetic-price',true,now()-interval '5 days',now()+interval '1 day',now()),
        ('future','synthetic-next','sub','customer','synthetic-price',false,now()+interval '1 day',now()+interval '10 days',now());
 INSERT INTO pauta_intents(intent_digest,invoice_digest) VALUES ('first','invoice'),('next','future');
 INSERT INTO pauta_paid_terms(invoice_digest,checkout_id,intent_digest,amount,refunded)
 VALUES ('invoice','00000000-0000-4000-8000-000000000092','first',4990,0),
        ('future','00000000-0000-4000-8000-000000000092','next',4990,4990);`)
	check := func(label string, want int64) {
		t.Helper()
		got, _, err := e.store.Summary(ctx, "2026-12-17", "2026-12-19")
		if err != nil || got.Pauta != want {
			t.Fatalf("%s: active=%d, want %d (%v)", label, got.Pauta, want, err)
		}
	}
	check("no contract", 0)
	e.exec(t, `INSERT INTO pauta_contracts(subscription_digest,customer_digest,price,state,cancelling,observed,precedence)
 VALUES ('sub','customer','synthetic-price','processing',false,1,1)`)
	check("processing contract", 0)
	for _, state := range []string{"active", "past_due", "cancelled"} {
		e.exec(t, "UPDATE pauta_contracts SET state=$1", state)
		check(state+" with paid coverage and a future reversed renewal", 1)
	}
	e.exec(t, "UPDATE pauta_contracts SET price='other'")
	check("different product", 0)
	e.exec(t, "UPDATE pauta_contracts SET price='synthetic-price', customer_digest='other'")
	check("different customer", 0)
	e.exec(t, "UPDATE pauta_contracts SET customer_digest='customer'; UPDATE pauta_checkouts SET live=false")
	check("test payment", 0)
	e.exec(t, "UPDATE pauta_checkouts SET live=true,archived=true")
	check("archived", 0)
	e.exec(t, "UPDATE pauta_checkouts SET archived=false; UPDATE accounts SET status='suspended' WHERE alias='synthetic-owner'")
	check("suspended account", 0)
	e.exec(t, `UPDATE accounts SET status='active' WHERE alias='synthetic-owner';
 UPDATE pauta_invoices SET starts_at=now()-interval '1 day' WHERE invoice_digest='future'`)
	check("latest started term reversed; do not fall back to an older paid term", 0)
	e.exec(t, "UPDATE pauta_paid_terms SET refunded=1 WHERE invoice_digest='future'")
	check("partial reversal", 1)
	e.exec(t, "UPDATE pauta_invoices SET ends_at=now()-interval '1 minute' WHERE invoice_digest='future'")
	check("latest started term expired", 0)
}

// The panel, the alert and the metric agree on what a dead job is, and an
// account that left is not an account.
func TestOverviewLeavesOutReviewedDeathsAndDeletedAccounts(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	check := func(label string, failed, accounts int64) {
		t.Helper()
		got, _, err := e.store.Summary(ctx, "2026-12-17", "2026-12-19")
		if err != nil || got.Health.Failed != failed || got.Accounts != accounts {
			t.Fatalf("%s: failed=%d accounts=%d, want %d and %d (%v)", label, got.Health.Failed, got.Accounts, failed, accounts, err)
		}
	}
	check("nothing", 0, 0)
	const reviewed, open = "00000000-0000-4000-8000-0000000000a1", "00000000-0000-4000-8000-0000000000a2"
	e.exec(t, `INSERT INTO job_queue(id,kind,status,lease_token) VALUES ($1,'synthetic-job','dead',1),($2,'synthetic-job','dead',1)`, reviewed, open)
	e.exec(t, `INSERT INTO accounts(id,alias,status) SELECT gen_random_uuid(),'synthetic-'||state,state FROM unnest(ARRAY['active','suspended','deleted']) state`)
	check("before the review", 2, 2)
	e.exec(t, `INSERT INTO job_dead_acknowledgements(job_id,lease_token,kind,reason,operator_id) VALUES ($1,1,'synthetic-job','cannot succeed','synthetic-operator')`, reviewed)
	check("one death reviewed", 1, 2)
	e.exec(t, `UPDATE job_queue SET lease_token=2 WHERE id=$1`, reviewed)
	check("the reviewed job died again", 2, 2)
	e.exec(t, `INSERT INTO job_queue(id,kind,status) VALUES (gen_random_uuid(),'synthetic-job','failed')`)
	check("a failed job counts beside the dead ones", 3, 2)
}
