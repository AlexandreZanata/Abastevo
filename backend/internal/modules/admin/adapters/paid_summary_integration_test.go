//go:build integration

package adapters

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	subdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
)

func addStorePurchase(t *testing.T, store *Store, owner, digest, environment string, until, verified time.Time) {
	t.Helper()
	_, err := store.Pool.Exec(t.Context(), `INSERT INTO subscription_purchases
		(token_digest, account_id, environment, package_name, product_id, base_plan_id, state, valid_until, verified_at)
		VALUES ($1, $2, $3, 'com.abastevo', 'abastevo_premium', 'monthly', 'ACTIVE', $4, $5)`,
		strings.Repeat(digest, 64), owner, environment, until, verified)
	if err != nil {
		t.Fatal(err)
	}
}

func checkPaidSummary(t *testing.T, service *app.Service, owner string, wantUntil *time.Time) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	detail, err := service.AccountDetail(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	got := detail.Paid
	if wantUntil == nil {
		if got.State != "NONE" || got.ValidUntil != nil {
			t.Fatalf("got %+v, want NONE without expiry", got)
		}
		return
	}
	if got.State != "ACTIVE" || got.ValidUntil == nil || !got.ValidUntil.Equal(*wantUntil) {
		t.Fatalf("got %+v, want ACTIVE until %s", got, *wantUntil)
	}
}

func TestAccountPaidSummaryStoreEligibility(t *testing.T) {
	store, service, _, owner := grantService(t)
	var now time.Time
	if err := store.Pool.QueryRow(t.Context(), "SELECT statement_timestamp()").Scan(&now); err != nil {
		t.Fatal(err)
	}
	later, earlier := now.Add(time.Hour), now.Add(-time.Minute)
	addStorePurchase(t, store, owner, "a", "test", later, now)
	for _, tc := range []struct {
		name     string
		state    subdomain.State
		until    *time.Time
		verified time.Time
		retired  bool
		refresh  bool
	}{
		{"active", subdomain.Active, &later, now, false, false},
		{"canceled with access remaining", subdomain.Canceled, &later, earlier, false, false},
		{"grace with recent proof", subdomain.Grace, &later, now.Add(-subdomain.ProofFreshness + time.Minute), false, false},
		{"missing validity", subdomain.Active, nil, now, false, false},
		{"expired validity", subdomain.Active, &earlier, now, false, false},
		{"expired proof", subdomain.Active, &later, now.Add(-subdomain.ProofFreshness), false, false},
		{"future proof", subdomain.Active, &later, later, false, false},
		{"refresh required", subdomain.Active, &later, now, false, true},
		{"retired", subdomain.Active, &later, now, true, false},
		{"pending", subdomain.Pending, &later, now, false, false},
		{"paused", subdomain.Paused, &later, now, false, false},
		{"on hold", subdomain.Hold, &later, now, false, false},
		{"expired", subdomain.Expired, &later, now, false, false},
		{"revoked", subdomain.Revoked, &later, now, false, false},
		{"unknown", subdomain.Unknown, &later, now, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.Pool.Exec(t.Context(), `UPDATE subscription_purchases
				SET state=$2, valid_until=$3, verified_at=$4, retired=$5, refresh_required=$6
				WHERE account_id=$1`, owner, tc.state, tc.until, tc.verified, tc.retired, tc.refresh)
			if err != nil {
				t.Fatal(err)
			}
			proof := subdomain.Snapshot{State: tc.state, VerifiedAt: tc.verified, Retired: tc.retired}
			if tc.until != nil {
				proof.ValidUntil = *tc.until
			}
			if tc.refresh {
				proof.VerifiedAt = time.Time{}
			}
			var want *time.Time
			if status := subdomain.Evaluate(&proof, now, true); len(status.Capabilities) > 0 {
				want = status.ValidUntil
			}
			checkPaidSummary(t, service, owner, want)
		})
	}
	// A store proof must have a real expiry. PostgreSQL also accepts infinity.
	if _, err := store.Pool.Exec(t.Context(), `UPDATE subscription_purchases
		SET state='ACTIVE', valid_until='infinity', verified_at=statement_timestamp(),
		    retired=false, refresh_required=false WHERE account_id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	checkPaidSummary(t, service, owner, nil)
}

func TestAccountPaidSummaryOwnerAndConcurrentRevalidation(t *testing.T) {
	store, service, session, owner := grantService(t)
	ctx := t.Context()
	other := newUUIDForTest(t)
	if _, err := store.Pool.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES($1,$2,'active')", other, "synthetic-"+other); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateGrant(ctx, session, grantInput(owner, "PRO", "synthetic admin grant only", newUUIDForTest(t))); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	soon, later := now.Add(time.Hour), now.Add(2*time.Hour)
	addStorePurchase(t, store, other, "a", "production", now.Add(5*time.Hour), now)
	checkPaidSummary(t, service, owner, nil)
	addStorePurchase(t, store, owner, "b", "production", soon, now)
	addStorePurchase(t, store, owner, "c", "test", later, now)
	addStorePurchase(t, store, owner, "d", "test", now.Add(3*time.Hour), now.Add(-subdomain.ProofFreshness))

	// A reader on another connection must see a consistent summary before
	// the invalidation commits and only the remaining proof afterwards.
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(tx)
	if _, err := tx.Exec(ctx, "UPDATE subscription_purchases SET refresh_required=true WHERE token_digest=$1", strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	checkPaidSummary(t, service, owner, &later)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	checkPaidSummary(t, service, owner, &soon)
	if _, err := store.Pool.Exec(ctx, "UPDATE accounts SET status='suspended' WHERE id=$1", owner); err != nil {
		t.Fatal(err)
	}
	checkPaidSummary(t, service, owner, nil)
}

func TestAccountPaidSummaryQueryFailure(t *testing.T) {
	store, _, _, owner := grantService(t)
	tx, err := store.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, err := store.PaidSummaryTx(t.Context(), tx, owner); !errors.Is(err, domain.ErrUnavailable) || got != (app.PaidSummary{}) {
		t.Fatalf("closed transaction returned %+v, %v", got, err)
	}
}
