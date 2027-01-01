//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	directoryhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/http"
	directoryread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/read"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// B-BR-FIS-285. Refused journal reads release their proofs and consume no
// quota. Check the signed operation receipts and the owner's view separately.
func (x splitFixture) checkSustained(t *testing.T, successful int) {
	t.Helper()
	var accounts, payments, receipts, charged, orphaned int
	err := x.f.Admin.QueryRow(t.Context(), `SELECT
  (SELECT count(*) FROM org_fiscal_entries WHERE org_id=$1),
  (SELECT count(*) FROM org_fiscal_cash WHERE org_id=$1),
  (SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1),
  (SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1 AND charged AND action='cash/read'),
  (SELECT count(*) FROM org_fiscal_attempts a WHERE org_id=$1 AND NOT EXISTS(
    SELECT 1 FROM org_fiscal_requests r WHERE (r.org_id,r.client_id,r.request_id)=(a.org_id,a.client_id,a.request_id)))`,
		x.scope.OrgID().String()).Scan(&accounts, &payments, &receipts, &charged, &orphaned)
	if err != nil || accounts != 20000 || payments != 20000 || successful <= 0 || receipts != successful || charged != successful || orphaned != 0 {
		t.Fatal("sustained journal, payments, successes, receipts, charges and orphaned proofs", accounts, payments, successful, receipts, charged, orphaned)
	}
	x.checkFiscalActivity(t, fiscalActivityCounts{used: successful})
}

func (x splitFixture) testSustained(t *testing.T) {
	t.Helper()
	x.seedSustained(t)
	// The same ordinary serving login and pool handle public and private
	// queries. Use the API sizes, statement limits and SSD planner settings.
	cfg := x.f.Runtime.Config()
	cfg.ConnConfig.User, cfg.ConnConfig.Password = x.f.ProvisionScriptRole(t)
	opts := database.RequestOptions()
	cfg.MaxConns, cfg.MinConns = opts.MaxConns, opts.MinConns
	cfg.ConnConfig.ConnectTimeout = opts.ConnectTimeout
	params := cfg.ConnConfig.RuntimeParams
	params["statement_timeout"] = strconv.FormatInt(opts.StatementTimeout.Milliseconds(), 10)
	params["idle_in_transaction_session_timeout"] = strconv.FormatInt(opts.IdleInTransactionTimeout.Milliseconds(), 10)
	params["random_page_cost"], params["jit"] = "1.1", "off"
	cfg.ConnConfig.Tracer = sustainedTracer{}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal("sustained runtime pool")
	}
	t.Cleanup(pool.Close)
	router, _ := checkoutRouter(t, x, pool, fiscalCheckoutConfig(false))
	// No shared cache or in-memory nearby index. Every public request
	// exercises its database path even if the same URL was just read.
	directoryhttp.Handler{Stations: directoryread.NewReader(pool), Secrets: bytes.Repeat([]byte{49}, 32)}.RegisterRoutes(router)
	x.router = router
	reader := x.integration(t, "cash.read")
	x.checkFiscalActivity(t, fiscalActivityCounts{})
	start := time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC)
	x.explainSustained(t, pool, start)
	queries := [3]string{
		"/v1/stations?q=load&limit=20",
		"/v1/stations/b0000000-0000-4000-8000-000000000001",
		"/v1/stations/nearby?lat=-15.8&lon=-47.9&radius_m=3000&limit=10",
	}
	successful := runSustained(t, router, reader, start.Format("2006-01"), queries, pool)
	x.checkSustained(t, successful)
}

// Match BenchmarkFiscalReads. Only the disposable fixture owner inserts
// the synthetic journal and the stations. Keep the stock continuity checks
// and every audit and payment link in place.
func (x splitFixture) seedSustained(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	org := x.scope.OrgID().String()
	run := func(want int64, sql string, args ...any) {
		t.Helper()
		tag, err := x.f.Admin.Exec(ctx, sql, args...)
		if err != nil || tag.RowsAffected() != want {
			t.Fatal("sustained seed row count", tag.RowsAffected(), "expected", want)
		}
	}
	run(40000, `INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
  SELECT $1,op,$2,action,target,op,repeat('a',64)
  FROM (SELECT ('00000000-0000-4000-'||stamp||'-'||lpad(i::text,12,'0'))::uuid AS op, action,target
    FROM generate_series(1,20000) i CROSS JOIN (VALUES
      ('8000','fiscal.entry.posted','fiscal.entry'),
      ('8001','fiscal.cash.recorded','fiscal.cash')
    ) kinds(stamp,action,target)) a`, org, x.owner.account)
	run(20000, `INSERT INTO org_fiscal_entries(org_id,operation_id,actor_membership_id,sku,unit,sequence_no,kind,
  quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment,recorded_at,reporting_day,reporting_zone)
  SELECT $1,('00000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid,$2,
   'PART-'||lpad((i%1000)::text,4,'0'),'UN',rev+1,'PURCHASE',1000*rev,500*rev,1000*(rev+1),500*(rev+1),0,0,0,0,
   '2026-02-01T00:00:00Z'::timestamptz+i*interval '1 second','2026-02-01','UTC'
  FROM (SELECT i,(i-1)/1000 rev FROM generate_series(1,20000) i) stock`, org, x.owner.member)
	run(20000, `INSERT INTO org_fiscal_cash(org_id,operation_id,entry_id,actor_membership_id,source_revision,kind,method,direction,
  amount_centavos,reference_digest,recorded_at,reporting_day,reporting_zone)
  SELECT org_id,replace(operation_id::text,'-8000-','-8001-')::uuid,operation_id,$2,1,'SETTLE','PIX','OUT',250,
   lpad(right(operation_id::text,12),64,'0'),recorded_at+interval '500 milliseconds',reporting_day,reporting_zone
  FROM org_fiscal_entries WHERE org_id=$1`, org, x.owner.member)
	run(2000, `INSERT INTO directory_stations (id,display_name,municipality_code,state,status,current_quality,current_point)
  SELECT ('b0000000-0000-4000-8000-'||lpad(to_hex(i),12,'0'))::uuid,'Load Station '||i,'5300108','DF','active','reviewed',
   ST_SetSRID(ST_MakePoint(-47.9+(i%50-25)/1000.0,-15.8+((i-1)/50-20)/1000.0),4326)::geography
  FROM generate_series(1,2000) i`)
	run(0, "ANALYZE org_fiscal_entries, org_fiscal_cash, org_audit_events, directory_stations")
}

// Ask the generated query itself for the statement and arguments. Keep
// the plan in memory, and never print SQL, conditions or parameter values.
type sustainedPlan struct {
	pgx.Tx
	raw []byte
}

func (p *sustainedPlan) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	if err := p.Tx.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, FORMAT JSON) "+query, args...).Scan(&p.raw); err != nil {
		return nil, err
	}
	return p.Tx.Query(ctx, query, args...)
}

type sustainedNode struct {
	Type  string  `json:"Node Type"`
	Rows  float64 `json:"Actual Rows"`
	Loops float64 `json:"Actual Loops"`
	Hits  int64   `json:"Shared Hit Blocks"`
	Reads int64   `json:"Shared Read Blocks"`
	Temp  int64   `json:"Temp Written Blocks"`
	Plans []sustainedNode
}

func (p sustainedNode) shape() string {
	s := fmt.Sprintf("%s[%gx%g]", p.Type, p.Rows, p.Loops)
	if len(p.Plans) == 0 {
		return s
	}
	children := make([]string, len(p.Plans))
	for i, child := range p.Plans {
		children[i] = child.shape()
	}
	return s + "(" + strings.Join(children, ",") + ")"
}

func (x splitFixture) explainSustained(t *testing.T, pool *pgxpool.Pool, start time.Time) {
	t.Helper()
	ctx := t.Context()
	org := x.scope.OrgID().String()
	err := database.WithOrgTx(ctx, pool, x.scope, func(tx pgx.Tx) error {
		mark, err := fiscal.New(tx).FiscalWatermark(ctx, org)
		if err != nil {
			return err
		}
		statement := &sustainedPlan{Tx: tx}
		rows, err := fiscal.New(statement).FiscalCashAccounts(ctx, fiscal.FiscalCashAccountsParams{
			OrgID: org, AsOf: mark.LastPost, MonthStart: pgtype.Date{Time: start, Valid: true}, EstablishmentID: site.Default,
			BeforeAt: pgtype.Timestamptz{Time: mark.LastPost.Time.Add(time.Microsecond), Valid: true}, BeforeID: site.Default,
		})
		if err != nil {
			return err
		}
		var report []struct {
			Plan         sustainedNode
			Milliseconds float64 `json:"Execution Time"`
		}
		if len(rows) != 51 || rows[0].Payable != "5000000" || rows[0].AllUnmatched != 20000 {
			return errors.New("sustained account totals")
		}
		if json.Unmarshal(statement.raw, &report) != nil || len(report) != 1 || report[0].Plan.Rows != 51 {
			return errors.New("sustained account plan")
		}
		p := report[0].Plan
		t.Logf("sustained plan=FiscalCashAccounts accounts=20000 payments=20000 stations=2000 execution_ms=%.3f hits=%d reads=%d temp_written=%d nodes[rows x loops]=%s", report[0].Milliseconds, p.Hits, p.Reads, p.Temp, p.shape())
		return nil
	})
	if err != nil {
		t.Fatal("sustained account projection failed before measurement")
	}
}
