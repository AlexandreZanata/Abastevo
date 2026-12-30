//go:build integration

package adapters

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/domain"
	"github.com/stripe/stripe-go/v87"
)

func TestMarketProRetry(t *testing.T) {
	s := fixture(t, sampleConfig())
	t.Run("reservation", func(t *testing.T) { checkReservationRetry(t, s) })
	t.Run("signed event", func(t *testing.T) { checkDeliveryRetry(t, s) })
}

func checkReservationRetry(t *testing.T, s *Service) {
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	s.now = func() time.Time { return now }
	const old = "4db94e95-594a-43fc-86d4-10c14b9d13c9"
	if _, err := s.pool.Exec(ctx, `INSERT INTO market_pro_orders(id,account_id,live,price,reserved_at)
 VALUES($1,$2,false,$3,$4)`, old, owner, s.cfg.PriceID, now.Add(-29*time.Minute)); err != nil {
		t.Fatal(err)
	}
	// The first request starts just before the cutoff. Its HTTP response
	// arrives after the replacement wins the database lock.
	first := make(chan struct{})
	release := make(chan struct{})
	var original sync.Once
	var mu sync.Mutex
	var key, form string
	var issued time.Time
	s.stripe.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		id := r.Header.Get("Idempotency-Key")
		if id == "" || id != r.Form.Get("client_reference_id") {
			return nil, fmt.Errorf("missing Stripe reference")
		}
		session := "cs_test_resumed"
		if id == scope+"_"+old {
			waiting := false
			original.Do(func() { waiting = true; close(first) })
			if !waiting {
				return nil, fmt.Errorf("stale reference reused")
			}
			<-release
			session = "cs_test_late"
		} else {
			mu.Lock()
			defer mu.Unlock()
			if key == "" {
				key = id
				form = r.Form.Encode()
			}
			if form != r.Form.Encode() || key != id {
				t.Error("rotated a live session")
			}
		}
		body := fmt.Sprintf(`{"id":%q,"object":"checkout.session","client_reference_id":%q,"status":"open","mode":"subscription","payment_method_types":["card"],"amount_total":4990,"currency":"brl","expires_at":%s,"url":"https://checkout.stripe.com/c/pay/%s#hosted",%s}`, session, id, r.Form.Get("expires_at"), session, testScope)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	now = now.Add(-time.Second)
	late := make(chan error, 1)
	go func() {
		link, err := s.Checkout(ctx, owner)
		if link != "" {
			t.Error("late link exposed")
		}
		late <- err
	}()
	select {
	case <-first:
	case err := <-late:
		t.Fatal("rotated before cutoff", err)
	}
	now = now.Add(time.Second)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if link, err := s.Checkout(ctx, owner); err != nil || link == "" {
				t.Errorf("stale reservation was not replaced: %v", err)
			}
		})
	}
	wg.Wait()
	close(release)
	if err := <-late; err != domain.ErrConflict {
		t.Fatal("late provider response bound stale order", err)
	}
	var archived, current int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE archived), count(*) FILTER(WHERE NOT archived AND session_digest IS NOT NULL)
 FROM market_pro_orders WHERE account_id=$1`, owner).Scan(&archived, &current); err != nil || archived != 1 || current != 1 {
		t.Fatalf("concurrent replacement: archived=%d current=%d error=%v", archived, current, err)
	}
	if err := s.pool.QueryRow(ctx, "SELECT reserved_at FROM market_pro_orders WHERE account_id=$1 AND NOT archived", owner).Scan(&issued); err != nil {
		t.Fatal(err)
	}
	// Even with less than 30 minutes left, an issued session always reuses its
	// original request. At expiry, only a signed event can release that order.
	now = issued.Add(45 * time.Minute)
	if _, err := s.Checkout(ctx, owner); err != nil {
		t.Fatal(err)
	}
	now = issued.Add(time.Hour)
	if _, err := s.Checkout(ctx, owner); err != domain.ErrConflict {
		t.Fatal("expired locally without signed evidence", err)
	}
}

func checkDeliveryRetry(t *testing.T, s *Service) {
	ctx := t.Context()
	now := time.Now()
	body := func(count int) []byte {
		return []byte(fmt.Sprintf(`{"object":"event","type":"charge.refunded","id":"evt_repeat","created":%d,"api_version":%q,"livemode":false,"pending_webhooks":%d,"data":{"object":%s,"large":9007199254740993,"nested":{"pending_webhooks":4},"items":[1,2]}}`, now.Unix(), stripe.APIVersion, count, refund("retry", 4990)))
	}
	post := func(b []byte, want int) {
		t.Helper()
		if got := deliver(s, b, s.cfg.WebhookSecret, now); got != want {
			t.Errorf("delivery returned HTTP %d, want %d", got, want)
		}
	}
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() { post(body(i), 200) })
	}
	wg.Wait()
	post(bytes.Replace(body(3), []byte(`"pending_webhooks":3,`), nil, 1), 200)
	post(bytes.Replace(body(3), []byte(`"object":"event","type":"charge.refunded"`), []byte(` "type": "charge.refunded", "object":"ev\u0065nt"`), 1), 200)
	for _, pair := range [][2]string{
		{"9007199254740993", "9007199254740992"},
		{`"nested":{"pending_webhooks":4}`, `"nested":{"pending_webhooks":7}`},
		{`"items":[1,2]`, `"items":[2,1]`},
		{`"amount_refunded":4990`, `"amount_refunded":1`},
	} {
		post(bytes.Replace(body(3), []byte(pair[0]), []byte(pair[1]), 1), 409)
	}
	var receipts int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM market_pro_events WHERE event_digest=$1", s.digest("evt_repeat")).Scan(&receipts); err != nil || receipts != 1 {
		t.Fatal("wrong receipt count", receipts, err)
	}
	legacy := sampleEvent("legacy", "charge.refunded", refund("legacy", 4990), now.Unix())
	original := sha256.Sum256(legacy)
	if _, err := s.pool.Exec(ctx, "INSERT INTO market_pro_events(event_digest,payload_digest) VALUES($1,$2)", s.digest("evt_legacy"), original[:]); err != nil {
		t.Fatal(err)
	}
	post(legacy, 200)
	post(bytes.Replace(legacy, []byte(`"amount_refunded":4990`), []byte(`"amount_refunded":200`), 1), 409)
}
