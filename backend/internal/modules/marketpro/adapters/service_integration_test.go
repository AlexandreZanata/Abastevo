//go:build integration

package adapters

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/stripe/stripe-go/v87"
)

const (
	owner = "f45b0071-688f-48ce-8661-2356d4e09742"
	other = "b7d91d88-58d6-44d7-ac6f-fba354091463"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (rt roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }

func fixture(t *testing.T, cfg Config) *Service {
	t.Helper()
	pool := orgtest.New(t).Admin
	if _, err := pool.Exec(t.Context(), "INSERT INTO accounts(id,alias,status) VALUES ($1,'first','active'),($2,'second','active')", owner, other); err != nil {
		t.Fatal(err)
	}
	return New(pool, cfg)
}

func TestMarketProConcurrentFreeAllowance(t *testing.T) {
	s := fixture(t, Config{})
	ctx := t.Context()
	now := time.Date(2026, 12, 31, 23, 59, 30, 0, time.UTC)
	s.now = func() time.Time { return now }
	success := func() bool { return true }
	query := domain.Query("/compare", []byte("a"))
	if err := s.Analyze(ctx, owner, query, func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if a, err := s.Status(ctx, owner); err != nil || a.FreeUsed != 0 || a.Active {
		t.Fatal(a, err)
	}
	var wg sync.WaitGroup
	var approved atomic.Int32
	for i := range 16 {
		wg.Go(func() {
			err := s.Analyze(ctx, owner, domain.Query("/compare", []byte{byte(i)}), success)
			if err == nil {
				approved.Add(1)
			} else if !errors.Is(err, domain.ErrQuota) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if approved.Load() != 10 {
		t.Fatal(approved.Load())
	}
	if err := s.Analyze(ctx, owner, query, success); !errors.Is(err, domain.ErrQuota) {
		t.Fatal("quota exceeded", err)
	}
	for range 12 {
		wg.Go(func() {
			if err := s.Analyze(ctx, other, query, success); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if a, err := s.Status(ctx, other); err != nil || a.FreeUsed != 1 || a.FreeRemaining != 9 {
		t.Fatal(a, err)
	}
	for range 18 {
		if err := s.Analyze(ctx, other, query, success); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Analyze(ctx, other, query, success); !errors.Is(err, domain.ErrRate) {
		t.Fatal("replay bypassed rate limit")
	}
	now = now.Add(30 * time.Second)
	if a, err := s.Status(ctx, owner); err != nil || a.FreeRemaining != 10 {
		t.Fatal(a, err)
	}
	if err := s.Analyze(ctx, other, query, success); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", other); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM market_pro_usage WHERE account_id=$1", other).Scan(&rows); err != nil || rows != 0 {
		t.Fatal(rows, err)
	}
	if err := s.Analyze(ctx, other, query, success); err == nil {
		t.Fatal("deleted account")
	}
}

func TestMarketProCheckoutLifecycle(t *testing.T) {
	s := fixture(t, sampleConfig())
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	s.now = func() time.Time { return now }
	var mu sync.Mutex
	var reference, form string
	s.stripe.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.Host != "api.stripe.com" || r.Header.Get("Stripe-Version") != stripe.APIVersion {
			t.Error("Stripe endpoint")
		}
		if user, _, ok := r.BasicAuth(); !ok || user != s.cfg.SecretKey {
			t.Error("authentication")
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		var body string
		switch r.URL.Path {
		case "/v1/checkout/sessions":
			mu.Lock()
			defer mu.Unlock()
			if form == "" {
				form = r.Form.Encode()
				reference = r.Form.Get("client_reference_id")
			}
			if form != r.Form.Encode() || r.Header.Get("Idempotency-Key") != reference || !strings.HasPrefix(reference, "market_pro_") || strings.Contains(form, owner) ||
				r.Form.Get("allowed_payment_method_types[0]") != "card" || r.Form.Has("payment_method_types[0]") ||
				r.Form.Get("line_items[0][price]") != s.cfg.PriceID || r.Form.Get("line_items[0][quantity]") != "1" ||
				r.Form.Get("subscription_data[metadata][abastevo_billing_scope]") != scope || r.Form.Get("success_url") != returnURL+"sucesso" {
				t.Error("Checkout retries or identity")
			}
			body = fmt.Sprintf(`{"id":"cs_test_buy","object":"checkout.session","client_reference_id":%q,"status":"open","mode":"subscription","payment_method_types":["card"],"amount_total":4990,"currency":"brl","expires_at":%s,"url":"https://checkout.stripe.com/c/pay/cs_test_buy#hosted",%s}`, reference, r.Form.Get("expires_at"), testScope)
		case "/v1/billing_portal/sessions":
			if r.Form.Get("customer") != "cus_buy" || r.Form.Get("configuration") != "bpc_month" {
				t.Error("customer mismatch")
			}
			body = `{"object":"billing_portal.session","customer":"cus_buy","configuration":"bpc_month","url":"https://billing.stripe.com/p/session/private"}`
		default:
			t.Error("unexpected resource")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			link, err := s.Checkout(ctx, owner)
			if err != nil || !strings.HasPrefix(link, "https://checkout.stripe.com/") {
				t.Error("checkout", err)
			}
		})
	}
	wg.Wait()
	if reference == "" {
		t.Fatal("missing checkout")
	}
	if s.Close(ctx, owner) != domain.ErrConflict {
		t.Fatal("open checkout deletion")
	}
	if _, err := s.pool.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", owner); err == nil {
		t.Fatal("racing deletion")
	}
	check := func(active bool) {
		t.Helper()
		a, err := s.Status(ctx, owner)
		if err != nil || a.Active != active {
			t.Fatal(a, err)
		}
		b, err := s.Status(ctx, other)
		if err != nil || b.Active || b.CanManage {
			t.Fatal("wrong account", b, err)
		}
	}
	send := func(name, kind, obj string, at int64, want int) {
		t.Helper()
		got := deliver(s, sampleEvent(name, kind, obj, at), s.cfg.WebhookSecret, time.Now())
		if got != want {
			t.Errorf("%s: HTTP %d want %d", name, got, want)
		}
	}
	at := now.Unix() - 30
	check(false)
	send("unbound", "checkout.session.completed", strings.Replace(completion(reference), "cs_test_buy", "cs_test_other", 1), at, 409)
	send("cancelled_foreign", "checkout.session.expired", strings.Replace(strings.Replace(completion(reference), "cs_test_buy", "cs_test_other", 1), `"status":"complete"`, `"status":"expired"`, 1), at, 200)
	if s.Close(ctx, owner) != domain.ErrConflict {
		t.Fatal("foreign expiration released checkout")
	}
	send("invoice", "invoice.paid", invoice("start", at, at+86400), at, 200)
	send("contract", "customer.subscription.created", sub("active", false), at, 200)
	send("pay", "invoice_payment.paid", payment("start"), at, 200)
	check(false)
	send("join", "checkout.session.completed", completion(reference), at, 200)
	check(true)
	for range 5 {
		wg.Go(func() { send("join", "checkout.session.completed", completion(reference), at, 200) })
	}
	wg.Wait()
	send("join", "checkout.session.completed", completion(reference), at+1, 409)
	if _, err := s.Checkout(ctx, owner); err != domain.ErrConflict {
		t.Fatal("second subscription", err)
	}
	if _, err := s.Portal(ctx, other); err != domain.ErrConflict {
		t.Fatal("foreign portal")
	}
	s.cfg.Sales = false
	if url, err := s.Portal(ctx, owner); err != nil || !strings.HasPrefix(url, "https://billing.stripe.com/") {
		t.Fatal("portal", err)
	}
	if err := s.Analyze(ctx, owner, domain.Query("compare", []byte{1}), func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if a, err := s.Status(ctx, owner); err != nil || a.FreeUsed != 0 {
		t.Fatal(a, err)
	}
	send("cancel", "customer.subscription.updated", sub("active", true), at+5, 200)
	if err := s.Close(ctx, owner); err != nil {
		t.Fatal(err)
	}
	send("old", "customer.subscription.updated", sub("active", false), at+3, 200)
	if err := s.Close(ctx, owner); err != nil {
		t.Fatal("stale event resumed renewal")
	}
	send("dispute", "charge.dispute.created", strings.Replace(dispute("under_review"), "pi_renew", "pi_start", 1), at+7, 200)
	check(false)
	send("won", "charge.dispute.closed", strings.Replace(dispute("won"), "pi_renew", "pi_start", 1), at+8, 200)
	check(true)
	send("refund", "charge.refunded", refund("start", 4990), at+9, 200)
	check(false)
	send("late", "charge.refunded", refund("start", 1), at+8, 200)
	check(false)
	// Renewal starts after the reversed initial term. Its invoice alone does
	// not grant access. A matching payment restores it until the exclusive end.
	now = time.Unix(at+86400, 0)
	send("renew", "invoice.paid", invoice("renew", at+86400, at+172800), at+9, 200)
	check(false)
	send("renew_payment", "invoice_payment.paid", payment("renew"), at+9, 200)
	check(true)
	send("ended", "customer.subscription.deleted", sub("canceled", false), at+10, 200)
	send("older", "customer.subscription.updated", sub("active", false), at+9, 200)
	check(true)
	now = time.Unix(at+172800, 0)
	check(false)
	if a, err := s.Status(ctx, owner); err != nil || a.State != "cancelled" {
		t.Fatal(a, err)
	}
	if _, err := s.pool.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", owner); err != nil {
		t.Fatal(err)
	}
}

func payment(suffix string) string {
	return fmt.Sprintf(`{"object":"invoice_payment","id":"inpay_%[1]s","invoice":"in_%[1]s","is_default":true,"amount_paid":4990,"currency":"brl","status":"paid","livemode":false,"payment":{"type":"payment_intent","payment_intent":"pi_%[1]s"}}`, suffix)
}

func refund(suffix string, total int) string {
	return fmt.Sprintf(`{"object":"charge","currency":"brl","amount":4990,"livemode":false,"amount_refunded":%d,"payment_intent":"pi_%s"}`, total, suffix)
}

func dispute(state string) string {
	return fmt.Sprintf(`{"object":"dispute","currency":"brl","status":%q,"livemode":false,"payment_intent":"pi_renew"}`, state)
}
