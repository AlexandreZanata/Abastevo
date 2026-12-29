package stripehook

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// B-BR-FIS-110. A doubtful expiry keeps its link for review and has no value.
func TestDoubtfulExpiryNeverClosesAReservation(t *testing.T) {
	for _, change := range [][2]string{
		{`"status":"expired"`, `"status":"open"`}, {`"status":"expired"`, `"status":"complete"`},
		{`"unpaid"`, `"paid"`}, {`"unpaid"`, `"no_payment_required"`}, {`"mode":"subscription"`, `"mode":"payment"`},
		{"29990", "29991"}, {`"brl"`, `"usd"`}, {"plink_a", "plink_b"}, {"plink_a", "plink_unknown"}, {token, "private-marker"},
		{`"subscription":null`, `"subscription":"sub_one"`}, {`"invoice":null`, `"invoice":"in_one"`},
		{`"invoice":null`, `"payment_intent":"pi_one","invoice":null`}, {"cs_test_two", "cs_live_two"},
		{`"after_expiration":null`, `"after_expiration":{"recovery":{"enabled":true,"url":"https://example.invalid"}}`},
	} {
		var got Observation
		h := example(func(_ context.Context, o Observation) error { got = o; return nil })
		deliver(t, h, request(payload("checkout.session.expired", strings.Replace(expiredCheckout, change[0], change[1], 1)), time.Now()), 200)
		if got.Type == "" || got.Valid || got.PaymentLink == "" || got.Plan != "" || got.Status != "" || got.Amount != 0 || got.ClientReference == "private-marker" {
			t.Errorf("accepted %q", change[1])
		}
	}
	h := example(func(context.Context, Observation) error { t.Error("foreign expiry recorded"); return nil })
	deliver(t, h, request(payload("checkout.session.expired", strings.Replace(expiredCheckout, `fiscal"`, `revendas"`, 1)), time.Now()), 200)
	h.RequireSingleUse = true
	var kept Observation
	h.Sink = func(_ context.Context, o Observation) error { kept = o; return nil }
	deliver(t, h, request(payload("checkout.session.expired", expiredCheckout), time.Now()), 200)
	if kept.Valid {
		t.Error("accepted a link without the single-use policy")
	}
}

// B-BR-FIS-116. A sender that stops after its headers releases the handler,
// and a complete delivery keeps its context after the body deadline.
func TestSlowBodyCannotHoldTheReceiver(t *testing.T) {
	finished := make(chan int, 1)
	h := example(func(ctx context.Context, _ Observation) error {
		select {
		case <-ctx.Done():
			t.Error("the body deadline cancelled a complete delivery")
		case <-time.After(bodyDeadline + 200*time.Millisecond):
		}
		return nil
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &status{ResponseWriter: w}
		h.ServeHTTP(rec, r)
		finished <- rec.code
	}))
	defer server.Close()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	signed := request([]byte("{}"), time.Now()).Header.Get("Stripe-Signature")
	started := time.Now()
	if _, err := conn.Write([]byte("POST / HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 500\r\nStripe-Signature: " + signed + "\r\n\r\n{")); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-finished:
		if code != 400 || time.Since(started) < bodyDeadline/2 {
			t.Fatal("unexpected answer to a stalled body", code)
		}
	case <-time.After(3 * bodyDeadline):
		t.Fatal("a stalled body held the receiver")
	}
	good := request(payload("invoice_payment.paid", payment), time.Now())
	out, err := http.NewRequest("POST", server.URL, good.Body)
	if err != nil {
		t.Fatal(err)
	}
	out.Header = good.Header
	answer, err := server.Client().Do(out)
	if err != nil || answer.StatusCode != 200 {
		t.Fatal("complete delivery refused", err)
	}
	answer.Body.Close()
}

type status struct {
	http.ResponseWriter
	code int
}

func (s *status) WriteHeader(code int)        { s.code = code; s.ResponseWriter.WriteHeader(code) }
func (s *status) Unwrap() http.ResponseWriter { return s.ResponseWriter }
