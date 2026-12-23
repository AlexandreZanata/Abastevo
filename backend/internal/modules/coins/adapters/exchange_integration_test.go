//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// B-BR-COIN-15, -16, BUC-COIN-04.
func TestExchangeRules(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	redeem := func(p app.Principal) (app.Redemption, error) {
		return w.service.Redeem(ctx, p, newID(t), domain.OfferWeek)
	}
	refused := func(when string, p app.Principal, reason domain.ExchangeReason) {
		t.Helper()
		if _, err := redeem(p); !refusedWith(err, reason) {
			t.Fatalf("%s: %v", when, err)
		}
	}
	if _, err := w.service.Redeem(ctx, w.rich(), newID(t), "premium-year"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown offer: %v", err)
	}

	// Four credited visits, then five on two days, then too young an account.
	four, clustered, young := w.member(), w.member(), w.rich()
	for i := range 4 {
		w.oldVisit(four, noon.Add(-time.Duration(20+i)*day), 20)
	}
	for i := range 6 {
		w.oldVisit(clustered, noon.Add(-time.Duration(20+i%2)*day), 20)
	}
	w.exec(`UPDATE accounts SET created_at=$2 WHERE id=$1`, young.AccountID, noon.Add(-14*day+time.Second))
	refused("four visits", four, domain.ExchangeFirst)
	refused("two days", clustered, domain.ExchangeFirst)
	refused("young account", young, domain.ExchangeFirst)
	w.at(noon.Add(time.Second))
	if _, err := redeem(young); err != nil {
		t.Fatalf("account of exactly 14 days: %v", err)
	}
	w.at(noon)
	refused("a driver outside the program", w.driver(), domain.ExchangeFirst)

	// Success, replay, conflict and an empty balance.
	p, operation := w.rich(), newID(t)
	first, err := w.service.Redeem(ctx, p, operation, domain.OfferWeek)
	if err != nil || first.Replayed || first.Balance != 0 || !first.PremiumUntil.Equal(noon.Add(7*day)) {
		t.Fatalf("exchange: %+v %v", first, err)
	}
	w.at(noon.Add(day))
	again, err := w.service.Redeem(ctx, p, operation, domain.OfferWeek)
	if err != nil || !again.Replayed || again.Balance != first.Balance || !again.PremiumUntil.Equal(first.PremiumUntil) || !again.At.Equal(first.At) || again.Offer != first.Offer {
		t.Fatalf("replay: %+v %v", again, err)
	}
	refused("empty balance", p, domain.ExchangeBalance)
	// The same operation ID of another account is another operation.
	if other, err := w.service.Redeem(ctx, w.rich(), operation, domain.OfferWeek); err != nil || other.Replayed {
		t.Fatalf("foreign operation: %+v %v", other, err)
	}

	// Weeks add up to the bank of 31 days and never beyond.
	w.at(noon)
	saver := w.rich()
	for i := range 20 {
		w.oldVisit(saver, noon.Add(-time.Duration(25+i)*day), 20)
	}
	for i := 1; i <= 4; i++ {
		if got, err := redeem(saver); err != nil || !got.PremiumUntil.Equal(noon.Add(time.Duration(i)*7*day)) {
			t.Fatalf("week %d: %+v %v", i, got, err)
		}
	}
	refused("full bank", saver, domain.ExchangeBankFull)
	w.at(noon.Add(4 * day))
	if got, err := redeem(saver); err != nil || !got.PremiumUntil.Equal(noon.Add(35*day)) || got.Balance != 0 {
		t.Fatalf("bank with room again: %+v %v", got, err)
	}
	w.at(noon)

	// Premium of the team, a store or ads refuses; the balance stays and the
	// exchange works again afterwards. Leaving does not take the coins away.
	granted, buyer, watcher := w.rich(), w.rich(), w.rich()
	w.exec(`INSERT INTO entitlement_grants(id,account_id,tier,policy_version,state,start_at,end_at,reason) VALUES($1,$2,'PRO',1,'ACTIVE',$3,$4,'synthetic grant')`,
		newID(t), granted.AccountID, noon.Add(-day), noon.Add(day))
	w.exec(`INSERT INTO subscription_purchases(token_digest,account_id,environment,package_name,product_id,base_plan_id,state,valid_until,verified_at)
		VALUES(repeat('a',64),$1,'test','com.anpfuel','synthetic.premium','monthly','CANCELED',$2,$3)`, buyer.AccountID, noon.Add(day), noon.Add(-20*day))
	w.exec(`INSERT INTO premium_ad_balances(account_id,valid_until,updated_at) VALUES($1,$2,$3)`, watcher.AccountID, noon.Add(day), noon)
	refused("team grant", granted, domain.ExchangePremiumActive)
	refused("canceled purchase with a stale proof", buyer, domain.ExchangePremiumActive)
	refused("ad time", watcher, domain.ExchangePremiumActive)
	if w.balance(granted) != 100 || w.balance(buyer) != 100 || w.balance(watcher) != 100 {
		t.Fatal("a refused exchange took coins")
	}
	w.at(noon.Add(day))
	if _, err := w.service.Leave(ctx, granted); err != nil {
		t.Fatal(err)
	}
	for _, p := range []app.Principal{granted, buyer, watcher} {
		if _, err := redeem(p); err != nil {
			t.Fatalf("after the other Premium ended: %v", err)
		}
	}
	w.audit()
}

// brokenPremium fails after the coins module already chose to exchange.
type brokenPremium struct{ app.Premium }

func (brokenPremium) ExtendCoinTime(context.Context, pgx.Tx, string, time.Duration, time.Duration, time.Time) (time.Time, error) {
	return time.Time{}, errors.New("synthetic failure")
}

func TestFailedPremiumKeepsTheCoins(t *testing.T) {
	w := newWorld(t)
	p, operation := w.rich(), newID(t)
	good := w.service.Store.(*adapters.Store)
	w.service.Store = adapters.NewStore(w.pool, brokenPremium{good.Premium})
	if _, err := w.service.Redeem(t.Context(), p, operation, domain.OfferWeek); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("broken Premium: %v", err)
	}
	if w.balance(p) != 100 || read[int](w, `SELECT count(*) FROM coin_ledger WHERE kind='REDEEM'`) != 0 {
		t.Fatal("a failed exchange changed the ledger")
	}
	w.service.Store = good
	if got, err := w.service.Redeem(t.Context(), p, operation, domain.OfferWeek); err != nil || got.Replayed {
		t.Fatalf("retry with the same operation: %+v %v", got, err)
	}
	w.audit()
}

func TestConcurrentExchanges(t *testing.T) {
	w := newWorld(t)
	run := func(p app.Principal, operation func() string) (fresh, replayed, refused int) {
		var mu sync.Mutex
		var group sync.WaitGroup
		for range 8 {
			id := operation()
			group.Go(func() {
				got, err := w.service.Redeem(context.Background(), p, id, domain.OfferWeek)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil && got.Replayed:
					replayed++
				case err == nil:
					fresh++
				case refusedWith(err, domain.ExchangeBalance):
					refused++
				default:
					t.Error(err)
				}
			})
		}
		group.Wait()
		return fresh, replayed, refused
	}
	same, different := w.rich(), w.rich()
	id := newID(t)
	if fresh, replayed, refused := run(same, func() string { return id }); fresh != 1 || replayed != 7 || refused != 0 {
		t.Fatalf("same operation: %d fresh, %d replayed, %d refused", fresh, replayed, refused)
	}
	if fresh, replayed, refused := run(different, func() string { return newID(t) }); fresh != 1 || replayed != 0 || refused != 7 {
		t.Fatalf("different operations: %d fresh, %d replayed, %d refused", fresh, replayed, refused)
	}
	for _, p := range []app.Principal{same, different} {
		if end := read[time.Time](w, `SELECT valid_until FROM premium_coin_balances WHERE account_id=$1`, p.AccountID); w.balance(p) != 0 || !end.Equal(noon.Add(7*day)) {
			t.Fatalf("balance %d, end %v", w.balance(p), end)
		}
	}
	w.audit()
}

// Either the exchange or the fraud comes first; both orders end with an
// empty balance, one consistent ledger and a suspended account.
func TestExchangeRacesWithFraud(t *testing.T) {
	w := newWorld(t)
	exchanged := 0
	for range 12 {
		p := w.rich()
		visit := w.visit(shot{who: p, station: w.station(), presence: "NO_PIN"})
		w.settle()
		var group sync.WaitGroup
		var redeemErr, fraudErr error
		var result app.DecisionResult
		group.Go(func() { _, redeemErr = w.service.Redeem(context.Background(), p, newID(t), domain.OfferWeek) })
		group.Go(func() { result, fraudErr = w.decide(app.Decision{VisitID: visit, Action: app.Fraud}) })
		group.Wait()
		if fraudErr != nil || (redeemErr != nil && !refusedWith(redeemErr, domain.ExchangeSuspended)) {
			t.Fatalf("race: %v %v", redeemErr, fraudErr)
		}
		wantReversed := 100
		if redeemErr == nil {
			exchanged, wantReversed = exchanged+1, 0
		}
		premium := read[int](w, `SELECT count(*) FROM premium_coin_balances WHERE account_id=$1`, p.AccountID)
		if result.ReversedCoins != wantReversed || w.balance(p) != 0 || (premium == 1) != (redeemErr == nil) {
			t.Fatalf("reversed %d, balance %d, premium %d, exchange %v", result.ReversedCoins, w.balance(p), premium, redeemErr)
		}
	}
	t.Logf("exchange first in %d of 12", exchanged)
	w.audit()
}

func (w *world) programRows(account string) int {
	return read[int](w, `SELECT (SELECT count(*) FROM coin_ledger WHERE account_id=$1)+(SELECT count(*) FROM coin_visits WHERE account_id=$1)
		+(SELECT count(*) FROM coin_installations WHERE account_id=$1)+(SELECT count(*) FROM coin_accounts WHERE account_id=$1)
		+(SELECT count(*) FROM premium_coin_balances WHERE account_id=$1)`, account)
}

// B-BR-COIN-20, BUC-COIN-07: deletion wins or waits, and nothing is written
// after it.
func TestErasureRacesWithEveryWriter(t *testing.T) {
	w := newWorld(t)
	keeper := w.rich()
	for round := range 12 {
		p := w.rich()
		w.visit(shot{who: p, station: w.station()})
		w.settle()
		due := w.visit(shot{who: p, station: w.station(), at: w.now().Add(-domain.SettleDelay)})
		w.exec(`UPDATE coin_visits SET settle_after=$2 WHERE id=$1`, due, w.now())
		late := w.store(shot{who: p, station: w.station()}).prices["GASOLINE_REGULAR"]
		w.at(w.now().Add(time.Second))
		start := make(chan struct{})
		var group sync.WaitGroup
		race := func(run func() error, allowed ...error) {
			group.Go(func() {
				<-start
				err := run()
				for _, ok := range allowed {
					if errors.Is(err, ok) {
						return
					}
				}
				if err != nil {
					t.Errorf("round %d: %v", round, err)
				}
			})
		}
		ctx := context.Background()
		race(func() error { _, err := w.service.Settle(ctx, 100); return err })
		race(func() error { _, err := w.service.Release(ctx, 100); return err })
		race(func() error { _, err := w.record(late); return err })
		race(func() error {
			_, err := w.service.Redeem(ctx, p, newID(t), domain.OfferWeek)
			// The fraud decision of this race may suspend the account first.
			var refusal *app.ExchangeRefusal
			if errors.As(err, &refusal) && refusal.Reason == domain.ExchangeSuspended {
				return nil
			}
			return err
		}, domain.ErrUnauthorized)
		race(func() error {
			_, err := w.decide(app.Decision{VisitID: due, Action: app.Fraud})
			return err
		}, domain.ErrNotFound, domain.ErrVisitClosed)
		race(func() error {
			_, err := w.pool.Exec(ctx, `UPDATE accounts SET status='deleted' WHERE id=$1`, p.AccountID)
			return err
		})
		close(start)
		group.Wait()
		if created, err := w.record(late); err != nil || created {
			t.Fatalf("visit after the deletion: %v %v", created, err)
		}
		if left := w.programRows(p.AccountID); left != 0 {
			t.Fatalf("round %d: %d rows outlived the account", round, left)
		}
	}
	if w.balance(keeper) != 100 {
		t.Fatal("the deletion touched another account")
	}
	w.audit()
}

// B-BR-COIN-14: not even a mistaken statement changes the ledger.
func TestLedgerRefusesChanges(t *testing.T) {
	w := newWorld(t)
	p := w.rich()
	for _, statement := range []string{
		`UPDATE coin_ledger SET coins=1`, `UPDATE coin_ledger SET coins=1 WHERE false`, `DELETE FROM coin_ledger`, `TRUNCATE coin_ledger`,
	} {
		var failure *pgconn.PgError
		if _, err := w.pool.Exec(t.Context(), statement); !errors.As(err, &failure) || failure.Code != "55000" {
			t.Errorf("%s: %v", statement, err)
		}
	}
	if _, err := w.pool.Exec(t.Context(), `UPDATE coin_accounts SET balance=-1 WHERE account_id=$1`, p.AccountID); err == nil {
		t.Error("negative balance accepted")
	}
	w.audit()
}

func TestPagesFollowTheirCursor(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	p := w.rich()
	if _, err := w.service.Redeem(ctx, p, newID(t), domain.OfferWeek); err != nil {
		t.Fatal(err)
	}
	var kinds string
	before, balance := int64(0), 0
	for {
		page, err := w.service.Ledger(ctx, p, before, 4)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, entry := range page {
			kinds += entry.Kind[:1]
			balance += entry.Coins
			before = entry.Sequence
		}
	}
	if kinds != "REEEEE" || balance != 0 {
		t.Fatalf("ledger pages: %s, sum %d", kinds, balance)
	}
	seen, cursor := map[string]bool{}, app.VisitCursor{}
	for {
		page, err := w.service.Visits(ctx, p, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, visit := range page {
			if seen[visit.ID] || (!cursor.At.IsZero() && visit.ReceivedAt.After(cursor.At)) {
				t.Fatalf("page repeated or disordered: %+v", visit)
			}
			seen[visit.ID] = true
			cursor = app.VisitCursor{At: visit.ReceivedAt, ID: visit.ID}
		}
	}
	if len(seen) != 5 {
		t.Fatalf("%d visits read", len(seen))
	}
}
