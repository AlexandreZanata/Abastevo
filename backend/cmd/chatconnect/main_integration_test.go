//go:build integration

package main

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	importer "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	read "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

func synthetic(t *testing.T) (*orgtest.Fixture, accounts, string, string) {
	t.Helper()
	f := orgtest.New(t)
	ctx := t.Context()
	a := newAccounts(f.Admin)
	first, err := a.service.CreateKeyAccount(ctx, "testalpha")
	if err != nil {
		t.Fatal(err)
	}
	other, err := a.service.CreateKeyAccount(ctx, "testbravo")
	if err != nil {
		t.Fatal(err)
	}
	station, err := directory.NewRepository(f.Admin).ResolveCNPJ(ctx, "11222333000181", "Synthetic chat station", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Admin.Exec(ctx, `UPDATE directory_stations SET state=$2,municipality_code=$3 WHERE id=$1`, station.ID, "SP", "3550308"); err != nil {
		t.Fatal(err)
	}
	im := importer.NewImporter(f.Admin)
	start := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	run, err := im.BeginRun(ctx, official.ImportKey{SourceURL: "https://example.invalid/survey.xlsx", SourceChecksum: strings.Repeat("b", 64), ParserVersion: "chat-test"}, start, start.AddDate(0, 0, 6))
	if err != nil {
		t.Fatal(err)
	}
	var tally official.QuarantineTally
	_, err = im.StageBatch(ctx, run.RevisionID, []official.PriceRow{{StationID: station.ID, Product: "GASOLINE_REGULAR", Unit: "L", AmountMilli: 6290, RawText: "synthetic", CollectedOn: start, SourceRow: 1}}, &tally)
	if err != nil {
		t.Fatal(err)
	}
	end, err := im.FinishRun(ctx, run.RunID, run.RevisionID, &tally)
	if err != nil || !end.Published {
		t.Fatal("publish", err)
	}
	return f, a, first.Key, other.Key
}

func TestPostGISActiveWebOwnerAndSurvey(t *testing.T) {
	f, admin, key, other := synthetic(t)
	pool := chatRuntime(t, f)
	t.Run("readiness requires a writable primary", func(t *testing.T) {
		checkWritableReadiness(t, pool)
	})
	a := newAccounts(pool)
	ctx := t.Context()
	if len(f.Organizations) != 2 {
		t.Fatal("expected two organization fixtures")
	}
	price := prices(read.NewReader(pool))
	q, err := price(ctx, domain.Query{State: "SP", Fuel: "GASOLINE_REGULAR"})
	if err != nil || q.Numerator != 6290 || q.Count != 1 {
		t.Fatal(q, err)
	}
	if _, err = price(ctx, domain.Query{State: "RJ", Fuel: "GASOLINE_REGULAR"}); err == nil {
		t.Fatal("fabricated price")
	}
	if _, err = a.Login(ctx, "invalid"); err == nil {
		t.Fatal("invalid key")
	}
	first, err := a.Login(ctx, key)
	if err != nil || !a.Live(ctx, first) {
		t.Fatal("login", err)
	}
	second, err := a.Login(ctx, other)
	if err != nil || !a.Live(ctx, second) {
		t.Fatal("other login", err)
	}
	crossed := first
	crossed.Owner = second.Owner
	if a.Live(ctx, crossed) {
		t.Fatal("cross-account access")
	}
	s := app.New(time.Now, a.Live)
	s.Open("first", first)
	req := domain.Request{Client: domain.Client{ID: "test", Redirect: "https://example.invalid/cb"}, Scope: "prices.read budget.prepare", Challenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"}
	id := s.Preview("first", first, req)
	_, code, _ := s.Decide("first", first, id, true, true)
	var wg sync.WaitGroup
	var wins atomic.Int32
	var token string
	for range 8 {
		wg.Go(func() {
			reply, ok := s.Exchange(ctx, code, req.Client.ID, req.Client.Redirect, "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
			if ok {
				wins.Add(1)
				token = reply.Token
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal("concurrent code replay")
	}
	if _, ok := s.Access(ctx, token); ok {
		t.Fatal("replayed exchange left live token")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if a.Live(cancelled, first) {
		t.Fatal("outage accepted")
	}
	if err = admin.service.SuspendAccount(ctx, first.Owner); err != nil || a.Live(ctx, first) || !a.Live(ctx, second) {
		t.Fatal("suspension", err)
	}
	if err = a.Logout(ctx, second); err != nil || a.Live(ctx, second) {
		t.Fatal("logout", err)
	}
}
