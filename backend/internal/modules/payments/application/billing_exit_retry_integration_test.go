//go:build integration

package application_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	payadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/application"
	paydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

// leavingByCard is a deleted account whose card subscription Stripe still renews.
type leavingByCard struct {
	t       *testing.T
	store   *payadapters.Store
	stripe  *fakeStripeRenewal
	service *app.BillingExitService
	owner   string
	pool    *pgxpool.Pool
}

var leavingChannel = app.BillingExitChannel{
	Provider: paydomain.ProviderStripe, Environment: paydomain.EnvironmentTest, Merchant: switchMerchant,
}

func newLeavingByCard(t *testing.T) *leavingByCard {
	t.Helper()
	pool := freshCheckoutDB(t)
	store := payadapters.NewStore(pool)
	owner := seedCheckoutOwner(t, pool)
	seedCardContract(t, store, owner, "sub_1")
	fencer := &fakeStripeRenewal{fact: app.LifecycleFact{
		AccountID: owner, OfferID: testOffer, Environment: paydomain.EnvironmentTest,
		Merchant: switchMerchant, Provider: paydomain.ProviderStripe,
		RemoteSubscriptionID: "sub_1", RemoteCustomerID: "cus_" + owner,
		ProviderStatus: "active", LastEventAt: time.Now().UTC(),
	}}
	return &leavingByCard{t: t, store: store, stripe: fencer, owner: owner, pool: pool,
		service: newBillingExitService(store, &fakeOwnerProof{reject: map[string]bool{}}, fencer, nil)}
}

func (l *leavingByCard) exec(query string) {
	l.t.Helper()
	if _, err := l.pool.Exec(l.t.Context(), query); err != nil {
		l.t.Fatal(err)
	}
}

// ask records the request of a deletion, with a provider that does not answer.
func (l *leavingByCard) ask() {
	l.t.Helper()
	l.stripe.cancelErr = paydomain.ErrUnavailable
	if err := l.service.RequestAccountExit(l.t.Context(), l.owner); err != nil {
		l.t.Fatal(err)
	}
	l.expect("the first failure", "PENDING", "PENDING")
	l.stripe.cancelErr = nil
}

// later makes the wait of every source end.
func (l *leavingByCard) later() {
	l.t.Helper()
	l.exec(`UPDATE payment_billing_exit_sources SET updated_at = updated_at - interval '13 hours', lease_until = lease_until - interval '13 hours'`)
}

func (l *leavingByCard) drain() {
	l.t.Helper()
	if _, err := l.service.Drain(l.t.Context(), leavingChannel); err != nil {
		l.t.Fatal(err)
	}
}

func (l *leavingByCard) exit() app.BillingExit {
	l.t.Helper()
	exit, found, err := l.store.LatestBillingExit(l.t.Context(), l.owner)
	if err != nil || !found {
		l.t.Fatalf("exit found=%v err=%v", found, err)
	}
	return exit
}

func (l *leavingByCard) expect(when, exitState, sourceState string) {
	l.t.Helper()
	exit := l.exit()
	sources, err := l.store.BillingExitSources(l.t.Context(), exit.ID)
	if err != nil || len(sources) != 1 {
		l.t.Fatalf("%s: sources=%+v err=%v", when, sources, err)
	}
	if exit.State != exitState || sources[0].State != sourceState {
		l.t.Fatalf("%s: exit %s, source %s after %d attempts (%q), want %s and %s", when,
			exit.State, sources[0].State, sources[0].Attempts, sources[0].LastError, exitState, sourceState)
	}
}

// B-BR-PAY-19: a key that the provider refuses is our fault and ends; the person
// must not keep paying because of it.
func TestBillingExitWaitsWhileTheKeyIsRefused(t *testing.T) {
	l := newLeavingByCard(t)
	l.stripe.cancelErr = app.ErrProviderUnauthorized
	if err := l.service.RequestAccountExit(t.Context(), l.owner); err != nil {
		t.Fatal(err)
	}
	l.expect("the key is refused", "PENDING", "PENDING")
	l.stripe.cancelErr = nil
	if exit, err := l.service.Reconcile(t.Context(), l.exit().ID); err != nil || exit.State != "DONE" {
		t.Fatalf("with a new key: %+v, %v", exit, err)
	}
	l.expect("with a new key", "DONE", "DONE")
}

// B-BR-PAY-19: a provider that answers that another call is in the way of this one is
// asked again; one conflict must not leave a subscription running for good.
func TestBillingExitGoesOnAfterAConflictOfTheProvider(t *testing.T) {
	l := newLeavingByCard(t)
	l.stripe.cancelErr = paydomain.ErrConflict
	if err := l.service.RequestAccountExit(t.Context(), l.owner); err != nil {
		t.Fatal(err)
	}
	l.expect("one conflict", "PENDING", "PENDING")
	for range 25 {
		l.later()
		l.drain()
	}
	if l.stripe.cancelCount != 20 {
		t.Fatalf("asked %d times about a conflict that does not end, want 20", l.stripe.cancelCount)
	}
	l.expect("a conflict that does not end", "REVIEW", "REVIEW")

	l = newLeavingByCard(t)
	l.stripe.cancelErr = paydomain.ErrConflict
	if err := l.service.RequestAccountExit(t.Context(), l.owner); err != nil {
		t.Fatal(err)
	}
	l.stripe.cancelErr = nil
	l.later()
	l.drain()
	l.expect("the other call ended", "DONE", "DONE")
}

// busyPixAuto refuses the first calls that end a mandate, as Asaas does while it
// works on another one.
type busyPixAuto struct {
	*fakePixAutoProvider
	conflicts int
}

func (p *busyPixAuto) CancelPixAutoAuthorization(ctx context.Context, id string) error {
	if p.conflicts > 0 {
		p.conflicts--
		return paydomain.ErrConflict
	}
	return p.fakePixAutoProvider.CancelPixAutoAuthorization(ctx, id)
}

func TestBillingExitGoesOnAfterAConflictOfPix(t *testing.T) {
	pool := freshCheckoutDB(t)
	store := payadapters.NewStore(pool)
	owner := seedCheckoutOwner(t, pool)
	provider := newFakePixAutoProvider()
	pixAuto := newPixAutoService(t, store, provider)
	activePixAuto(t, pixAuto, provider, owner)
	pixAuto.Provider = &busyPixAuto{fakePixAutoProvider: provider, conflicts: 1}
	service := newBillingExitService(store, &fakeOwnerProof{reject: map[string]bool{}}, nil, pixAuto)
	if err := service.RequestAccountExit(t.Context(), owner); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PENDING", "DONE"} {
		exit, found, err := store.LatestBillingExit(t.Context(), owner)
		if err != nil || !found || exit.State != want {
			t.Fatalf("exit=%+v found=%v err=%v, want %s", exit, found, err, want)
		}
		if _, err := service.Reconcile(t.Context(), exit.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// B-BR-PAY-19: the attempts have an end, and the end is told: it needs a person.
func TestBillingExitThatNeverWorksIsLeftToAPerson(t *testing.T) {
	l := newLeavingByCard(t)
	l.stripe.cancelErr = paydomain.ErrUnavailable
	if err := l.service.RequestAccountExit(t.Context(), l.owner); err != nil {
		t.Fatal(err)
	}
	l.expect("the first failure", "PENDING", "PENDING")
	for range 25 {
		if _, err := l.service.Reconcile(t.Context(), l.exit().ID); err != nil {
			t.Fatal(err)
		}
	}
	if l.stripe.cancelCount != 20 {
		t.Fatalf("asked the provider %d times, want 20", l.stripe.cancelCount)
	}
	l.expect("after the last attempt", "REVIEW", "REVIEW")
}

// B-BR-PAY-19: what failed is tried again without a person, after its wait, and
// what ended is not asked again.
func TestBillingExitIsTriedAgainAfterItsWait(t *testing.T) {
	l := newLeavingByCard(t)
	l.ask()
	l.drain()
	if l.stripe.cancelCount != 1 {
		t.Fatalf("asked %d times before the wait ended, want 1", l.stripe.cancelCount)
	}
	l.later()
	l.drain()
	l.expect("after the wait", "DONE", "DONE")
	contract, err := l.store.ContractForAccount(t.Context(), l.owner, testOffer)
	if err != nil || !contract.CancelAtPeriodEnd {
		t.Fatalf("contract=%+v err=%v", contract, err)
	}
	l.later()
	l.drain()
	if l.stripe.cancelCount != 2 {
		t.Fatalf("asked %d times, want 2", l.stripe.cancelCount)
	}
}

// B-BR-PAY-19: a process that stops in the middle leaves the source to the next
// one, and on its last attempt to a person.
func TestBillingExitGoesOnAfterAnInterruption(t *testing.T) {
	l := newLeavingByCard(t)
	l.ask()
	l.later()
	l.exec(`UPDATE payment_billing_exit_sources SET state = 'CANCELING', attempts = attempts + 1, lease_until = clock_timestamp() + interval '1 minute'`)
	l.drain()
	if l.stripe.cancelCount != 1 {
		t.Fatal("asked while another process holds the lease")
	}
	l.later()
	l.drain()
	l.expect("after the lease", "DONE", "DONE")

	l.exec(`UPDATE payment_billing_exits SET state = 'PENDING'`)
	l.exec(`UPDATE payment_billing_exit_sources SET state = 'CANCELING', attempts = 20, lease_until = clock_timestamp() - interval '1 second'`)
	l.drain()
	l.expect("stopped in the last attempt", "REVIEW", "REVIEW")
	if exit := l.exit(); exit.LastError != "attempts-spent" {
		t.Fatalf("reason %q", exit.LastError)
	}
}

// B-BR-PAY-19: a process that lost its lease writes nothing, neither while the
// next one asks nor after it ended.
func TestBillingExitDropsALateAnswer(t *testing.T) {
	l := newLeavingByCard(t)
	l.ask()
	sources, err := l.store.BillingExitSources(t.Context(), l.exit().ID)
	if err != nil {
		t.Fatal(err)
	}
	claim := func(source app.BillingExitSource) bool {
		t.Helper()
		claimed, err := l.store.ClaimBillingExitSource(t.Context(), source, time.Now().Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return claimed
	}
	slow := sources[0]
	if !claim(slow) {
		t.Fatal("the first process has no lease")
	}
	slow.Attempts++
	l.later()
	if claim(sources[0]) {
		t.Fatal("an old copy of the source took the lease")
	}
	next := slow
	if !claim(next) {
		t.Fatal("the second process has no lease")
	}
	next.Attempts++
	slow.State, slow.LastError, slow.LastEventAt = "REVIEW", "payments: unavailable", time.Now()
	if err := l.store.ResolveBillingExitSource(t.Context(), slow); !errors.Is(err, paydomain.ErrStale) {
		t.Fatalf("a late answer while the next one asks: %v, want stale", err)
	}
	l.expect("after the late answer", "PENDING", "CANCELING")
	next.State, next.LastEventAt = "DONE", time.Now()
	if err := l.store.ResolveBillingExitSource(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	if err := l.store.ResolveBillingExitSource(t.Context(), slow); !errors.Is(err, paydomain.ErrStale) {
		t.Fatalf("a late answer after the end: %v, want stale", err)
	}
	l.expect("after both", "DONE", "DONE")
}

// B-BR-PAY-19: many workers, and the person at the same moment, ask once.
func TestBillingExitAsksOnceWithManyWorkers(t *testing.T) {
	l := newLeavingByCard(t)
	l.ask()
	l.later()
	id := l.exit().ID
	start, wait := make(chan struct{}), sync.WaitGroup{}
	for i := range 8 {
		wait.Go(func() {
			<-start
			var err error
			if i%2 == 0 {
				_, err = l.service.Drain(t.Context(), leavingChannel)
			} else {
				_, err = l.service.Reconcile(t.Context(), id)
			}
			if err != nil {
				t.Errorf("worker %d: %v", i, err)
			}
		})
	}
	close(start)
	wait.Wait()
	l.expect("eight at once", "DONE", "DONE")
	if l.stripe.cancelCount != 2 {
		t.Fatalf("asked %d times, want one more than the first", l.stripe.cancelCount)
	}
}

// B-BR-PAY-19: a provider that is down spends one attempt in each pass, and the
// one that failed goes behind the others.
func TestBillingExitSparesTheOthersDuringAnOutage(t *testing.T) {
	l := newLeavingByCard(t)
	l.ask()
	l.exec(`INSERT INTO payment_billing_exit_sources (id, exit_id, account_id, source, local_id, remote_id, offer_id, provider, environment, merchant, state, attempts, last_event_at)
		SELECT gen_random_uuid(), exit_id, account_id, source, 'second', 'sub_2', offer_id, provider, environment, merchant, 'PENDING', 1, last_event_at FROM payment_billing_exit_sources`)
	l.later()
	l.stripe.fact = app.LifecycleFact{}
	attempts := `SELECT sum(attempts)::int FROM payment_billing_exit_sources`
	l.drain()
	if got := countRows(t, l.pool, attempts); got != 3 {
		t.Fatalf("attempts after one pass = %d, want 3", got)
	}
	l.drain()
	if got := countRows(t, l.pool, `SELECT count(*)::int FROM payment_billing_exit_sources WHERE attempts = 2`); got != 2 {
		t.Fatalf("%d of 2 sources had a turn", got)
	}
	l.expect2("PENDING")
}

// B-BR-PAY-19: a request ends when all its sources ended, also when the last two
// end at the same moment.
func TestBillingExitEndsWithItsLastSource(t *testing.T) {
	l := newLeavingByCard(t)
	l.ask()
	l.exec(`INSERT INTO payment_billing_exit_sources (id, exit_id, account_id, source, local_id, remote_id, offer_id, provider, environment, merchant, state, attempts, last_event_at)
		SELECT gen_random_uuid(), exit_id, account_id, source, 'second', 'sub_2', offer_id, provider, environment, merchant, 'PENDING', 1, last_event_at FROM payment_billing_exit_sources`)
	for range 10 {
		l.exec(`UPDATE payment_billing_exit_sources SET state = 'PENDING', attempts = 1, lease_until = NULL`)
		l.exec(`UPDATE payment_billing_exits SET state = 'PENDING'`)
		sources, err := l.store.BillingExitSources(t.Context(), l.exit().ID)
		if err != nil || len(sources) != 2 {
			t.Fatalf("sources=%+v err=%v", sources, err)
		}
		start, wait := make(chan struct{}), sync.WaitGroup{}
		for _, source := range sources {
			if claimed, err := l.store.ClaimBillingExitSource(t.Context(), source, time.Now().Add(time.Minute)); err != nil || !claimed {
				t.Fatalf("claimed=%v err=%v", claimed, err)
			}
			source.Attempts++
			source.State, source.LastError, source.LastEventAt = "DONE", "", time.Now()
			wait.Go(func() {
				<-start
				if err := l.store.ResolveBillingExitSource(t.Context(), source); err != nil {
					t.Error(err)
				}
			})
		}
		close(start)
		wait.Wait()
		l.expect2("DONE")
	}
}

func (l *leavingByCard) expect2(exitState string) {
	l.t.Helper()
	if exit := l.exit(); exit.State != exitState {
		l.t.Fatalf("exit with two sources = %+v, want %s", exit, exitState)
	}
}

// B-BR-PAY-19: who left and came back by automatic Pix keeps the new mandate: the
// old request ends only the old one.
func TestBillingExitLeavesANewerPixMandateAlone(t *testing.T) {
	pool := freshCheckoutDB(t)
	store := payadapters.NewStore(pool)
	owner := seedCheckoutOwner(t, pool)
	provider := newFakePixAutoProvider()
	pixAuto := newPixAutoService(t, store, provider)
	old := activePixAuto(t, pixAuto, provider, owner)
	exit, _, _, err := store.CreateBillingExit(t.Context(), owner, "left", app.BillingExitOwnerRequest, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE payment_mandates SET remote_authorization_id = 'auth_newer'`); err != nil {
		t.Fatal(err)
	}
	service := newBillingExitService(store, nil, nil, pixAuto)
	if _, err := service.Drain(t.Context(), app.BillingExitChannel{
		Provider: paydomain.ProviderAsaas, Environment: pixAuto.Config.Environment, Merchant: pixAuto.Config.MerchantID,
	}); err != nil {
		t.Fatal(err)
	}
	if exit, err = store.BillingExit(t.Context(), exit.ID); err != nil || exit.State != "DONE" {
		t.Fatalf("exit=%+v err=%v", exit, err)
	}
	if ended, _ := provider.RetrievePixAutoAuthorization(t.Context(), old.ID); ended.Status != "CANCELLED" {
		t.Fatalf("the old mandate is %s", ended.Status)
	}
	if kept, err := store.MandateForAccount(t.Context(), owner, testOffer); err != nil || kept.Status != "ACTIVE" {
		t.Fatalf("the new mandate = %+v, %v", kept, err)
	}
}
