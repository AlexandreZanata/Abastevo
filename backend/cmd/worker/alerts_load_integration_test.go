//go:build integration

package main

import (
	"context"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	alertsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters"
	alertsjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters/jobs"
	alertsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
	subscriptionadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Seeded load of the alert fan-out and dispatch (B-BR-PR37). The default scale
// keeps the plan checks cheap; ANPFUEL_ALERT_LOAD_RULES=50000 gives the
// measurement, printed with go test -v.
const defaultLoadRules = 2000

// discardLimit is the most rows a plan node may read and throw away per loop
// before it is a scan that grows with the data.
const discardLimit = 1000

type statementStats struct {
	calls, rows int64
	total, max  time.Duration
	sql         string
	args        []any // of the call that returned the most rows
	argsRows    int64
}

type statementTracer struct {
	mu    sync.Mutex
	stats map[string]*statementStats
}

type tracedKey struct{}

type tracedCall struct {
	sql   string
	args  []any
	began time.Time
}

func (t *statementTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, tracedKey{}, tracedCall{sql: data.SQL, args: data.Args, began: time.Now()})
}

func (t *statementTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	call := ctx.Value(tracedKey{}).(tracedCall)
	spent := time.Since(call.began)
	name := strings.Join(strings.Fields(call.sql), " ")
	if after, found := strings.CutPrefix(name, "-- name: "); found {
		name, _, _ = strings.Cut(after, " ")
	} else if len(name) > 70 {
		name = name[:70]
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.stats[name]
	if s == nil {
		s = &statementStats{sql: call.sql, argsRows: -1}
		t.stats[name] = s
	}
	rows := data.CommandTag.RowsAffected()
	s.calls, s.rows, s.total, s.max = s.calls+1, s.rows+rows, s.total+spent, max(s.max, spent)
	if rows > s.argsRows {
		s.args, s.argsRows = slices.Clone(call.args), rows
	}
}

// report logs what ran since the last report and explains each named statement
// with the arguments of its largest call, inside a transaction rolled back.
func (t *statementTracer) report(tb *testing.T, explain *pgxpool.Pool, phase string) map[string]*statementStats {
	tb.Helper()
	t.mu.Lock()
	stats := t.stats
	t.stats = map[string]*statementStats{}
	t.mu.Unlock()
	names := make([]string, 0, len(stats))
	for name := range stats {
		names = append(names, name)
	}
	slices.Sort(names)
	removed := regexp.MustCompile(`Rows Removed by (?:Filter|Join Filter|Index Recheck): (\d+)`)
	for _, name := range names {
		s := stats[name]
		tb.Logf("%s | %s: calls=%d rows=%d total=%s mean=%s max=%s", phase, name, s.calls, s.rows,
			s.total.Round(time.Millisecond), (s.total / time.Duration(s.calls)).Round(time.Microsecond), s.max.Round(time.Microsecond))
		if !strings.HasPrefix(s.sql, "-- name: ") {
			continue
		}
		tx, err := explain.Begin(tb.Context())
		if err != nil {
			tb.Fatal(err)
		}
		rows, err := tx.Query(tb.Context(), "EXPLAIN (ANALYZE, BUFFERS, SETTINGS) "+s.sql, s.args...)
		if err != nil {
			tb.Fatalf("explain %s: %v", name, err)
		}
		plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
		_ = tx.Rollback(tb.Context())
		if err != nil {
			tb.Fatalf("explain %s: %v", name, err)
		}
		text := strings.Join(plan, "\n")
		tb.Logf("%s | EXPLAIN %s (%d rows)\n%s", phase, name, s.argsRows, text)
		for _, found := range removed.FindAllStringSubmatch(text, -1) {
			if n, _ := strconv.Atoi(found[1]); n > discardLimit {
				tb.Errorf("%s reads and discards %d rows per loop", name, n)
			}
		}
		for _, table := range []string{"community_observations", "official_station_prices"} {
			if strings.Contains(text, "Seq Scan on "+table+" ") {
				tb.Errorf("%s scans %s sequentially", name, table)
			}
		}
	}
	return stats
}

// peakHeap samples the Go heap until the returned function is called.
func peakHeap() func() (peak, allocated uint64) {
	runtime.GC()
	var before, now runtime.MemStats
	runtime.ReadMemStats(&before)
	highest, stop, done := before.HeapAlloc, make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var sample runtime.MemStats
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				runtime.ReadMemStats(&sample)
				highest = max(highest, sample.HeapAlloc)
			}
		}
	}()
	return func() (uint64, uint64) {
		close(stop)
		<-done
		runtime.ReadMemStats(&now)
		return highest, now.TotalAlloc - before.TotalAlloc
	}
}

// seedAlertLoad builds, for the given number of rules: nine stations for ten
// rules; a current community price of two fuels on a fifth of them with twenty
// days of history; 26 weekly ANP surveys of three fuels on 15% of them; ten
// rules per account of one to ten stations; one account in ten lapsed. One
// contributor wrote a tenth of the history, as an import or a heavy user does.
// Prices fell at one priced station in ten.
func seedAlertLoad(t *testing.T, pool *pgxpool.Pool, rules int, now time.Time) (stations int) {
	t.Helper()
	stations = rules * 9 / 10
	accounts := (rules + 9) / 10
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, sql)
		}
	}
	exec(`INSERT INTO directory_stations(id,display_name) SELECT md5('st'||g)::uuid,'Synthetic station' FROM generate_series(1,$1::int) g`, stations)
	exec(`INSERT INTO accounts(id,alias,status) SELECT md5('ac'||g)::uuid,'synthetic-'||g,'active' FROM generate_series(0,$1::int-1) g`, accounts)
	exec(`INSERT INTO entitlement_grants(id,account_id,tier,state,policy_version,start_at,reason)
SELECT gen_random_uuid(),md5('ac'||g)::uuid,'PRO','ACTIVE',1,$2::timestamptz-interval '1 day','synthetic grant' FROM generate_series(0,$1::int-1) g WHERE g%10<>9`, accounts, now)
	exec(`INSERT INTO alert_rules(account_id,rule_id,payload)
SELECT md5('ac'||(g/10))::uuid,md5('ru'||g)::uuid,jsonb_build_object(
 'predicates',jsonb_build_array(
  jsonb_build_object('kind','threshold','fuel','ETHANOL','unit','L','condition','STANDARD','source','community','threshold_milli',5000),
  jsonb_build_object('kind','change','fuel','ETHANOL','unit','L','condition','STANDARD','source','community','drop_milli',100,'baseline_hours',24),
  jsonb_build_object('kind','change','fuel','GASOLINE_REGULAR','unit','L','condition','STANDARD','source','official','drop_percent_bp',100,'baseline_hours',168)),
 'operator','OR',
 'target',jsonb_build_object('station_ids',(SELECT jsonb_agg(md5('st'||(1+(g::bigint*7919+i*104729)%$2::int))::uuid) FROM generate_series(0,g%10) i)),
 'schedule',jsonb_build_object('days',jsonb_build_array(0,1,2,3,4,5,6),'window_start','00:00','window_end','00:00','timezone','America/Sao_Paulo','quiet_start','00:00','quiet_end','00:00','cooldown_hours',1))
FROM generate_series(0,$1::int-1) g`, rules, stations)
	exec(`CREATE TABLE load_history AS
SELECT md5('ob'||s||'-'||f.n||'-'||d)::uuid AS id,md5('st'||s)::uuid AS station_id,f.fuel,d AS days_ago,
 (6000+d*CASE WHEN s%50=0 THEN 200 ELSE 0 END)::bigint AS milli,
 $2::timestamptz-interval '1 hour'-make_interval(days=>d) AS received_at,
 CASE WHEN (s+d)%10=0 THEN 'heavy' ELSE 'c'||((s*31+d)%5000) END AS contributor
FROM generate_series(5,$1::int,5) s,(VALUES(1,'ETHANOL'),(2,'GASOLINE_REGULAR')) f(n,fuel),generate_series(0,19) d`, stations, now)
	exec(`INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,received_at,policy_version)
SELECT id,contributor,id::text,station_id,fuel,'L',milli,'STANDARD','',received_at,'v1' FROM load_history`)
	exec(`INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) SELECT gen_random_uuid(),id,1,'VALIDATED','v1' FROM load_history`)
	exec(`INSERT INTO community_current_prices(station_id,fuel_product,unit,condition_kind,qualifier_key,amount_milli_brl,availability,representative_observation_id,anchor_received_at,expires_at,algorithm_version,policy_config_version)
SELECT station_id,fuel,'L','STANDARD','',milli,'AVAILABLE',id,received_at,received_at+interval '48 hours','a','p' FROM load_history WHERE days_ago=0`)
	exec(`DROP TABLE load_history`)
	exec(`INSERT INTO official_import_runs(id,source_url,source_checksum,parser_version,status)
SELECT md5('run'||w)::uuid,'synthetic://anp',w::text,'v1','completed' FROM generate_series(0,25) w`)
	exec(`INSERT INTO official_revisions(id,import_run_id,survey_start,survey_end,published_at,status)
SELECT md5('rev'||w)::uuid,md5('run'||w)::uuid,$1::date-w*7-6,$1::date-w*7,$1::timestamptz,'published' FROM generate_series(0,25) w`, now)
	exec(`INSERT INTO official_current_revisions(survey_start,survey_end,revision_id) SELECT survey_start,survey_end,id FROM official_revisions`)
	exec(`INSERT INTO official_station_prices(id,revision_id,station_id,fuel_product,unit,amount_milli_brl,raw_price_text,collected_on,source_row)
SELECT md5('op'||w||'-'||s||'-'||f.n)::uuid,md5('rev'||w)::uuid,md5('st'||s)::uuid,f.fuel,'L',5000+w*CASE WHEN s%70=0 THEN 100 ELSE 0 END,'x',$2::date-w*7-1,s*3+f.n
FROM generate_series(0,25) w,generate_series(1,$1::int) s,(VALUES(0,'ETHANOL'),(1,'GASOLINE_REGULAR'),(2,'DIESEL_S10')) f(n,fuel) WHERE s%20 IN (1,5,10)`, stations, now)
	exec(`ANALYZE`)
	return stations
}

// runPass walks every rule with the production run budget and returns the totals
// and how many runs, one a minute in production, the pass took.
func runPass(t *testing.T, store *alertsadapters.Store, now time.Time) (total alertsapp.ScanResult, runs int, spent time.Duration) {
	t.Helper()
	began := time.Now()
	for !total.Done {
		got, err := store.EvaluateDue(t.Context(), total.Next, now, alertsjobs.RunBudget)
		if err != nil {
			t.Fatalf("run %d: %+v %v", runs, got, err)
		}
		runs++
		total.Read += got.Read
		total.Skipped += got.Skipped
		total.Candidates += got.Candidates
		total.Lapsed += got.Lapsed
		total.Failed += got.Failed
		total.Next, total.Done = got.Next, got.Done
	}
	return total, runs, time.Since(began)
}

func TestAlertFanOutUnderSeededLoad(t *testing.T) {
	rules := defaultLoadRules
	if raw := os.Getenv("ANPFUEL_ALERT_LOAD_RULES"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < defaultLoadRules {
			t.Fatalf("ANPFUEL_ALERT_LOAD_RULES must be at least %d", defaultLoadRules)
		}
		rules = n
	}
	plain := freshNativeWorkerDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	began := time.Now()
	stations := seedAlertLoad(t, plain, rules, now)
	var observations, official int
	if err := plain.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM community_observations),(SELECT count(*) FROM official_station_prices)`).Scan(&observations, &official); err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded %d rules, %d stations, %d observations, %d official prices in %s", rules, stations, observations, official, time.Since(began).Round(time.Second))

	tracer := &statementTracer{stats: map[string]*statementStats{}}
	config := plain.Config()
	config.ConnConfig.Tracer = tracer
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := alertsadapters.NewStore(pool)
	premium := subscriptionadapters.NewStore(pool)
	store.Paid, store.Entitled = alertEntitlement(premium.RequireCapability), alertEntitlement(premium.PeekCapability)

	for pass, name := range []string{"first pass", "repeat pass"} {
		before := walPosition(t, plain)
		memory := peakHeap()
		got, runs, spent := runPass(t, store, now.Add(time.Duration(pass)*time.Minute))
		peak, allocated := memory()
		t.Logf("%s: %+v in %d runs, %s (%.0f rules/s); heap peak %d KiB, allocated %d MiB", name, got, runs,
			spent.Round(time.Millisecond), float64(got.Read)/spent.Seconds(), peak>>10, allocated>>20)
		var written int64
		if err := plain.QueryRow(t.Context(), `SELECT pg_wal_lsn_diff(pg_current_wal_lsn(),$1::pg_lsn)::bigint`, before).Scan(&written); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d KiB of WAL", name, written>>10)
		stats := tracer.report(t, plain, name)
		// One community read a rule: its threshold and its change predicate
		// are on the same price. A lapsed account's rules are not read.
		if evaluated, reads := got.Read-got.Skipped-got.Lapsed, stats["CommunityPrices"].calls; reads > int64(evaluated) {
			t.Errorf("%s: %d community reads for %d evaluated rules", name, reads, evaluated)
		}
		if got.Read != rules || got.Failed != 0 || (pass == 0) != (got.Candidates > 0) {
			t.Fatalf("%s: %+v", name, got)
		}
	}

	var waiting int
	if err := plain.QueryRow(t.Context(), `SELECT count(*) FROM alert_inbox WHERE status='evaluated'`).Scan(&waiting); err != nil {
		t.Fatal(err)
	}
	memory := peakHeap()
	settled, batches, dispatchStarted := 0, 0, time.Now()
	for {
		got, err := store.Dispatch(t.Context(), now.Add(2*time.Minute), 25)
		if err != nil {
			t.Fatal(err)
		}
		n := got.Dispatched + got.Dropped + got.Skipped
		if n == 0 {
			break
		}
		settled, batches = settled+n, batches+1
	}
	spent := time.Since(dispatchStarted)
	peak, _ := memory()
	t.Logf("dispatch: %d candidates in %d batches, %s (%.0f/s); heap peak %d KiB", settled, batches, spent.Round(time.Millisecond), float64(settled)/spent.Seconds(), peak>>10)
	tracer.report(t, plain, "dispatch")
	if settled != waiting {
		t.Fatalf("settled %d of %d", settled, waiting)
	}

	var owner string
	if err := plain.QueryRow(t.Context(), `SELECT account_id::text FROM alert_inbox GROUP BY account_id ORDER BY count(*) DESC LIMIT 1`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ListInbox(t.Context(), owner, 100); err != nil {
		t.Fatal(err)
	}
	purged, _, err := store.PurgeInbox(t.Context(), now.Add(31*24*time.Hour), 500)
	if err != nil || purged != int64(min(500, waiting)) {
		t.Fatalf("purged %d of %d: %v", purged, waiting, err)
	}
	tracer.report(t, plain, "inbox")
	var size string
	if err := plain.QueryRow(t.Context(), `SELECT pg_size_pretty(pg_total_relation_size('alert_inbox'))`).Scan(&size); err != nil {
		t.Fatal(err)
	}
	t.Logf("alert_inbox: %d rows, %s", waiting, size)
}

func walPosition(t *testing.T, pool *pgxpool.Pool) (position string) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `SELECT pg_current_wal_lsn()::text`).Scan(&position); err != nil {
		t.Fatal(err)
	}
	return position
}
