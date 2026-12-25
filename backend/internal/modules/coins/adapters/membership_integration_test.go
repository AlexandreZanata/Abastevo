//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// B-BR-COIN-01, -02, -19, BUC-COIN-01, BUC-COIN-06, BUC-COIN-07.
func TestJoinLeaveAndInstallations(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	ana, bob, phone := w.driver(), w.driver(), newID(t)

	wallet, err := w.service.Wallet(ctx, ana)
	if err != nil || !wallet.Enabled || wallet.Membership.Joined || wallet.Balance != 0 || len(wallet.Visits) != 0 ||
		wallet.Limits.WeekLimit != 100 || wallet.TermsVersion != terms || len(wallet.Offers) != 1 || wallet.Offers[0].Reason != domain.ExchangeFirst {
		t.Fatalf("wallet before joining: %+v %v", wallet, err)
	}
	if n := read[int](w, `SELECT count(*) FROM coin_accounts`); n != 0 {
		t.Fatal("reading the wallet joined the account")
	}
	if _, err := w.service.Join(ctx, ana, phone, "coins-terms-v0"); !errors.Is(err, domain.ErrTermsOutdated) {
		t.Fatalf("old terms: %v", err)
	}
	if _, err := w.service.SetGuardian(ctx, ana, true); !errors.Is(err, domain.ErrNotJoined) {
		t.Fatalf("title without joining: %v", err)
	}
	if view, err := w.service.Leave(ctx, ana); err != nil || view.Joined {
		t.Fatalf("leaving without joining: %+v %v", view, err)
	}
	joined, err := w.service.Join(ctx, ana, phone, terms)
	if err != nil || !joined.Joined || !joined.JoinedAt.Equal(noon) || joined.ShowGuardian {
		t.Fatalf("join: %+v %v", joined, err)
	}
	if n := read[int](w, `SELECT count(*) FROM coin_installations WHERE installation_digest=$1`, domain.InstallationDigest(phone)); n != 1 {
		t.Fatal("digest not kept")
	}

	// The second account of the phone is refused, now and after the first left.
	refused := func(when string) {
		t.Helper()
		if _, err := w.service.Join(ctx, bob, phone, terms); !errors.Is(err, domain.ErrDeviceInUse) {
			t.Fatalf("second account %s: %v", when, err)
		}
		if n := read[int](w, `SELECT count(*) FROM coin_accounts WHERE account_id=$1`, bob.AccountID); n != 0 {
			t.Fatal("a refused join left a membership")
		}
	}
	refused("while joined")
	w.at(noon.Add(time.Hour))
	if again, err := w.service.Join(ctx, ana, phone, terms); err != nil || !again.JoinedAt.Equal(noon) {
		t.Fatalf("a repeated join must keep its period: %+v %v", again, err)
	}
	if view, err := w.service.SetGuardian(ctx, ana, true); err != nil || !view.ShowGuardian {
		t.Fatalf("title: %+v %v", view, err)
	}
	if view, err := w.service.Leave(ctx, ana); err != nil || view.Joined || view.ShowGuardian {
		t.Fatalf("leave: %+v %v", view, err)
	}
	refused("after the first left")
	// The account may move to a new phone and keeps the old one.
	w.at(noon.Add(2 * time.Hour))
	if view, err := w.service.Join(ctx, ana, newID(t), terms); err != nil || !view.JoinedAt.Equal(noon.Add(2*time.Hour)) || view.ShowGuardian {
		t.Fatalf("new phone: %+v %v", view, err)
	}
	refused("after the first moved")

	// B-BR-COIN-19: off refuses joining and exchanging; leaving still works.
	w.service.Enabled = false
	if _, err := w.service.Join(ctx, bob, newID(t), terms); !errors.Is(err, domain.ErrOff) {
		t.Fatalf("join while off: %v", err)
	}
	if _, err := w.service.Redeem(ctx, ana, newID(t), domain.OfferWeek); !errors.Is(err, domain.ErrOff) {
		t.Fatalf("exchange while off: %v", err)
	}
	if wallet, err := w.service.Wallet(ctx, ana); err != nil || wallet.Enabled || wallet.Offers[0].Reason != domain.ExchangeOff {
		t.Fatalf("wallet while off: %+v %v", wallet, err)
	}
	if _, err := w.service.Leave(ctx, ana); err != nil {
		t.Fatal(err)
	}
}

func TestOnePhoneAdmitsOneOfManyAccounts(t *testing.T) {
	w := newWorld(t)
	phone := newID(t)
	var group sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		p := w.driver()
		group.Go(func() {
			_, err := w.service.Join(context.Background(), p, phone, terms)
			results <- err
		})
	}
	group.Wait()
	close(results)
	joined := 0
	for err := range results {
		if err == nil {
			joined++
		} else if !errors.Is(err, domain.ErrDeviceInUse) {
			t.Fatal(err)
		}
	}
	if n := read[int](w, `SELECT count(*) FROM coin_accounts`); joined != 1 || n != 1 {
		t.Fatalf("%d joined, %d stored", joined, n)
	}
}

// Every command needs the live account, session, binding and key of its own.
func TestCommandsRefuseStaleAndForeignProof(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	p, other := w.rich(), w.driver()
	calls := map[string]struct {
		signed bool
		run    func(app.Principal) error
	}{
		"wallet":   {false, func(p app.Principal) error { _, err := w.service.Wallet(ctx, p); return err }},
		"ledger":   {false, func(p app.Principal) error { _, err := w.service.Ledger(ctx, p, 0, 10); return err }},
		"visits":   {false, func(p app.Principal) error { _, err := w.service.Visits(ctx, p, app.VisitCursor{}, 10); return err }},
		"join":     {true, func(p app.Principal) error { _, err := w.service.Join(ctx, p, newID(t), terms); return err }},
		"leave":    {true, func(p app.Principal) error { _, err := w.service.Leave(ctx, p); return err }},
		"settings": {true, func(p app.Principal) error { _, err := w.service.SetGuardian(ctx, p, true); return err }},
		"redeem": {true, func(p app.Principal) error {
			_, err := w.service.Redeem(ctx, p, newID(t), domain.OfferWeek)
			return err
		}},
	}
	refuse := func(when string, signedOnly bool, p app.Principal) {
		t.Helper()
		for name, call := range calls {
			if signedOnly && !call.signed {
				continue
			}
			if err := call.run(p); !errors.Is(err, domain.ErrUnauthorized) {
				t.Errorf("%s with %s: %v", name, when, err)
			}
		}
	}
	change := func(edit func(*app.Principal)) app.Principal { q := p; edit(&q); return q }
	refuse("no session", false, change(func(q *app.Principal) { q.FamilyID = "" }))
	refuse("a foreign session", false, change(func(q *app.Principal) { q.FamilyID = other.FamilyID }))
	refuse("a foreign account", false, change(func(q *app.Principal) { q.AccountID = other.AccountID }))
	refuse("no key", true, change(func(q *app.Principal) { q.KeyID = "" }))
	refuse("a foreign key", true, change(func(q *app.Principal) { q.KeyID = other.KeyID }))
	refuse("a foreign contributor", true, change(func(q *app.Principal) { q.ContributorID, q.KeyID = other.ContributorID, other.KeyID }))
	w.exec(`UPDATE identity_keys SET revoked_at=now() WHERE id=$1`, p.KeyID)
	refuse("a revoked key", true, p)
	w.exec(`UPDATE identity_keys SET revoked_at=NULL WHERE id=$1`, p.KeyID)
	w.exec(`UPDATE account_session_families SET access_expires=clock_timestamp() WHERE id=$1`, p.FamilyID)
	refuse("an ended session", false, p)
	w.exec(`UPDATE account_session_families SET access_expires=clock_timestamp()+interval '1 hour' WHERE id=$1`, p.FamilyID)
	w.exec(`UPDATE accounts SET status='suspended' WHERE id=$1`, p.AccountID)
	refuse("a suspended account", false, p)
	if got := w.balance(p); got != 100 {
		t.Fatalf("a refused command changed the balance: %d", got)
	}
}

// B-BR-COIN-07: the wallet names the stations that pay the account nothing, so
// that the app never offers coins there.
func TestWalletNamesTheOwnStations(t *testing.T) {
	w := newWorld(t)
	p, other := w.member(), w.driver()
	active, paused := w.station(), w.station()
	w.represent(p, active, "active")
	w.represent(p, paused, "suspended")
	w.represent(p, w.station(), "revoked")
	w.represent(other, w.station(), "active")
	wallet, err := w.service.Wallet(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{active, paused}
	slices.Sort(want)
	if !slices.Equal(wallet.OwnStationIDs, want) {
		t.Fatalf("own stations: %v, want %v", wallet.OwnStationIDs, want)
	}
	if wallet, err = w.service.Wallet(t.Context(), w.driver()); err != nil || wallet.OwnStationIDs == nil || len(wallet.OwnStationIDs) != 0 {
		t.Fatalf("no representation: %v %v", wallet.OwnStationIDs, err)
	}
}

// B-BR-COIN-17, -19: the end of the program takes no coin away. A visit that
// waited still finishes, no new one starts, and the member reads everything
// and may leave (BUC-COIN-07).
func TestTheEndOfTheProgramKeepsTheBalance(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	p, station := w.trusted(), w.station()
	w.oldVisit(p, noon.Add(-25*day), 20)
	waiting := w.visit(shot{who: p, station: station})
	w.settle()
	w.service.Enabled = false
	wallet, err := w.service.Wallet(ctx, p)
	if err != nil || wallet.Enabled || wallet.Balance != 20 || wallet.PendingCoins != 20 || !wallet.Membership.Joined || len(wallet.Visits) == 0 {
		t.Fatalf("wallet at the end: %+v %v", wallet, err)
	}
	w.at(noon.Add(domain.ReleaseDelay + time.Minute))
	w.release()
	w.expect(waiting, "CREDITED 20 - NONE {}")
	if _, err := w.service.Redeem(ctx, p, newID(t), domain.OfferWeek); !errors.Is(err, domain.ErrOff) {
		t.Fatalf("exchange at the end: %v", err)
	}
	if entries, err := w.service.Ledger(ctx, p, 0, 10); err != nil || len(entries) != 2 {
		t.Fatalf("movements at the end: %+v %v", entries, err)
	}
	if view, err := w.service.Leave(ctx, p); err != nil || view.Joined {
		t.Fatalf("leave at the end: %+v %v", view, err)
	}
	w.service.Enabled = true
	if wallet, err = w.service.Wallet(ctx, p); err != nil || wallet.Balance != 40 || wallet.PendingCoins != 0 {
		t.Fatalf("the program came back: %+v %v", wallet, err)
	}
	w.audit()
}

// An identity that changes hands between the photo and its validation takes no
// visit to the new holder: neither the coins nor the station of somebody else
// (B-BR-COIN-01, B-BR-EXP-08).
func TestAVisitOfTheEarlierHolderNeverGoesToTheNextOne(t *testing.T) {
	w := newWorld(t)
	first, second := w.member(), w.member()
	station := w.station()
	board := w.store(shot{who: first, station: station})
	w.at(w.now().Add(time.Second))
	w.unbind(first.AccountID, first.ContributorID)
	w.bind(second.AccountID, first.ContributorID)
	for _, observation := range board.prices {
		if created, err := w.record(observation); err != nil || created {
			t.Error("a price of the earlier holder became a visit:", created, err)
		}
	}
	if visits := read[int](w, `SELECT count(*) FROM coin_visits WHERE account_id=$1`, second.AccountID); visits != 0 {
		t.Error("visits of the new holder:", visits)
	}
	// The same holder may let its identity go and take it back.
	own := w.store(shot{who: second, station: station})
	w.unbind(second.AccountID, second.ContributorID)
	w.bind(second.AccountID, second.ContributorID)
	for _, observation := range own.prices {
		if created, err := w.record(observation); err != nil || !created {
			t.Error("the holder lost an own visit:", created, err)
		}
	}
	// What the new holder photographs with the taken identity counts.
	w.at(w.now().Add(3 * time.Minute))
	second.ContributorID, second.KeyID = first.ContributorID, first.KeyID
	if id := w.visit(shot{who: second, station: w.station()}); id == "" {
		t.Error("the visit of the new holder is missing")
	}
}
