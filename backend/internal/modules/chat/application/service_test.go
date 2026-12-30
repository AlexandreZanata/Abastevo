package application

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
)

const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"

func TestConcurrentExchangeAndConfirmationHaveAtMostOneWinner(t *testing.T) {
	now := time.Unix(1000, 0)
	s := New(func() time.Time { return now }, func(context.Context, Proof) bool { return true })
	ctx := t.Context()
	req := domain.Request{Client: domain.Client{ID: "a", Redirect: "https://client.invalid/cb"}, Scope: "prices.read budget.prepare", Challenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"}
	p := Proof{Owner: "owner", Family: "family", Expires: 1600}
	if !s.Open("key", p) {
		t.Fatal("login")
	}
	id := s.Preview("key", p, req)
	_, code, ok := s.Decide("key", p, id, true, true)
	if !ok {
		t.Fatal("grant")
	}
	if _, _, ok = s.Decide("key", p, id, true, true); ok {
		t.Fatal("consent replay")
	}
	once := func(fn func() bool) {
		var wins atomic.Int32
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				if fn() {
					wins.Add(1)
				}
			})
		}
		wg.Wait()
		if wins.Load() != 1 {
			t.Fatalf("winners %d", wins.Load())
		}
	}
	once(func() bool { _, ok := s.Exchange(ctx, code, req.Client.ID, req.Client.Redirect, verifier); return ok })
	id = s.Preview("key", p, req)
	_, code, _ = s.Decide("key", p, id, true, true)
	reply, ok := s.Exchange(ctx, code, req.Client.ID, req.Client.Redirect, verifier)
	if !ok {
		t.Fatal("exchange")
	}
	grant, ok := s.Access(ctx, reply.Token)
	if !ok {
		t.Fatal("access")
	}
	once(func() bool { return s.Prepare(ctx, grant, domain.Budget{Litres: 10}, "id") != "" })
	list := s.List(ctx, p)
	if len(list) != 1 || list[0].Pending == nil {
		t.Fatal("preview")
	}
	other := Proof{Owner: "other", Expires: 1600}
	if len(s.List(ctx, other)) != 0 || s.Revoke(other, list[0].ID) {
		t.Fatal("owner leak")
	}
	once(func() bool { _, ok := s.Resolve(ctx, p, list[0].Pending.ID, true); return ok })
	if s.Prepare(ctx, grant, domain.Budget{Litres: 10}, "another") != "" {
		t.Fatal("duplicate after confirm")
	}
	if !s.Revoke(p, list[0].ID) || s.Prepare(ctx, grant, domain.Budget{Litres: 20}, "new") != "" {
		t.Fatal("revoked")
	}
}

func TestExpiredCodeAndRevokedSourceCannotAuthorizePendingWork(t *testing.T) {
	now := time.Unix(1000, 0)
	live := true
	s := New(func() time.Time { return now }, func(context.Context, Proof) bool { return live })
	ctx := t.Context()
	p := Proof{Owner: "original", Family: "one", Expires: 1600}
	s.Open("key", p)
	issue := func() string {
		req := domain.Request{Client: domain.Client{ID: "a", Redirect: "https://client.invalid/cb"}, Scope: "prices.read budget.prepare", Challenge: digest(verifier)}
		_, code, _ := s.Decide("key", p, s.Preview("key", p, req), true, true)
		return code
	}
	code := issue()
	now = now.Add(time.Minute)
	exchange := func(code string) (Token, bool) {
		return s.Exchange(ctx, code, "a", "https://client.invalid/cb", verifier)
	}
	if _, ok := exchange(code); ok {
		t.Fatal("expired code")
	}
	token, ok := exchange(issue())
	if !ok {
		t.Fatal("exchange")
	}
	a, _ := s.Access(ctx, token.Token)
	s.Prepare(ctx, a, domain.Budget{Litres: 5}, "x")
	id := s.List(ctx, p)[0].Pending.ID
	if _, ok := s.Resolve(ctx, Proof{Owner: "other"}, id, true); ok {
		t.Fatal("foreign approval")
	}
	live = false
	if _, ok := s.Access(ctx, token.Token); ok {
		t.Fatal("revoked access")
	}
	if _, ok := s.Resolve(ctx, p, id, true); ok {
		t.Fatal("revoked source confirmation")
	}
	live = true
	now = now.Add(10 * time.Minute)
	if _, ok := s.Access(ctx, token.Token); ok {
		t.Fatal("expired token")
	}
}

func TestDisconnectDuringReviewRevokesThePendingBudget(t *testing.T) {
	// Coordinate precisely at the account lookup, outside the ledger lock.
	started, resume := make(chan struct{}), make(chan struct{})
	var reviewing atomic.Bool
	now := time.Unix(1000, 0)
	s := New(func() time.Time { return now }, func(context.Context, Proof) bool {
		if reviewing.Load() {
			close(started)
			<-resume
		}
		return true
	})
	ctx := t.Context()
	p := Proof{Owner: "original", Family: "one", Expires: 1600}
	req := domain.Request{Client: domain.Client{ID: "a", Redirect: "https://client.invalid/cb"}, Scope: "prices.read budget.prepare", Challenge: digest(verifier)}
	s.Open("key", p)
	_, code, _ := s.Decide("key", p, s.Preview("key", p, req), true, true)
	token, _ := s.Exchange(ctx, code, "a", req.Client.Redirect, verifier)
	access, _ := s.Access(ctx, token.Token)
	if s.Prepare(ctx, access, domain.Budget{Litres: 14}, "first") == "" {
		t.Fatal("prepare")
	}
	connection := s.List(ctx, p)[0]
	reviewing.Store(true)
	done := make(chan bool, 1)
	go func() {
		_, ok := s.Resolve(ctx, p, connection.Pending.ID, true)
		done <- ok
	}()
	<-started
	revoked := s.Revoke(p, connection.ID)
	close(resume)
	if <-done || !revoked {
		t.Fatal("review raced past revocation")
	}
}

func TestConsentCannotAcquireUnrequestedPrivilegesOrMoreThanSixGrants(t *testing.T) {
	now := time.Unix(1000, 0)
	s := New(func() time.Time { return now }, func(context.Context, Proof) bool { return true })
	ctx := t.Context()
	p := Proof{Owner: "original", Family: "one", Expires: 1600}
	s.Open("key", p)
	req := domain.Request{Client: domain.Client{ID: "a", Redirect: "https://client.invalid/cb"}, Scope: domain.Read, Challenge: digest(verifier)}
	issue := func(prepare bool) (string, bool) {
		_, code, ok := s.Decide("key", p, s.Preview("key", p, req), true, prepare)
		return code, ok
	}
	if _, ok := issue(true); ok {
		t.Fatal("unexpected scope escalation")
	}
	for range 6 {
		code, ok := issue(false)
		if !ok {
			t.Fatal("grant")
		}
		token, ok := s.Exchange(ctx, code, "a", req.Client.Redirect, verifier)
		if !ok || token.Scope != domain.Read {
			t.Fatal("read grant")
		}
		for i := range 121 {
			a, allowed := s.Access(ctx, token.Token)
			if allowed != (i < 120) || a.PrepareAllowed {
				t.Fatal("read access limit", i)
			}
		}
	}
	if _, ok := issue(false); ok {
		t.Fatal("too many connections")
	}
	s.Close("key", p)
	if len(s.List(ctx, p)) != 0 {
		t.Fatal("connected after sign-out of the authorizing family")
	}
}

func TestReceiptsCannotCrossGrantsOrAuthorizeDownloads(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(1000, 0)
	s := New(func() time.Time { return now }, func(context.Context, Proof) bool { return true })
	p := Proof{Owner: "test", Expires: 1600}
	s.Open("key", p)
	issue := func() Access {
		req := domain.Request{Client: domain.Client{ID: "a", Redirect: "https://client.invalid/cb"}, Scope: domain.Read + " " + domain.Prepare, Challenge: digest(verifier)}
		_, code, _ := s.Decide("key", p, s.Preview("key", p, req), true, true)
		token, _ := s.Exchange(ctx, code, "a", req.Client.Redirect, verifier)
		a, _ := s.Access(ctx, token.Token)
		return a
	}
	first, second := issue(), issue()
	for litres, want := range map[int]string{40: "confirmed", 80: "rejected"} {
		receipt := s.Prepare(ctx, first, domain.Budget{Litres: litres}, want)
		if receipt == "" || s.Status(first, receipt) != "pending_confirmation" || s.Status(second, receipt) != "" {
			t.Fatal("receipt needs its originating grant")
		}
		if _, ok := s.Resolve(ctx, p, receipt, true); ok {
			t.Fatal("public receipt used as private approval")
		}
		for _, c := range s.List(ctx, p) {
			if c.Pending != nil {
				if _, ok := s.Resolve(ctx, p, c.Pending.ID, want == "confirmed"); !ok {
					t.Fatal("review")
				}
			}
		}
		if s.Status(first, receipt) != want {
			t.Fatal("missing decision")
		}
	}
}

func TestFleetAndSingleVolumeCompeteForOnePendingReview(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(1000, 0)
	ledger := New(func() time.Time { return now }, func(context.Context, Proof) bool { return true })
	owner := Proof{Owner: "owner", Family: "web", Expires: 1600}
	ledger.Open("page", owner)
	request := domain.Request{Client: domain.Client{ID: "test", Redirect: "https://client.invalid/cb"}, Scope: domain.Read + " " + domain.Prepare, Challenge: digest(verifier)}
	_, code, _ := ledger.Decide("page", owner, ledger.Preview("page", owner, request), true, true)
	token, _ := ledger.Exchange(ctx, code, "test", request.Client.Redirect, verifier)
	grant, ok := ledger.Access(ctx, token.Token)
	if !ok {
		t.Fatal("no grant")
	}
	q := domain.Quote{State: "SP", Fuel: "DIESEL_S10", Start: "2026-01-04", End: "2026-01-10", Count: 1, Numerator: 6000, Denominator: 1}
	individual, err := q.Budget(40)
	if err != nil {
		t.Fatal(err)
	}
	fleet, err := q.FleetBudget(domain.FleetPlan{TripKM: 120, TripsPerMonth: 1, KMPerLitreTenths: 30})
	if err != nil || individual.Cents != fleet.Cents {
		t.Fatal("expected equal totals")
	}
	type decision struct {
		receipt string
		budget  domain.Budget
	}
	replies := make(chan decision, 2)
	for id, b := range map[string]domain.Budget{"fleet": fleet, "personal": individual} {
		go func() { replies <- decision{ledger.Prepare(ctx, grant, b, id), b} }()
	}
	first, second := <-replies, <-replies
	if first.receipt == "" {
		first, second = second, first
	}
	if first.receipt == "" || second.receipt != "" {
		t.Fatal("expected one pending draft")
	}
	pending := ledger.List(ctx, owner)[0].Pending
	if pending == nil || pending.Budget != first.budget {
		t.Fatal("draft no longer matches its assumptions")
	}
	if _, ok := ledger.Resolve(ctx, owner, pending.ID, false); !ok || ledger.Status(grant, first.receipt) != "rejected" {
		t.Fatal("rejection")
	}
	if ledger.Prepare(ctx, grant, first.budget, "new ID") != "" {
		t.Fatal("replayed rejected draft")
	}
	if ledger.Prepare(ctx, grant, second.budget, "next") == "" {
		t.Fatal("different assumptions with the same cost must remain distinct")
	}
}
