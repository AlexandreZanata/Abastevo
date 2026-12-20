//go:build integration

package adapters

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	affiliate "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/adapters"
	referral "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/domain"
	"github.com/jackc/pgx/v5"
)

// Exercise the real checkout + billing webhook + affiliate ports, including
// a refund delivered before the related payment and a subsequent renewal.
// Only the Stripe event payloads and their signatures are simulated.
func TestPautaReferralWebhookJourney(t *testing.T) {
	pool := migratedDB(t)
	ctx := t.Context()
	const partner = "30000000-0000-4000-8000-000000000001"
	const buyer = "30000000-0000-4000-8000-000000000002"
	const other = "30000000-0000-4000-8000-000000000003"
	if _, err := pool.Exec(ctx, `INSERT INTO accounts(id,alias,status) VALUES
    ($1,'synthetic-news','active'),($2,'synthetic-redaction','active'),($3,'synthetic-station','active')`, partner, buyer, other); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO pauta_affiliates(code,partner_id,bps,active) VALUES
   ('NEWS-7',$1,1250,true),('RADIO-9',$2,2000,true)`, partner, other); err != nil {
		t.Fatal(err)
	}
	refs := affiliate.Store{Enabled: true, CookieKey: []byte(strings.Repeat("a", 32))}
	cookie, err := refs.IssueCookie("RADIO-9", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cfg := sampleConfig()
	s, err := New(pool, cfg, refs)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Checkout(ctx, buyer, "NOPE", cookie); !errors.Is(err, referral.ErrInvalid) {
		t.Fatal("invalid explicit code bypassed validation")
	}
	link, err := s.Checkout(ctx, buyer, "news-7", cookie)
	if err != nil {
		t.Fatal(err)
	}
	if repeat, err := s.Checkout(ctx, buyer, "NEWS-7", ""); repeat != link || err != nil {
		t.Fatal("retry did not reuse original checkout")
	}
	if _, err = s.Checkout(ctx, buyer, "RADIO-9", cookie); !errors.Is(err, referral.ErrInvalid) {
		t.Fatal("changed pending referral")
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	order := u.Query().Get("client_reference_id")
	verify := func(invoices, gross, reversed, commission int64) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			rows, err := refs.Summary(ctx, tx, "", false)
			if err != nil {
				return err
			}
			if len(rows) != 2 || rows[1].Checkouts != 0 || rows[0].Code != "NEWS-7" || rows[0].Checkouts != 1 || rows[0].ViaCode != 1 || rows[0].ViaCookie != 0 || rows[0].Invoices != invoices || rows[0].Gross != gross || rows[0].Refunded != reversed || rows[0].Commission != commission {
				return errors.New("billing facts and affiliate totals differ")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Unix() - 60
	send := func(id, kind, obj string) {
		t.Helper()
		if status := deliver(s, sampleEvent(id, kind, obj, now), cfg.WebhookSecret, time.Now()); status != 200 {
			t.Fatalf("%s returned HTTP %d", kind, status)
		}
	}
	verify(0, 0, 0, 0)
	send("new", "checkout.session.completed", completion(order))
	send("initial_refund", "charge.refunded", refund("start", 4990))
	send("subscription", "customer.subscription.created", sub("active", false))
	send("invoice", "invoice.paid", invoice("start", now-600, now+5))
	verify(0, 0, 0, 0)
	send("card", "invoice_payment.paid", payment("start"))
	verify(1, 4990, 4990, 0)
	send("renew", "invoice.paid", invoice("renew", now+5, now+3600))
	send("renew_card", "invoice_payment.paid", payment("renew"))
	send("renew_card", "invoice_payment.paid", payment("renew"))
	verify(2, 9980, 4990, 623)
	send("refund", "charge.refunded", refund("renew", 90))
	verify(2, 9980, 5080, 612)
	send("dispute", "charge.dispute.created", dispute("needs_response"))
	verify(2, 9980, 9980, 0)
}
