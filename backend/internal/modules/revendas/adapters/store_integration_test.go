//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendas/domain"
	plan "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendasbilling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
)

type term struct {
	start time.Time
	paid  bool
}

func (s term) LockedStatus(ctx context.Context, tx pgx.Tx, owner string) (plan.Status, error) {
	_, err := tx.Exec(ctx, "SELECT id FROM accounts WHERE id=$1 AND status='active' FOR UPDATE", owner)
	return plan.Status{Start: s.start, End: s.start.Add(30 * 24 * time.Hour), Active: s.paid}, err
}
func TestProposalIsolationRetentionAndBrandRace(t *testing.T) {
	f := orgtest.New(t)
	role, password := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, password, 6)
	ctx := t.Context()
	const owner = "00000000-0000-4000-8000-000000000095"
	const other = "00000000-0000-4000-8000-000000000096"
	if _, e := f.Admin.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES ($1,'shop-a','active'),($2,'shop-b','active')", owner, other); e != nil {
		t.Fatal(e)
	}
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	shop := Store{Pool: pool, Live: true, Billing: term{start, true}}
	draft := domain.Draft{Consent: true, Brand: "Loja Um", Comparison: domain.Comparison{KM: 1000, Years: 3, A: domain.Vehicle{Name: "A", Fuel: "etanol", Price: 430, Efficiency: 800}, B: domain.Vehicle{Name: "B", Fuel: "eletrico", Price: 90, Efficiency: 600}}}
	var wg sync.WaitGroup
	for _, brand := range []string{"Loja Um", "Loja Dois"} {
		wg.Go(func() {
			v := draft
			v.Brand = brand
			if _, e := shop.Publish(ctx, owner, v); e != nil && !errors.Is(e, ErrBrand) {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	status, err := shop.Status(ctx, owner)
	if err != nil || len(status.Proposals) != 1 || status.Brand != status.Proposals[0].Brand {
		t.Fatalf("brand race: %d %v", len(status.Proposals), err)
	}
	link := status.Proposals[0]
	if link.Expires.Sub(link.Created) < 90*24*time.Hour || link.Expires.Sub(link.Created) > 90*24*time.Hour+time.Second {
		t.Fatal("wrong link lifetime")
	}
	draft.Brand = link.Brand
	if dash, e := shop.Status(ctx, other); e != nil || len(dash.Proposals) > 0 || dash.Brand != "" {
		t.Fatal("foreign dashboard", e)
	}
	if err := shop.Revoke(ctx, other, link.ID); err != nil {
		t.Fatal(err)
	}
	sandbox := shop
	sandbox.Live = false
	if _, e := sandbox.Read(ctx, link.ID); !errors.Is(e, ErrMissing) {
		t.Fatal("live data in sandbox", e)
	}
	inactive := shop
	inactive.Billing = term{start, false}
	if _, e := inactive.Publish(ctx, owner, draft); !errors.Is(e, ErrInactive) {
		t.Fatal("unpaid publication", e)
	}
	view, e := inactive.Read(ctx, link.ID)
	if e != nil || view.URL != link.URL {
		t.Fatal("published link expired with plan", e)
	}
	raw, _ := json.Marshal(view)
	if strings.Contains(string(raw), owner) || strings.Contains(string(raw), "account_id") {
		t.Fatal("owner leak")
	}
	if e := inactive.Revoke(ctx, owner, link.ID); e != nil {
		t.Fatal(e)
	}
	if _, e := shop.Read(ctx, link.ID); !errors.Is(e, ErrMissing) {
		t.Fatal("revocation failed")
	}
	published, e := shop.Publish(ctx, owner, draft)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.Admin.Exec(ctx, "UPDATE revendas_proposals SET created_at=now()-interval '91 days',expires_at=now()-interval '1 hour'"); e != nil {
		t.Fatal(e)
	}
	if _, e := shop.Read(ctx, published.ID); !errors.Is(e, ErrMissing) {
		t.Fatal("expired link usable")
	}
	if err := shop.PurgeExpired(ctx); err != nil {
		t.Fatal(err)
	}
	if s, e := shop.Status(ctx, owner); e != nil || s.Brand != draft.Brand || len(s.Proposals) != 0 {
		t.Fatal("retention broke current brand", e)
	}
	shop.Billing = term{start.Add(time.Second), true}
	draft.Brand = "Renovada"
	renewed, e := shop.Publish(ctx, owner, draft)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.Admin.Exec(ctx, "UPDATE accounts SET status='suspended' WHERE id=$1", owner); e != nil {
		t.Fatal(e)
	}
	if _, e := shop.Read(ctx, renewed.ID); !errors.Is(e, ErrMissing) {
		t.Fatal("suspended owner link usable")
	}
	if _, e = f.Admin.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", owner); e != nil {
		t.Fatal(e)
	}
	var count int
	if e := f.Admin.QueryRow(ctx, "SELECT (SELECT count(*) FROM revendas_brands)+(SELECT count(*) FROM revendas_proposals)").Scan(&count); e != nil || count != 0 {
		t.Fatal("erasure", count, e)
	}
}
