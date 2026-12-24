//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	subdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/jackc/pgx/v5"
)

// B-BR-PR37, B-BR-COIN-16: the alert job asks with the lock-free checks, so
// each must give exactly the answer of the check that guards the API, for
// every combination of the sources of Premium, live or ended.
func TestPeekAnswersLikeRequire(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	ctx := context.Background()
	type check func(context.Context, pgx.Tx, string, string) error
	answer := func(run check, owner, capability string) error {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		return run(ctx, tx, owner, capability)
	}
	exec := func(sql string, args ...any) {
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Two bits a source: admin, ad, coin, play; end is +1h (live) or -1h.
	capabilities := append(subdomain.PremiumCapabilities(), "not.a.capability")
	for mask := range 16 {
		for _, live := range []bool{true, false} {
			owner := seedOwner(t, pool).AccountID
			end := time.Now().Add(time.Hour)
			if !live {
				end = time.Now().Add(-time.Hour)
			}
			if mask&1 != 0 {
				exec(`INSERT INTO entitlement_grants(id,account_id,tier,policy_version,state,start_at,end_at,reason)
					VALUES($1,$2,'PRO',1,'ACTIVE',clock_timestamp()-interval '2 hours',$3,'synthetic grant')`, newid(t), owner, end)
			}
			if mask&2 != 0 {
				exec(`INSERT INTO premium_ad_balances(account_id,valid_until,updated_at) VALUES($1,$2,clock_timestamp())`, owner, end)
			}
			if mask&4 != 0 {
				exec(`INSERT INTO premium_coin_balances(account_id,valid_until,updated_at) VALUES($1,$2,clock_timestamp())`, owner, end)
			}
			if mask&8 != 0 {
				exec(`INSERT INTO subscription_purchases(token_digest,account_id,environment,package_name,product_id,base_plan_id,state,valid_until,verified_at)
					VALUES(md5($1::text)||md5($1::text),$1::uuid,'test','com.anpfuel','synthetic.premium','monthly','ACTIVE',$2,clock_timestamp())`, owner, end)
			}
			for _, pair := range []struct {
				name          string
				require, peek check
				sources       int
			}{
				{"own grant", store.RequireOwnGrant, store.PeekOwnGrant, 1 | 2 | 4},
				{"paid", store.RequireCapability, store.PeekCapability, 1 | 2 | 4 | 8},
			} {
				for _, capability := range capabilities {
					label := fmt.Sprintf("%s sources=%04b live=%t %s", pair.name, mask, live, capability)
					var want error = subdomain.ErrDenied
					if live && mask&pair.sources != 0 && capability != "not.a.capability" {
						want = nil
					}
					if got := answer(pair.require, owner, capability); !errors.Is(got, want) {
						t.Errorf("require %s: %v, want %v", label, got, want)
					}
					if got := answer(pair.peek, owner, capability); !errors.Is(got, want) {
						t.Errorf("peek %s: %v, want %v", label, got, want)
					}
				}
			}
		}
	}
	// Both refuse an account that is not active, or not an account.
	gone := seedOwner(t, pool).AccountID
	exec(`UPDATE accounts SET status='suspended' WHERE id=$1`, gone)
	for name, run := range map[string]check{"require": store.RequireOwnGrant, "peek": store.PeekOwnGrant, "paid require": store.RequireCapability, "paid peek": store.PeekCapability} {
		for _, owner := range []string{gone, newid(t), "not-an-id"} {
			if got := answer(run, owner, "alerts.advanced"); !errors.Is(got, subdomain.ErrUnauthorized) {
				t.Errorf("%s for %q: %v", name, owner, got)
			}
		}
	}
}
