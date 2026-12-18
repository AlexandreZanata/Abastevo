//go:build integration

package adapters

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5/pgxpool"
)

type env struct {
	admin, pool *pgxpool.Pool
	store       Store
}

// newEnv runs the store as the provisioned runtime role, so the grants in
// infra/db/runtime-role.sql are what the test exercises.
func newEnv(t *testing.T) env {
	t.Helper()
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, secret, 8)
	return env{admin: f.Admin, pool: pool, store: Store{Pool: pool}}
}

func (e env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.admin.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func TestAddIsAdditiveAndPurgesOldDays(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	first := map[application.Key]int64{
		{Day: "2026-12-18", Step: domain.PriceReads}:          3,
		{Day: "2026-12-18", Step: domain.PremiumStatusChecks}: 1,
		{Day: "2025-11-12", Step: domain.PriceReads}:          9,
	}
	if err := e.store.Add(ctx, first, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.store.Add(ctx, map[application.Key]int64{{Day: "2026-12-18", Step: domain.PriceReads}: 2}, "2025-11-13"); err != nil {
		t.Fatal(err)
	}
	got, err := e.store.StepCounts(ctx, "2025-01-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	want := map[application.Key]int64{
		{Day: "2026-12-18", Step: domain.PriceReads}:          5,
		{Day: "2026-12-18", Step: domain.PremiumStatusChecks}: 1,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("counts = %v, want %v (the 2025-11-12 row is past retention)", got, want)
	}
	if only, err := e.store.StepCounts(ctx, "2026-12-19", "2026-12-31"); err != nil || len(only) != 0 {
		t.Errorf("window outside the rows = %v, %v", only, err)
	}
}

func TestAddRejectsInvalidCountsWithoutWriting(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, bad := range []map[application.Key]int64{
		{{Day: "2026-12-18", Step: domain.PriceReads}: 1, {Day: "2026-12-18", Step: "app_opens"}: 1},
		{{Day: "2026-12-18", Step: domain.PriceReads}: 0},
		{{Day: "18/12/2026", Step: domain.PriceReads}: 1},
	} {
		if err := e.store.Add(ctx, bad, ""); err == nil {
			t.Errorf("Add(%v) succeeded", bad)
		}
	}
	if got, err := e.store.StepCounts(ctx, "2026-01-01", "2026-12-31"); err != nil || len(got) != 0 {
		t.Errorf("a rejected batch left rows: %v, %v", got, err)
	}
	// The table itself refuses a step outside the list and a negative count.
	for _, sql := range []string{
		"INSERT INTO usage_daily_counts(day,step,count) VALUES ('2026-12-18','app_opens',1)",
		"INSERT INTO usage_daily_counts(day,step,count) VALUES ('2026-12-18','price_reads',-1)",
	} {
		if _, err := e.admin.Exec(ctx, sql); err == nil {
			t.Errorf("%s was accepted", sql)
		}
	}
}

func TestConcurrentWritersAddEveryCount(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			counts := map[application.Key]int64{
				{Day: "2026-12-18", Step: domain.PriceReads}:            1,
				{Day: "2026-12-18", Step: domain.PurchaseVerifications}: 2,
			}
			if i%2 == 0 {
				counts[application.Key{Day: "2026-12-17", Step: domain.PriceReads}] = 1
			}
			errs <- e.store.Add(ctx, counts, "2025-11-13")
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := e.store.StepCounts(ctx, "2026-12-17", "2026-12-18")
	if err != nil {
		t.Fatal(err)
	}
	if got[application.Key{Day: "2026-12-18", Step: domain.PriceReads}] != 16 ||
		got[application.Key{Day: "2026-12-18", Step: domain.PurchaseVerifications}] != 32 ||
		got[application.Key{Day: "2026-12-17", Step: domain.PriceReads}] != 8 {
		t.Errorf("counts = %v", got)
	}
}

func TestAccountsCreatedUseTheBrasiliaDay(t *testing.T) {
	e := newEnv(t)
	for i, created := range []string{
		"2026-12-18T02:59:00Z", // 23:59 on the 17th in Brasília
		"2026-12-18T03:00:00Z",
		"2026-12-18T20:00:00Z",
		"2026-12-16T02:00:00Z", // the 15th: outside the window
	} {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1)
		e.exec(t, "INSERT INTO accounts(id,alias,status,created_at) VALUES($1,$2,'active',$3)", id, "synthetic-"+id, created)
	}
	got, err := e.store.AccountsCreated(context.Background(), "2026-12-16", "2026-12-18")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int64{"2026-12-17": 1, "2026-12-18": 2}; !reflect.DeepEqual(got, want) {
		t.Errorf("accounts = %v, want %v", got, want)
	}
}

func TestActivePaidAccountsCountOnlyValidProductionPurchases(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC)
	purchase := func(n int, account, environment, state string, retired bool, validUntil time.Time) {
		e.exec(t, `INSERT INTO subscription_purchases(token_digest,account_id,environment,package_name,product_id,base_plan_id,state,valid_until,verified_at,retired)
			VALUES(md5($1::text)||md5($1::text||'synthetic'),$2,$3,'com.abastevo','abastevo_premium','monthly',$4,$5,$6,$7)`,
			fmt.Sprint(n), account, environment, state, validUntil, now.Add(-time.Hour), retired)
	}
	accounts := []string{}
	for i := 0; i < 7; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", 100+i)
		e.exec(t, "INSERT INTO accounts(id,alias,status) VALUES($1,$2,'active')", id, "synthetic-"+id)
		accounts = append(accounts, id)
	}
	later, earlier := now.Add(24*time.Hour), now.Add(-time.Minute)
	purchase(1, accounts[0], "production", "ACTIVE", false, later)
	purchase(2, accounts[0], "production", "ACTIVE", false, later) // same account twice
	purchase(3, accounts[1], "production", "CANCELED", false, later)
	purchase(4, accounts[2], "production", "GRACE", false, later)
	purchase(5, accounts[3], "test", "ACTIVE", false, later)
	purchase(6, accounts[4], "production", "ACTIVE", false, earlier)
	purchase(7, accounts[5], "production", "ACTIVE", true, later)
	purchase(8, accounts[6], "production", "PAUSED", false, later)
	got, err := e.store.ActivePaidAccounts(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	if got != 3 {
		t.Errorf("active paid accounts = %d, want 3", got)
	}
}
