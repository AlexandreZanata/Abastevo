//go:build integration

package adapters_test

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestFiscalMachineVolume(t *testing.T) { runFiscalBilling(t, "activity_volume") }

type fiscalWAL struct {
	bytes, images, evictions, calls int64
}

// The fixture is disposable. Only opt into statement statistics on a
// dedicated test server. Do not read query text or reset shared statistics.
func (x splitFixture) statementStats(t *testing.T) func() fiscalWAL {
	t.Helper()
	if os.Getenv("ANPFUEL_TEST_FISCAL_WAL") != "1" {
		return nil
	}
	ctx := t.Context()
	if _, err := x.f.Admin.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS pg_stat_statements"); err != nil {
		t.Fatal("test database needs the PostgreSQL statistics extension")
	}
	runtimeRole := x.f.Runtime.Config().ConnConfig.User
	return func() fiscalWAL {
		t.Helper()
		var m fiscalWAL
		err := x.f.Admin.QueryRow(ctx, `SELECT coalesce(sum(wal_bytes),0)::bigint,
   coalesce(sum(wal_fpi),0)::bigint,coalesce(sum(calls),0)::bigint,
   (SELECT dealloc FROM pg_stat_statements_info)
   FROM pg_stat_statements WHERE toplevel
   AND dbid=(SELECT oid FROM pg_database WHERE datname=current_database())
   AND userid=(SELECT oid FROM pg_roles WHERE rolname=$1::name)`, runtimeRole).Scan(&m.bytes, &m.images, &m.calls, &m.evictions)
		if err != nil {
			t.Fatal("preload pg_stat_statements on the disposable server")
		}
		return m
	}
}

func (x splitFixture) testFiscalVolume(t *testing.T) {
	t.Helper()
	type body = map[string]any
	const blockSize = 30
	const post = "entries/post"
	var count fiscalCallCounter
	c := x.measuredClient(t, &count)
	ctx := t.Context()
	sample := x.statementStats(t)
	type call struct {
		request *http.Request
		status  int
		code    string
		used    int
		replay  bool
	}
	measure := func(name string, prepare func(int) call) {
		t.Helper()
		var batch [blockSize]call
		for i := range batch {
			batch[i] = prepare(i)
		}
		var before fiscalWAL
		if sample != nil {
			before = sample()
		}
		var start string
		if err := x.f.Admin.QueryRow(ctx, "SELECT pg_current_wal_insert_lsn()::text").Scan(&start); err != nil {
			t.Fatal("read initial WAL position")
		}
		count.queries.Store(0)
		began := time.Now()
		for _, v := range batch {
			resp := c.check(t, v.request, v.status, v.code, v.used)
			if (resp["replayed"] == true) != v.replay {
				t.Fatal("unexpected recovery", name)
			}
		}
		elapsed := time.Since(began)
		var wal int64
		err := x.f.Admin.QueryRow(ctx, "SELECT pg_wal_lsn_diff(pg_current_wal_insert_lsn(),$1::pg_lsn)::bigint", start).Scan(&wal)
		if err != nil || wal < 0 {
			t.Fatal("read final WAL position")
		}
		t.Logf("volume group=%s calls=%d queries=%d us=%d cluster_wal=%d", name, len(batch), count.queries.Load(), elapsed.Microseconds(), wal)
		if sample != nil {
			after := sample()
			if after.evictions != before.evictions || after.calls <= before.calls || after.bytes < before.bytes || after.images < before.images {
				t.Fatal("statement counters incomplete or evicted")
			}
			t.Logf("statements group=%s wal=%d images=%d", name, after.bytes-before.bytes, after.images-before.images)
		}
	}
	var purchases [blockSize]body
	for i := range purchases {
		purchases[i] = costPurchase(t)
	}
	const charged = 2 * blockSize
	measure("purchase", func(i int) call { return call{c.sign(t, post, purchases[i], 0), 200, "", i + 1, false} })
	measure("read", func(i int) call {
		return call{c.sign(t, "overview/read", body{}, 0), 200, "", i + blockSize + 1, false}
	})
	for _, key := range []string{"recovery1", "recovery2"} {
		measure(key, func(i int) call { return call{c.sign(t, post, purchases[i], 0), 200, "", charged, true} })
	}
	measure("replay_limit", func(i int) call { return call{c.sign(t, post, purchases[i], 0), 429, "RATE_LIMITED", 0, false} })
	measure("invalid_month", func(int) call {
		return call{c.sign(t, "report/read", body{"month": "2031-13"}, 0), 422, "VALIDATION_FAILED", 0, false}
	})
	if tag, err := x.f.Admin.Exec(ctx, "UPDATE org_fiscal_usage SET used=25000 WHERE org_id=$1 AND used=60", c.org); err != nil || tag.RowsAffected() != 1 {
		t.Fatal("meter fixture")
	}
	measure("quota_8192", func(int) call {
		return call{c.sign(t, "overview/read", body{"cursor": strings.Repeat("x", 8192-len(`{"cursor":""}`))}, 0), 429, "QUOTA_EXCEEDED", 0, false}
	})
	measure("quota_purchase", func(int) call { return call{c.sign(t, post, costPurchase(t), 0), 429, "QUOTA_EXCEEDED", 0, false} })
	var valid bool
	err := x.f.Admin.QueryRow(ctx, `SELECT (SELECT count(*) FROM org_fiscal_requests WHERE charged)=60 AND
  (SELECT count(*) FROM org_fiscal_requests WHERE NOT charged)=60 AND
  (SELECT count(*) FROM org_fiscal_attempts)=240 AND
  (SELECT count(*) FROM org_fiscal_entries)=30`).Scan(&valid)
	if err != nil || !valid {
		t.Fatal("meter workload totals")
	}
	x.checkFiscalActivity(t, fiscalActivityCounts{used: 25000, replays: 60, other: 30, quota: 60, limited: 30})
}
