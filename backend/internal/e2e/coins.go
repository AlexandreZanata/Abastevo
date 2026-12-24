package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// CoinsPast gives a joined account thirty days of age and credited visits of
// 20 coins on different days of the last weeks, the last one eleven days ago.
// A run cannot wait two weeks for them.
func (o Operator) CoinsPast(ctx context.Context, account string, visits int) error {
	return pgx.BeginFunc(ctx, o.Pool, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		batch.Queue(`UPDATE accounts SET created_at = now() - interval '30 days' WHERE id = $1`, account)
		batch.Queue(`INSERT INTO coin_visits (id, account_id, received_at, coin_day, coin_week, presence, external_camera, state, coins,
				review_deadline, settle_after, settled_at, release_at, closed_at)
			SELECT gen_random_uuid(), $1, at, day, day - (extract(isodow FROM day)::int - 1), 'NEAR', false, 'CREDITED', 20,
				at, at, at, at + interval '48 hours', at + interval '48 hours'
			FROM (SELECT at, (at AT TIME ZONE 'America/Sao_Paulo')::date AS day
				FROM (SELECT now() - (10 + n) * interval '1 day' AS at FROM generate_series(1, $2::int) n) t) v`, account, visits)
		batch.Queue(`INSERT INTO coin_ledger (account_id, sequence, kind, coins, balance_after, visit_id, created_at)
			SELECT account_id, n, 'EARN', 20, 20 * n, id, closed_at
			FROM (SELECT *, row_number() OVER (ORDER BY received_at) AS n FROM coin_visits WHERE account_id = $1) v`, account)
		batch.Queue(`UPDATE coin_accounts SET balance = 20 * $2::int WHERE account_id = $1`, account, visits)
		return tx.SendBatch(ctx, batch).Close()
	})
}

// coinsClock moves one deadline of the account's waiting visits to now and
// asks the worker for a pass. Wait for its result with holds and not with the
// wallet: a wallet read locks the account, and a pass skips a locked account
// until the next minute.
func (o Operator) coinsClock(t T, account, change string) {
	t.Helper()
	if _, err := o.Pool.Exec(t.Context(), "UPDATE coin_visits SET "+change+" WHERE account_id = $1 AND closed_at IS NULL", account); err != nil {
		t.Fatalf("move the clock: %v", err)
	}
	if err := o.RunJob(t.Context(), "coins-sweep"); err != nil {
		t.Fatalf("queue the coins pass: %v", err)
	}
}

// holds waits until the worker made a condition true. The device cannot ask
// instead: every signed request takes a nonce from its hourly quota.
func (o Operator) holds(t T, what, condition string, args ...any) {
	t.Helper()
	Eventually(t, 30*time.Second, what, func() bool {
		var done bool
		if err := o.Pool.QueryRow(t.Context(), "SELECT EXISTS (SELECT 1 FROM "+condition+")", args...).Scan(&done); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		return done
	})
}

// board is a synthetic photo, different in every run.
func board(t T) []byte {
	t.Helper()
	noise := randomBytes(t, 64)
	picture := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			picture.Set(x, y, color.Gray{Y: noise[y/8*8+x/8]})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, picture, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode the photo: %v", err)
	}
	return out.Bytes()
}

// photograph sends one photographed price like the app: the receipt with the
// place of the phone, the private upload and the price. It returns the
// receipt's answer.
func (m *Member) photograph(station string, latitude, longitude float64, product string, milli int) Answer {
	m.t.Helper()
	keyed := func(path, key string, body Body) Answer {
		request := m.Device.Signed(http.MethodPost, path, body)
		request.Header.Set("Idempotency-Key", key)
		return m.Send(request)
	}
	capture := NewID(m.t)
	receipt := keyed("/v1/photo-captures", capture, Body{"client_capture_id": capture, "station_id": station, "location": Body{
		"verdict": "VERIFIED", "permission_granted": true, "has_fix": true, "source_info_present": true, "simulated": false, "manual": false,
		"accuracy_m": 12, "clock_skew_s": 0, "captured_at": time.Now().Add(-2 * time.Second).UTC().Format(time.RFC3339), "lat": latitude, "lon": longitude,
	}}).Want(http.StatusCreated)

	photo, takenAt := board(m.t), time.Now().UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano)
	sum := sha256.Sum256(photo)
	intent := Body{"client_submission_id": NewID(m.t), "content_type": "image/jpeg", "size_bytes": len(photo), "sha256": hex.EncodeToString(sum[:]),
		"photo_capture_id": receipt.Text("capture_id"), "station_id": station, "captured_at": takenAt}
	m.target.Operator.holds(m.t, "photos need the storage and a healthy evidence sweep", "evidence_sweep_observation WHERE healthy AND finished_at IS NOT NULL")
	upload := m.Device.SignedPost("/v1/uploads", intent).Want(http.StatusCreated)
	target, err := url.Parse(upload.Text("url"))
	if err != nil {
		m.t.Fatalf("upload address: %v", err)
	}
	send := m.Request(http.MethodPut, target.RequestURI(), photo)
	send.Header.Set("Content-Type", "image/jpeg")
	m.Send(send).Want(http.StatusNoContent)
	path := "/v1/uploads/" + upload.Text("upload_id")
	m.Device.SignedPost(path+"/complete", Body{}).Want(http.StatusAccepted)
	m.target.Operator.holds(m.t, "the photo was not verified", "evidence_sessions WHERE id = $1 AND status = 'READY'", upload.Text("upload_id"))
	ready := m.Send(m.Device.Signed(http.MethodGet, path, nil)).Want(http.StatusOK)
	key := NewID(m.t)
	keyed("/v1/observations", key, Body{"client_submission_id": key, "station_id": station, "fuel_product": product,
		"price": Body{"amount_milli_brl": milli, "currency": "BRL", "unit": "L"}, "condition": Body{"kind": "STANDARD"},
		"evidence_id": ready.Text("evidence_id"), "photo_capture_id": receipt.Text("capture_id"), "claimed_captured_at": takenAt,
	}).Want(http.StatusCreated)
	return receipt
}

// abastevoCoins is a driver who joins the program, photographs the board of a
// station without a recent price and exchanges the coins for Premium
// (BUC-COIN-01, BUC-COIN-02, BUC-COIN-04).
func abastevoCoins(t T, target *Target) {
	m, installation := NewMember(t, target), NewID(t)
	const join, redeem = "/v1/coins/join", "/v1/coins/redeem"
	wallet := func() Answer {
		t.Helper()
		return m.Post("/v1/coins/wallet", m.Session()).Want(http.StatusOK)
	}
	terms := wallet().Is("enabled", true, "membership.joined", false, "balance", 0, "offers.0.reason", "first-exchange", "visits", []any{}).Text("current_terms_version")
	accept := Body{"installation_id": installation, "terms_version": terms}
	m.Post(join, m.Session().With(accept)).Refused(http.StatusUnauthorized, "coins.auth-required")
	m.Signed(join, accept.With(Body{"terms_version": "coins-terms-v0"})).Refused(http.StatusConflict, "coins.terms-outdated")
	m.Signed("/v1/coins/settings", Body{"show_guardian": true}).Refused(http.StatusConflict, "coins.not-joined")
	m.Signed(join, accept).Want(http.StatusOK).Is("joined", true, "terms_version", terms, "show_guardian", false)

	// The phone already belongs to the first account.
	second := NewMember(t, target)
	second.Signed(join, accept).Refused(http.StatusConflict, "coins.device-in-use")

	if err := target.Operator.CoinsPast(t.Context(), m.ID, 4); err != nil {
		t.Fatalf("earlier visits: %v", err)
	}
	exchange := Body{"operation_id": NewID(t), "offer": "premium-7d"}
	m.Signed(redeem, exchange).Refused(http.StatusConflict, "coins.first-exchange")

	// Station 5 stands at -15.56. The phone is about 60 m away.
	receipt := m.photograph(stationID(5), -15.5605, -56.1002, "GASOLINE_REGULAR", 6190)
	if text := string(receipt.Raw); strings.Contains(text, "NEAR") || strings.Contains(text, "presence") {
		t.Errorf("the receipt shows the band: %s", text)
	}
	Eventually(t, 30*time.Second, "the validated price made no visit", func() bool { return wallet().Size("visits") == 5 })
	wallet().Is("visits.0.state", "OPEN", "visits.0.station_id", stationID(5), "visits.0.coins", 0, "balance", 80)
	target.Operator.coinsClock(t, m.ID, "settle_after = now()")
	target.Operator.holds(t, "the visit did not settle", "coin_visits WHERE account_id = $1 AND state = 'PENDING'", m.ID)
	wallet().Is("visits.0.state", "PENDING", "visits.0.coins", 20, "visits.0.in_review", true, "balance", 80, "pending_coins", 20,
		"limits.day_visits", 1, "limits.day_visits_left", 2, "limits.week_coins_left", 80)

	// Nobody reviews in the 22 hours of the photo and two days pass: a new member
	// still gets paid.
	target.Operator.coinsClock(t, m.ID, "received_at = now() - interval '22 hours', review_deadline = now(), release_at = now()")
	target.Operator.holds(t, "the coins were not credited", "coin_accounts WHERE account_id = $1 AND balance = 100", m.ID)
	wallet().Is("visits.0.state", "CREDITED", "visits.0.in_review", false, "pending_coins", 0, "first_exchange.ready", true,
		"first_exchange.visits", 5, "offers.0.available", true, "offers.0.reason", "ok")

	m.premium().Is("state", "NONE")
	m.Post(redeem, m.Session().With(exchange)).Refused(http.StatusUnauthorized, "coins.auth-required")
	before := time.Now()
	first := m.Signed(redeem, exchange).Want(http.StatusOK).Is("operation_id", exchange["operation_id"], "balance", 0, "offer.coins", 100)
	m.Signed(redeem, exchange).Want(http.StatusOK).Is("premium_until", first.Text("premium_until"), "balance", 0)
	until := when(t, first.Text("premium_until"))
	if week := 7 * 24 * time.Hour; until.Before(before.Add(week).Truncate(time.Second)) || until.After(time.Now().Add(week)) {
		t.Errorf("the exchange gave Premium until %s, want seven days from %s", until, before)
	}
	m.premium().Is("state", "ACTIVE", "reason", "verified-coins", "tiers.0.tier", "PRO", "tiers.0.source", "coins")
	m.Signed(redeem, exchange.With(Body{"operation_id": NewID(t)})).Refused(http.StatusConflict, "coins.insufficient")

	ledger := m.Post("/v1/coins/ledger", m.Session().With(Body{"limit": 2})).Want(http.StatusOK).
		Is("items.0.kind", "REDEEM", "items.0.coins", -100, "items.0.balance_after", 0, "items.1.kind", "EARN", "items.1.balance_after", 100, "next_before", 5)
	m.Post("/v1/coins/ledger", m.Session().With(Body{"limit": 5, "before": ledger.Number("next_before")})).Want(http.StatusOK).
		Is("items.0.balance_after", 80, "items.3.balance_after", 20, "next_before", nil)

	m.Signed("/v1/coins/leave", Body{}).Want(http.StatusOK).Is("joined", false)
	m.premium().Is("state", "ACTIVE")
	second.Signed(join, accept).Refused(http.StatusConflict, "coins.device-in-use")
	second.Post("/v1/coins/wallet", second.Session()).Want(http.StatusOK).Is("balance", 0, "visits", []any{})
}
