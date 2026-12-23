//go:build integration

package adapters

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Rewarded-ad persistence (B-BR-ADS-02..06, -10) against real PostGIS.

var adPolicy = domain.DefaultAdRewardPolicy()

func adIssue(t *testing.T, store *Store, p app.Principal, now time.Time) app.AdTicketIssue {
	t.Helper()
	issue, err := store.IssueAdTicket(context.Background(), p, newid(t), newid(t), adPolicy, now)
	if err != nil {
		t.Fatal(err)
	}
	return issue
}

func adCredit(t *testing.T, store *Store, ticket, transaction string, now time.Time) string {
	t.Helper()
	outcome, err := store.CreditAdTicket(context.Background(), ticket, domain.AdTransactionDigest(transaction), adPolicy, now)
	if err != nil {
		t.Fatal(err)
	}
	return outcome
}

func adBalance(t *testing.T, pool *pgxpool.Pool, account string) time.Time {
	t.Helper()
	var until time.Time
	err := pool.QueryRow(context.Background(), `SELECT valid_until FROM premium_ad_balances WHERE account_id=$1`, account).Scan(&until)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}
	}
	if err != nil {
		t.Fatal(err)
	}
	return until.UTC()
}

func TestAdTicketCreditUnlocksPremiumOnce(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	p := seedOwner(t, pool)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)

	op := newid(t)
	issue, err := store.IssueAdTicket(ctx, p, op, newid(t), adPolicy, now)
	if err != nil || issue.Replayed || issue.Offer.OpenTickets != 1 || !issue.ExpiresAt.Equal(now.Add(domain.AdTicketLifetime)) {
		t.Fatalf("issue: %+v %v", issue, err)
	}
	replay, err := store.IssueAdTicket(ctx, p, op, newid(t), adPolicy, now)
	if err != nil || !replay.Replayed || replay.TicketID != issue.TicketID {
		t.Fatalf("same operation must return the same ticket: %+v %v", replay, err)
	}
	// Before the callback nothing is granted.
	if snap, err := store.Status(ctx, p); err != nil || snap != nil {
		t.Fatalf("ticket alone granted something: %+v %v", snap, err)
	}
	if outcome := adCredit(t, store, issue.TicketID, "tx-1", now.Add(time.Minute)); outcome != app.AdOutcomeCredited {
		t.Fatalf("credit: %s", outcome)
	}
	want := now.Add(time.Minute).Add(6 * time.Hour)
	if got := adBalance(t, pool, p.AccountID); !got.Equal(want) {
		t.Fatalf("balance %s want %s", got, want)
	}
	// AdMob retries and replays credit nothing more.
	for _, tx := range []string{"tx-1", "tx-1"} {
		if outcome := adCredit(t, store, issue.TicketID, tx, now.Add(2*time.Minute)); outcome != app.AdOutcomeDuplicate {
			t.Fatalf("retry: %s", outcome)
		}
	}
	if outcome := adCredit(t, store, issue.TicketID, "tx-2", now.Add(2*time.Minute)); outcome != app.AdOutcomeTicketUsed {
		t.Fatalf("second transaction on a used ticket: %s", outcome)
	}
	second := adIssue(t, store, p, now.Add(3*time.Minute))
	if outcome := adCredit(t, store, second.TicketID, "tx-1", now.Add(4*time.Minute)); outcome != app.AdOutcomeDuplicate {
		t.Fatalf("a transaction already credited on another ticket: %s", outcome)
	}
	if got := adBalance(t, pool, p.AccountID); !got.Equal(want) {
		t.Fatal("a replay changed the balance")
	}
	// The status read and capability checks see the ads source.
	snap, err := store.Status(ctx, p)
	if err != nil || snap == nil || !snap.AdValidUntil.Equal(want) {
		t.Fatalf("status snapshot: %+v %v", snap, err)
	}
	status := domain.Evaluate(snap, time.Now(), true)
	if status.Reason != "verified-ads" || !slices.Contains(status.Capabilities, "vehicles.multiple") || status.Tiers[0].Source != "ads" {
		t.Fatalf("status: %+v", status)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(tx)
	if err := store.RequireCapability(ctx, tx, p.AccountID, "vehicles.multiple"); err != nil {
		t.Fatalf("ad-earned Premium must unlock vehicles: %v", err)
	}
	if err := store.RequireCapability(ctx, tx, p.AccountID, "contributor.profile"); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("ads must never buy a contributor profile: %v", err)
	}
	rollback(tx) // release the owner row lock before the next read
	// The owner reads the ticket; another owner cannot. The read has the time of
	// the credit, because a later one may be in the next Brasília day.
	offer, err := store.AdOffer(ctx, p, issue.TicketID, adPolicy, now.Add(time.Minute), true)
	if err != nil || offer.Ticket == nil || offer.Ticket.State != "credited" || offer.Ticket.CreditedMinutes != 360 ||
		offer.CreditedToday != 1 || offer.EarnedUntil == nil || !offer.EarnedUntil.Equal(want) {
		t.Fatalf("owner offer: %+v %v", offer, err)
	}
	foreign := seedOwner(t, pool)
	if _, err := store.AdOffer(ctx, foreign, issue.TicketID, adPolicy, now, true); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("foreign ticket read: %v", err)
	}
}

func TestAdTicketsRequireLiveSignedOwner(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	p := seedOwner(t, pool)
	ctx := context.Background()
	now := time.Now().UTC()
	for name, principal := range map[string]app.Principal{
		"foreign signer": {AccountID: p.AccountID, FamilyID: p.FamilyID, ContributorID: newid(t), KeyID: p.KeyID},
		"foreign key":    {AccountID: p.AccountID, FamilyID: p.FamilyID, ContributorID: p.ContributorID, KeyID: newid(t)},
		"foreign family": {AccountID: p.AccountID, FamilyID: newid(t), ContributorID: p.ContributorID, KeyID: p.KeyID},
	} {
		if _, err := store.IssueAdTicket(ctx, principal, newid(t), newid(t), adPolicy, now); !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE account_session_families SET revoked_at=clock_timestamp() WHERE id=$1`, p.FamilyID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.IssueAdTicket(ctx, p, newid(t), newid(t), adPolicy, now); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("revoked session: %v", err)
	}
	if _, err := store.AdOffer(ctx, p, "", adPolicy, now, true); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("revoked session offer: %v", err)
	}
	var tickets int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM premium_ad_tickets`).Scan(&tickets); err != nil || tickets != 0 {
		t.Fatalf("refused requests stored tickets: %d %v", tickets, err)
	}
}

func TestAdLimitsExpiryAndInactiveAccounts(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	p := seedOwner(t, pool)
	ctx := context.Background()
	// 15:00 UTC is noon in Brasília; the day resets at 03:00 UTC.
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)

	// Expired: the ticket is refused and nothing is credited.
	late := adIssue(t, store, p, now.Add(-time.Hour))
	if outcome := adCredit(t, store, late.TicketID, "late", now); outcome != app.AdOutcomeExpired {
		t.Fatalf("expired ticket: %s", outcome)
	}
	if !adBalance(t, pool, p.AccountID).IsZero() {
		t.Fatal("expired ticket credited")
	}
	if outcome := adCredit(t, store, newid(t), "nobody", now); outcome != app.AdOutcomeUnknownTicket {
		t.Fatalf("unknown ticket: %s", outcome)
	}
	// Four credits fill the day; the fifth ticket is refused until midnight.
	for i := range adPolicy.DailyLimit {
		issue := adIssue(t, store, p, now)
		if outcome := adCredit(t, store, issue.TicketID, "day-"+string(rune('a'+i)), now); outcome != app.AdOutcomeCredited {
			t.Fatalf("credit %d: %s", i, outcome)
		}
	}
	if got := adBalance(t, pool, p.AccountID); !got.Equal(now.Add(24 * time.Hour)) {
		t.Fatalf("four ads must earn one day: %s", got)
	}
	_, err := store.IssueAdTicket(ctx, p, newid(t), newid(t), adPolicy, now)
	var refusal *app.AdRefusal
	if !errors.As(err, &refusal) || refusal.Reason != domain.AdDailyLimit || !refusal.RetryAt.Equal(time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("daily limit: %v %+v", err, refusal)
	}
	if !errors.Is(err, domain.ErrQuota) {
		t.Fatal("a refusal must read as a quota error")
	}
	// The next Brasília day admits again, and credits stack after the end.
	tomorrow := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	issue := adIssue(t, store, p, tomorrow)
	if outcome := adCredit(t, store, issue.TicketID, "next-day", tomorrow); outcome != app.AdOutcomeCredited {
		t.Fatalf("next day: %s", outcome)
	}
	if got := adBalance(t, pool, p.AccountID); !got.Equal(now.Add(30 * time.Hour)) {
		t.Fatalf("stacking: %s", got)
	}
	// A suspended account is not credited; its ticket stays open.
	open := adIssue(t, store, p, tomorrow)
	if _, err := pool.Exec(ctx, `UPDATE accounts SET status='suspended' WHERE id=$1`, p.AccountID); err != nil {
		t.Fatal(err)
	}
	if outcome := adCredit(t, store, open.TicketID, "suspended", tomorrow); outcome != app.AdOutcomeAccountInactive {
		t.Fatalf("suspended: %s", outcome)
	}
	if got := adBalance(t, pool, p.AccountID); !got.Equal(now.Add(30 * time.Hour)) {
		t.Fatal("suspended account credited")
	}
}

func TestAdBankClampAndPruning(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	p := seedOwner(t, pool)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)
	// A ticket issued while there is room is cut to the bank on credit.
	issuedAt := now.Add(-5 * time.Hour)
	ticket := adIssue(t, store, p, issuedAt)
	nearFull := now.Add(7*24*time.Hour - 2*time.Hour)
	if _, err := pool.Exec(ctx, `INSERT INTO premium_ad_balances(account_id,valid_until,updated_at) VALUES($1,$2,$3)`, p.AccountID, nearFull, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.IssueAdTicket(ctx, p, newid(t), newid(t), adPolicy, now); !errors.Is(err, domain.ErrQuota) {
		t.Fatalf("bank cannot fit a full reward: %v", err)
	}
	creditAt := issuedAt.Add(time.Minute)
	limit := creditAt.Add(7 * 24 * time.Hour)
	if _, err := pool.Exec(ctx, `UPDATE premium_ad_balances SET valid_until=$2 WHERE account_id=$1`, p.AccountID, limit.Add(-90*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if outcome := adCredit(t, store, ticket.TicketID, "clamp", creditAt); outcome != app.AdOutcomeCredited {
		t.Fatalf("credit: %s", outcome)
	}
	var minutes int
	if err := pool.QueryRow(ctx, `SELECT credited_minutes FROM premium_ad_tickets WHERE id=$1`, ticket.TicketID).Scan(&minutes); err != nil {
		t.Fatal(err)
	}
	if got := adBalance(t, pool, p.AccountID); !got.Equal(limit) || minutes != 90 {
		t.Fatalf("clamp: balance %s want %s minutes %d", got, limit, minutes)
	}
	// Tickets older than 30 days go when the owner asks for a new one.
	old := now.Add(-31 * 24 * time.Hour)
	if _, err := pool.Exec(ctx, `UPDATE premium_ad_tickets SET issued_at=$2, expires_at=$3 WHERE id=$1`, ticket.TicketID, old, old.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE premium_ad_balances SET valid_until=$2 WHERE account_id=$1`, p.AccountID, now); err != nil {
		t.Fatal(err)
	}
	adIssue(t, store, p, now)
	var kept int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM premium_ad_tickets WHERE id=$1`, ticket.TicketID).Scan(&kept); err != nil || kept != 0 {
		t.Fatalf("old ticket kept: %d %v", kept, err)
	}
}

func TestAccountDeletionErasesAdRewards(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	p := seedOwner(t, pool)
	other := seedOwner(t, pool)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, owner := range []app.Principal{p, other} {
		issue := adIssue(t, store, owner, now)
		if outcome := adCredit(t, store, issue.TicketID, "erase-"+owner.AccountID, now); outcome != app.AdOutcomeCredited {
			t.Fatal(outcome)
		}
		adIssue(t, store, owner, now)
	}
	if _, err := pool.Exec(ctx, `UPDATE accounts SET status='deleted' WHERE id=$1`, p.AccountID); err != nil {
		t.Fatal(err)
	}
	var tickets, balances int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM premium_ad_tickets WHERE account_id=$1),
		(SELECT count(*) FROM premium_ad_balances WHERE account_id=$1)`, p.AccountID).Scan(&tickets, &balances); err != nil {
		t.Fatal(err)
	}
	if tickets != 0 || balances != 0 {
		t.Fatalf("deletion kept ad rewards: %d tickets %d balances", tickets, balances)
	}
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM premium_ad_tickets WHERE account_id=$1),
		(SELECT count(*) FROM premium_ad_balances WHERE account_id=$1)`, other.AccountID).Scan(&tickets, &balances); err != nil {
		t.Fatal(err)
	}
	if tickets != 2 || balances != 1 {
		t.Fatalf("deletion touched another account: %d %d", tickets, balances)
	}
}

// Concurrent callbacks and requests for one account are serialized by its row
// lock, so the daily limit, the open-ticket limit and single credit hold.
func TestAdConcurrencyKeepsEveryLimit(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	p := seedOwner(t, pool)
	ctx := context.Background()
	now := time.Now().UTC()
	// Seed eight open tickets directly; only four may ever be credited today.
	var tickets []string
	for range 8 {
		id := newid(t)
		if _, err := pool.Exec(ctx, `INSERT INTO premium_ad_tickets(id,account_id,operation_id,issued_at,expires_at,state)
			VALUES($1,$2,$3,$4,$5,'open')`, id, p.AccountID, newid(t), now, now.Add(domain.AdTicketLifetime)); err != nil {
			t.Fatal(err)
		}
		tickets = append(tickets, id)
	}
	var wg sync.WaitGroup
	outcomes := make(chan string, len(tickets)*3)
	errs := make(chan error, len(tickets)*3)
	for i, ticket := range tickets {
		// Each ticket gets its own transaction, retried twice concurrently.
		for range 3 {
			wg.Add(1)
			go func(ticket, tx string) {
				defer wg.Done()
				outcome, err := store.CreditAdTicket(ctx, ticket, domain.AdTransactionDigest(tx), adPolicy, now)
				if err != nil {
					errs <- err
					return
				}
				outcomes <- outcome
			}(ticket, "concurrent-"+string(rune('a'+i)))
		}
	}
	wg.Wait()
	close(outcomes)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent credit failed: %v", err)
	}
	counts := map[string]int{}
	for outcome := range outcomes {
		counts[outcome]++
	}
	if counts[app.AdOutcomeCredited] != adPolicy.DailyLimit || counts[string(domain.AdDailyLimit)] != len(tickets)-adPolicy.DailyLimit ||
		counts[app.AdOutcomeDuplicate] != 2*len(tickets) {
		t.Fatalf("outcomes: %v", counts)
	}
	if got := adBalance(t, pool, p.AccountID); !got.Equal(now.Add(24 * time.Hour).Truncate(time.Microsecond)) {
		t.Fatalf("balance after concurrent credits: %s", got)
	}

	// Concurrent ticket requests of a fresh owner never exceed the open limit.
	q := seedOwner(t, pool)
	var issued sync.Map
	var refused sync.Map
	for i := range 10 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			issue, err := store.IssueAdTicket(ctx, q, newid(t), newid(t), adPolicy, now)
			if err == nil {
				issued.Store(issue.TicketID, true)
				return
			}
			if !errors.Is(err, domain.ErrQuota) {
				t.Errorf("issue %d: %v", i, err)
			}
			refused.Store(i, true)
		}(i)
	}
	wg.Wait()
	n := 0
	issued.Range(func(any, any) bool { n++; return true })
	if n != domain.AdMaxOpenTickets {
		t.Fatalf("open tickets issued concurrently: %d", n)
	}
}

// The signature adapter has separate tests. Here the supplied callbacks are already verified.
type verifiedUnitCallback struct{ ticket string }

func (v verifiedUnitCallback) Verify(_ context.Context, unit string) (app.AdCallback, error) {
	return app.AdCallback{AdUnit: unit, CustomData: v.ticket, TransactionID: "fixture-" + unit}, nil
}

func TestAdPlatformsShareExactlyOneCredit(t *testing.T) {
	pool := freshDB(t)
	store := NewStore(pool)
	p := seedOwner(t, pool)
	now := time.Now().UTC().Truncate(time.Microsecond)
	id := newid(t)
	service := app.AdRewards{
		Store: store, Verifier: verifiedUnitCallback{ticket: id}, Policy: adPolicy,
		AdUnit: "ca-app-pub-1234567890123456/1234567890", IOSAdUnit: "ca-app-pub-1234567890123456/1234567891",
		Clock: func() time.Time { return now }, NewID: func() string { return id },
	}
	issued, err := service.IssueTicket(t.Context(), p, newid(t))
	if err != nil || issued.TicketID != id || issued.Offer.IOSAdUnit != service.IOSAdUnit {
		t.Fatal("failed to issue cross-platform ticket", err)
	}
	if got, err := service.Callback(t.Context(), "0000000000"); err != nil || got != app.AdOutcomeWrongUnit {
		t.Fatal("unconfigured ad unit admitted")
	}
	start := make(chan struct{})
	results := make(chan string, 2)
	for _, unit := range []string{"1234567890", "1234567891"} {
		go func() {
			<-start
			result, err := service.Callback(t.Context(), unit)
			if err != nil {
				t.Error(err)
			}
			results <- result
		}()
	}
	close(start)
	wins := 0
	for range 2 {
		if <-results == app.AdOutcomeCredited {
			wins++
		}
	}
	offer, err := service.Offer(t.Context(), p, id)
	if err != nil || offer.IOSAdUnit != service.IOSAdUnit || wins != 1 || offer.CreditedToday != 1 ||
		offer.OpenTickets != 0 || offer.Ticket == nil || offer.Ticket.State != "credited" ||
		!adBalance(t, pool, p.AccountID).Equal(now.Add(time.Duration(adPolicy.RewardMinutes)*time.Minute)) {
		t.Fatal("two platforms must share one ticket, credit and quota", err)
	}
}
