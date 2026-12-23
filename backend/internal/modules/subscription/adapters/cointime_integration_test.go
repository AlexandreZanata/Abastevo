//go:build integration

package adapters

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	payadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/jackc/pgx/v5"
)

const (
	coinWeek = 7 * 24 * time.Hour
	coinBank = 31 * 24 * time.Hour
)

func extendCoins(store *Store, account string, now time.Time) (end time.Time, err error) {
	err = pgx.BeginFunc(context.Background(), store.Pool, func(tx pgx.Tx) (err error) {
		end, err = store.ExtendCoinTime(context.Background(), tx, account, coinWeek, coinBank, now)
		return err
	})
	return end, err
}

func otherPremium(t *testing.T, store *Store, account string, now time.Time) bool {
	t.Helper()
	var active bool
	if err := pgx.BeginFunc(context.Background(), store.Pool, func(tx pgx.Tx) (err error) {
		active, err = store.OtherPremiumActive(context.Background(), tx, account, now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return active
}

// B-BR-COIN-16: coin time unlocks the same bundle as another source, while no
// store is configured too, and leaves with the account.
func TestCoinTimeUnlocksPremiumUntilItsEnd(t *testing.T) {
	pool := freshDB(t)
	store, p, other := NewStore(pool), seedOwner(t, pool), seedOwner(t, pool)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	require := func(account string) error {
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return store.RequireCapability(ctx, tx, account, "cloud.sync") })
	}
	if err := require(p.AccountID); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("before the exchange: %v", err)
	}
	end, err := extendCoins(store, p.AccountID, now)
	if err != nil || !end.Equal(now.Add(coinWeek)) {
		t.Fatalf("first week: %v %v", end, err)
	}
	if end, err = extendCoins(store, p.AccountID, now); err != nil || !end.Equal(now.Add(2*coinWeek)) {
		t.Fatalf("second week: %v %v", end, err)
	}
	if err := require(p.AccountID); err != nil {
		t.Fatalf("capability: %v", err)
	}
	if err := require(other.AccountID); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("another account: %v", err)
	}
	service := &app.Service{Store: store, Clock: func() time.Time { return now }}
	status, err := service.Status(ctx, app.Principal{AccountID: p.AccountID, FamilyID: p.FamilyID})
	if err != nil || status.PaymentsConfigured || status.Reason != "verified-coins" || len(status.Tiers) != 1 ||
		status.Tiers[0].Source != domain.SourceCoins || !status.ValidUntil.Equal(end) {
		t.Fatalf("status: %+v %v", status, err)
	}
	if otherPremium(t, store, p.AccountID, now) {
		t.Fatal("coin time counted as another Premium")
	}
	if _, err := pool.Exec(ctx, `UPDATE premium_coin_balances SET valid_until=clock_timestamp()`); err != nil {
		t.Fatal(err)
	}
	if err := require(p.AccountID); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("after the end: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE accounts SET status='deleted' WHERE id=$1`, p.AccountID); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM premium_coin_balances`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d rows outlived the account: %v", left, err)
	}
	for _, refuse := range []func(tx pgx.Tx) error{
		func(tx pgx.Tx) error {
			_, err := store.ExtendCoinTime(ctx, tx, p.AccountID, coinWeek, coinBank, now)
			return err
		},
		func(tx pgx.Tx) error { _, err := store.OtherPremiumActive(ctx, tx, p.AccountID, now); return err },
	} {
		if err := pgx.BeginFunc(ctx, pool, refuse); !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("deleted account: %v", err)
		}
	}
}

// B-BR-COIN-16: every other source refuses an exchange, ad time too, up to its own end.
func TestOtherPremiumActive(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	purchases := 0
	purchase := func(state string, until time.Time, retired bool) string {
		p := seedOwner(t, pool)
		purchases++
		if _, err := pool.Exec(ctx, `INSERT INTO subscription_purchases(token_digest,account_id,environment,package_name,product_id,base_plan_id,state,valid_until,verified_at,retired)
			VALUES(lpad($1::int::text,64,'0'),$2,'test','com.anpfuel','synthetic.premium','monthly',$3,$4,$5,$6)`, purchases, p.AccountID, state, until, now.Add(-20*24*time.Hour), retired); err != nil {
			t.Fatal(err)
		}
		return p.AccountID
	}
	admin := func(until any) string {
		p := seedOwner(t, pool)
		if _, err := pool.Exec(ctx, `INSERT INTO entitlement_grants(id,account_id,tier,policy_version,state,start_at,end_at,reason) VALUES($1,$2,'PRO',1,'ACTIVE',$3,$4,'synthetic grant')`,
			newid(t), p.AccountID, now.Add(-time.Hour), until); err != nil {
			t.Fatal(err)
		}
		return p.AccountID
	}
	web := seedOwner(t, pool)
	createWebGrant(t, payadapters.NewStore(pool), web.AccountID, "coin-web-grant")
	ads := func(until time.Time) string {
		p := seedOwner(t, pool)
		if _, err := pool.Exec(ctx, `INSERT INTO premium_ad_balances(account_id,valid_until,updated_at) VALUES($1,$2,$2)`, p.AccountID, until); err != nil {
			t.Fatal(err)
		}
		return p.AccountID
	}
	for _, c := range []struct {
		name, account string
		want          bool
	}{
		{"nothing", seedOwner(t, pool).AccountID, false},
		{"active with a stale proof", purchase("ACTIVE", now.Add(time.Hour), false), true},
		{"canceled and still paid", purchase("CANCELED", now.Add(time.Hour), false), true},
		{"grace", purchase("GRACE", now.Add(time.Hour), false), true},
		{"on hold", purchase("HOLD", now.Add(time.Hour), false), false},
		{"ended now", purchase("ACTIVE", now, false), false},
		{"replaced purchase", purchase("ACTIVE", now.Add(time.Hour), true), false},
		{"web", web.AccountID, true},
		{"team without an end", admin(nil), true},
		{"team until now", admin(now), false},
		{"ads", ads(now.Add(time.Hour)), true},
		{"ads until now", ads(now), false},
	} {
		// The web grant starts after now, at its own settlement.
		at := now
		if c.name == "web" {
			at = time.Now().UTC().Add(time.Second)
		}
		if got := otherPremium(t, store, c.account, at); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestConcurrentCoinTimeNeverPassesTheBank(t *testing.T) {
	pool := freshDB(t)
	store, p := NewStore(pool), seedOwner(t, pool)
	now := time.Now().UTC().Truncate(time.Microsecond)
	var group sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		group.Go(func() { _, err := extendCoins(store, p.AccountID, now); results <- err })
	}
	group.Wait()
	close(results)
	added := 0
	for err := range results {
		if err == nil {
			added++
		} else if !errors.Is(err, domain.ErrCoinBank) {
			t.Fatal(err)
		}
	}
	var end time.Time
	if err := pool.QueryRow(context.Background(), `SELECT valid_until FROM premium_coin_balances WHERE account_id=$1`, p.AccountID).Scan(&end); err != nil {
		t.Fatal(err)
	}
	if added != 4 || !end.Equal(now.Add(4*coinWeek)) {
		t.Fatalf("%d weeks added, end %v", added, end.Sub(now))
	}
}
