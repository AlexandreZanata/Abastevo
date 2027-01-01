//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
)

const (
	cardMerchant = "acct_synthetic"
	// longMonth is one day more than any month: what was bought so many days ago has
	// ended, on every day of the year.
	longMonth = 32
)

// cardSubscription is a person who bought one month by card and whose
// subscription Stripe renews: the real verifier reads synthetic invoices.
type cardSubscription struct {
	t        *testing.T
	pool     *pgxpool.Pool
	store    *Store
	service  *app.SettlementService
	owner    string
	order    domain.Order
	mu       sync.Mutex
	invoices map[string]map[string]any
}

func newCardSubscription(t *testing.T, bought time.Time) *cardSubscription {
	t.Helper()
	pool := freshDB(t)
	s := &cardSubscription{t: t, pool: pool, store: NewStore(pool), owner: seedOwner(t, pool), invoices: map[string]map[string]any{}}
	ctx := t.Context()
	catalog, err := domain.NewCatalog("pay-catalog-v1", testOffer())
	if err != nil {
		t.Fatal(err)
	}
	quote, err := catalog.Quote(domain.QuoteRequest{OfferID: testOffer().ID, Channel: domain.ChannelCard}, bought)
	if err != nil {
		t.Fatal(err)
	}
	if s.order, err = domain.NewOrder(testID(t), s.owner, quote, bought); err != nil {
		t.Fatal(err)
	}
	if err := s.order.MarkPending(bought); err != nil {
		t.Fatal(err)
	}
	if err := s.store.CreateOrder(ctx, s.order); err != nil {
		t.Fatal(err)
	}
	if err := s.store.MapCustomer(ctx, CustomerMapping{AccountID: s.owner, Provider: domain.ProviderStripe,
		Environment: domain.EnvironmentTest, Merchant: cardMerchant, RemoteCustomerID: "cus_synthetic"}); err != nil {
		t.Fatal(err)
	}
	claim, err := s.store.ClaimAttempt(ctx, ClaimAttemptInput{AccountID: s.owner, Provider: domain.ProviderStripe,
		Environment: domain.EnvironmentTest, Merchant: cardMerchant, OperationKey: "op-card", Kind: "create_attempt",
		PayloadHash: payloadHash("op-card"), OrderID: s.order.ID, LeaseUntil: time.Now().UTC().Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.MarkDispatched(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE payment_attempts SET created_at = $1, updated_at = $1`, bought); err != nil {
		t.Fatal(err)
	}
	provider := stripeTestProvider(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		invoice, ok := s.invoices[strings.TrimPrefix(r.URL.Path, "/v1/invoices/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(invoice)
	}))
	s.service = &app.SettlementService{Store: s.store, Catalog: catalog, Verifier: SettlementMux{Stripe: provider}}
	return s
}

// paid is what Stripe says about one month: the first one belongs to the
// checkout, the others are renewals that carry the metadata of the checkout.
func (s *cardSubscription) paid(invoiceID, reason string, starts time.Time, change func(map[string]any)) app.InboxRecord {
	s.t.Helper()
	body := stripeInvoice(invoiceID, func(body map[string]any) {
		body["billing_reason"] = reason
		body["status_transitions"] = map[string]any{"paid_at": starts.Add(time.Minute).Unix()}
		details := body["parent"].(map[string]any)["subscription_details"].(map[string]any)
		details["metadata"] = map[string]string{"order_id": s.order.ID, "account_id": s.owner}
		body["lines"].(map[string]any)["data"] = []map[string]any{stripeInvoiceLine(starts.Unix())}
	})
	if change != nil {
		change(body)
	}
	s.mu.Lock()
	s.invoices[invoiceID] = body
	s.mu.Unlock()
	return s.notice("evt_"+invoiceID, invoiceID)
}

func (s *cardSubscription) notice(eventID, invoiceID string) app.InboxRecord {
	s.t.Helper()
	event := app.InboxEvent{Provider: domain.ProviderStripe, Environment: domain.EnvironmentTest, Merchant: cardMerchant,
		EventID: eventID, EventType: "invoice.paid", ResourceType: "invoice", ResourceID: invoiceID, PayloadHash: payloadHash(eventID)}
	if _, err := s.store.RecordInbox(s.t.Context(), event); err != nil {
		s.t.Fatal(err)
	}
	record, err := s.store.Inbox(s.t.Context(), event.Provider, event.Environment, event.Merchant, event.EventID)
	if err != nil {
		s.t.Fatal(err)
	}
	return record
}

func (s *cardSubscription) process(event app.InboxRecord) {
	s.t.Helper()
	if err := s.service.Process(context.WithoutCancel(s.t.Context()), event); err != nil {
		s.t.Fatalf("%s: %v", event.EventID, err)
	}
}

func (s *cardSubscription) expect(when string, granted, excess int) {
	s.t.Helper()
	if g, e := count(s.t, s.pool, "SELECT count(*) FROM payment_grants WHERE state = 'ACTIVE'"),
		count(s.t, s.pool, "SELECT count(*) FROM payment_settlements WHERE outcome = 'EXCESS'"); g != granted || e != excess {
		s.t.Fatalf("%s: %d paid months and %d excess payments, want %d and %d", when, g, e, granted, excess)
	}
}

// B-BR-PAY-14: each month that Stripe charges gives the month that was paid.
func TestCardRenewalGivesTheMonthItPaid(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	bought := now.AddDate(0, 0, -longMonth)
	s := newCardSubscription(t, bought)
	s.process(s.paid("in_first", "subscription_create", bought, nil))
	s.expect("the first month", 1, 0)

	renewed := now.Add(-time.Hour)
	s.process(s.paid("in_second", "subscription_cycle", renewed, nil))
	s.expect("the second month", 2, 0)
	if n := count(t, s.pool, `SELECT count(*) FROM payment_grants WHERE state = 'ACTIVE' AND account_id = $1 AND start_at <= now() AND end_at > now() + interval '27 days'`, s.owner); n != 1 {
		t.Fatal("who paid the second month has no access now")
	}

	// The same notice again, a second notice about the same invoice and a second
	// invoice about the same month give nothing more; the last one is money to return.
	s.process(s.notice("evt_in_second_again", "in_second"))
	s.expect("the same invoice again", 2, 0)
	s.process(s.paid("in_second_twin", "subscription_cycle", renewed, nil))
	s.expect("a second invoice for one month", 2, 1)
}

// B-BR-PAY-14: the notices of one month that arrive together give one month.
func TestCardRenewalGivesOneMonthToManyNotices(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	bought := now.AddDate(0, 0, -longMonth)
	s := newCardSubscription(t, bought)
	s.process(s.paid("in_first", "subscription_create", bought, nil))
	renewed := now.Add(-time.Hour)
	events := []app.InboxRecord{
		s.paid("in_second", "subscription_cycle", renewed, nil), s.paid("in_second_twin", "subscription_cycle", renewed, nil),
		s.notice("evt_again_1", "in_second"), s.notice("evt_again_2", "in_second_twin"),
		s.notice("evt_again_3", "in_second"), s.notice("evt_again_4", "in_second_twin"),
	}
	start, wait := make(chan struct{}), sync.WaitGroup{}
	for _, event := range events {
		wait.Go(func() {
			<-start
			if err := s.service.Process(context.WithoutCancel(t.Context()), event); err != nil {
				t.Errorf("%s: %v", event.EventID, err)
			}
		})
	}
	close(start)
	wait.Wait()
	s.expect("six notices about two invoices of one month", 2, 1)
	if n := count(t, s.pool, `SELECT count(*) FROM payment_inbox WHERE state <> 'PROCESSED'`); n != 0 {
		t.Fatalf("%d notices were not processed", n)
	}
}

// B-BR-PAY-14: a renewal gives only what the first order sold for the same money.
func TestCardRenewalWithAnotherAmountGivesNothing(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	bought := now.AddDate(0, 0, -longMonth)
	s := newCardSubscription(t, bought)
	s.process(s.paid("in_first", "subscription_create", bought, nil))
	dearer := s.paid("in_dearer", "subscription_cycle", now.Add(-time.Hour), func(body map[string]any) {
		body["amount_due"], body["amount_paid"] = 9999, 9999
	})
	if err := s.service.Process(t.Context(), dearer); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("err = %v, want a conflict", err)
	}
	s.expect("another amount", 1, 0)
	if n := count(t, s.pool, `SELECT count(*) FROM payment_inbox WHERE event_id = 'evt_in_dearer' AND state = 'CONFLICT'`); n != 1 {
		t.Fatal("the notice with another amount is not kept as a conflict")
	}
	if n := count(t, s.pool, `SELECT count(*) FROM payment_orders`); n != 1 {
		t.Fatalf("%d orders, want the first one only", n)
	}
}

// B-BR-PAY-14: Stripe counts the months in UTC from the day of the purchase and
// charges about one hour after a month begins. Who pays each of them waits only for
// that charge, also over a short month and with a purchase in the last evening of one.
func TestCardRenewalCoversTheMonthsThatStripeCharged(t *testing.T) {
	const months, charge = 5, time.Hour
	for name, bought := range map[string]time.Time{
		"on the 10th":                     time.Date(2026, 1, 10, 15, 0, 0, 0, time.UTC),
		"on the 29th":                     time.Date(2026, 1, 29, 15, 0, 0, 0, time.UTC),
		"on the 30th":                     time.Date(2026, 1, 30, 15, 0, 0, 0, time.UTC),
		"on the 31st":                     time.Date(2026, 1, 31, 15, 0, 0, 0, time.UTC),
		"on the 31st of a leap year":      time.Date(2024, 1, 31, 15, 0, 0, 0, time.UTC),
		"in the evening of the 30th":      time.Date(2026, 1, 31, 1, 0, 0, 0, time.UTC),
		"in the last hours of January":    time.Date(2026, 2, 1, 1, 0, 0, 0, time.UTC),
		"in the last hours of a February": time.Date(2026, 3, 1, 1, 0, 0, 0, time.UTC),
	} {
		t.Run(name, func(t *testing.T) {
			s := newCardSubscription(t, bought)
			for month := range months {
				starts, reason, paidAt := stripeMonth(bought, month), "subscription_create", bought.Add(time.Minute)
				if month > 0 {
					reason, paidAt = "subscription_cycle", starts.Add(charge)
				}
				s.process(s.paid("in_"+strconv.Itoa(month), reason, starts, func(body map[string]any) {
					body["status_transitions"] = map[string]any{"paid_at": paidAt.Unix()}
					line := stripeInvoiceLine(starts.Unix())
					line["period"].(map[string]any)["end"] = stripeMonth(bought, month+1).Unix()
					body["lines"].(map[string]any)["data"] = []map[string]any{line}
				}))
			}
			s.expect("five months", months, 0)
			rows, err := s.pool.Query(t.Context(), `SELECT start_at, end_at FROM payment_grants ORDER BY start_at`)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var before time.Time
			for month := range months {
				var start, end time.Time
				if !rows.Next() || rows.Scan(&start, &end) != nil {
					t.Fatal(rows.Err())
				}
				if month > 0 && start.Sub(before) > charge {
					t.Errorf("month %d: no access for %s, from %s", month, start.Sub(before), before.UTC().Format(time.RFC3339))
				}
				paid := stripeMonth(bought, month+1)
				if end.Before(paid) || end.After(paid.Add(25*time.Hour)) {
					t.Errorf("month %d: access until %s, and Stripe charged until %s", month, end.UTC().Format(time.RFC3339), paid.Format(time.RFC3339))
				}
				before = end
			}
		})
	}
}

// B-BR-PAY-14: Stripe keeps the price of the purchase, so a renewal is judged by what
// was sold and not by what is for sale now. A first purchase follows the catalog.
func TestCardRenewalKeepsWhatWasSold(t *testing.T) {
	dearer, smaller, other := testOffer(), testOffer(), testOffer()
	dearer.Price = domain.BRL(testOffer().Price.Centavos + 500)
	smaller.Capabilities = smaller.Capabilities[1:]
	other.ID = "premium.other"
	for name, c := range map[string]struct {
		version string
		offer   domain.Offer
	}{
		"a new price":               {"pay-catalog-v1", dearer},
		"a new version":             {"pay-catalog-v2", testOffer()},
		"another set of features":   {"pay-catalog-v2", smaller},
		"the offer is sold no more": {"pay-catalog-v2", other},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Now().UTC().Truncate(time.Second)
			bought := now.AddDate(0, 0, -longMonth)
			s := newCardSubscription(t, bought)
			first := s.paid("in_first", "subscription_create", bought, nil)
			sold := s.service.Catalog
			catalog, err := domain.NewCatalog(c.version, c.offer)
			if err != nil {
				t.Fatal(err)
			}
			s.service.Catalog = catalog
			if err := s.service.Process(t.Context(), first); !errors.Is(err, domain.ErrConflict) {
				t.Fatalf("a purchase that the catalog does not know: %v", err)
			}
			s.expect("a purchase that the catalog does not know", 0, 0)

			s.service.Catalog = sold
			s.process(s.notice("evt_first_again", "in_first"))
			s.service.Catalog = catalog
			s.process(s.paid("in_second", "subscription_cycle", now.Add(-time.Hour), nil))
			s.expect("the month after the change", 2, 0)
			if n := count(t, s.pool, `SELECT count(*) FROM payment_grants WHERE paid_centavos = $1 AND capabilities = $2`,
				testOffer().Price.Centavos, testOffer().Capabilities); n != 2 {
				t.Fatalf("%d months with the price and the features of the purchase, want 2", n)
			}
		})
	}
}
