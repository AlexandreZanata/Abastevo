package e2e

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// premium reads what the account may use now.
func (a *Account) premium() Answer {
	a.t.Helper()
	return a.Post("/v1/premium/status", a.Session()).Want(http.StatusOK)
}

// adCallback is the message that AdMob sends after a watched ad, signed over
// the query exactly as it travels.
func (p *Provider) adCallback(t T, ticket, transaction string) string {
	t.Helper()
	_, unit, _ := strings.Cut(AdUnit, "/")
	content := "ad_network=1&ad_unit=" + unit + "&custom_data=" + ticket + "&reward_amount=1&reward_item=premium&timestamp=" +
		strconv.FormatInt(time.Now().UnixMilli(), 10) + "&transaction_id=" + transaction
	sum := sha256.Sum256([]byte(content))
	signature, err := ecdsa.SignASN1(rand.Reader, p.adKey, sum[:])
	if err != nil {
		t.Fatalf("ad callback: %v", err)
	}
	return "/v1/premium/ad-rewards/verify?" + content + "&signature=" + base64.RawURLEncoding.EncodeToString(signature) + "&key_id=" + strconv.Itoa(adKeyID)
}

// rewardedAds earns Premium hours by watching ads, up to the limit of the day.
func rewardedAds(t T, target *Target) {
	m, admob, provider := NewMember(t, target), NewClient(t, target), target.Stack.Provider
	const issue, offer = "/v1/premium/ad-rewards/tickets", "/v1/premium/ad-rewards/offer"
	m.premium().Is("state", "NONE", "capabilities", []any{}, "tiers", []any{})
	m.Post(offer, m.Session()).Want(http.StatusOK).Is("enabled", true, "minutes_per_ad", 360, "daily_limit", 4, "credited_today", 0, "can_request", true, "earned_until", nil)
	m.Post(issue, m.Session().With(Body{"operation_id": NewID(t)})).Refused(http.StatusUnauthorized, "subscription.auth-required")

	operation := Body{"operation_id": NewID(t)}
	ticket := m.Signed(issue, operation).Want(http.StatusOK).Is("offer.open_tickets", 1).Text("ticket_id")
	m.Signed(issue, operation).Want(http.StatusOK).Is("ticket_id", ticket, "offer.open_tickets", 1)
	first := hex.EncodeToString(randomBytes(t, 16))
	callback := provider.adCallback(t, ticket, first)

	// Neither a changed query nor the word of the app earns anything.
	admob.Get(strings.Replace(callback, "reward_amount=1", "reward_amount=9", 1)).Refused(http.StatusBadRequest, "subscription.invalid")
	admob.Get(provider.adCallback(t, NewID(t), hex.EncodeToString(randomBytes(t, 16)))).Want(http.StatusOK).Is("outcome", "unknown-ticket")
	m.premium().Is("state", "NONE", "capabilities", []any{})

	before := time.Now()
	admob.Get(callback).Want(http.StatusOK).Is("outcome", "credited")
	status := m.premium().Is("state", "ACTIVE", "reason", "verified-ads", "tiers.0.tier", "PRO", "tiers.0.source", "ads")
	until := when(t, status.Text("valid_until"))
	if until.Before(before.Add(6*time.Hour)) || until.After(time.Now().Add(6*time.Hour)) {
		t.Errorf("one ad gave Premium until %s, want six hours from %s", until, before)
	}
	m.Post(offer, m.Session().With(Body{"ticket_id": ticket})).Want(http.StatusOK).Is("credited_today", 1, "ticket.state", "credited", "ticket.credited_minutes", 360)

	// The same ad again adds no time, nor does a second ad on the same ticket.
	admob.Get(callback).Want(http.StatusOK).Is("outcome", "duplicate")
	admob.Get(provider.adCallback(t, ticket, hex.EncodeToString(randomBytes(t, 16)))).Want(http.StatusOK).Is("outcome", "ticket-used")
	m.premium().Is("valid_until", status.Text("valid_until"))

	other := NewAccount(t, target, "")
	other.Post(offer, other.Session().With(Body{"ticket_id": ticket})).Refused(http.StatusNotFound, "subscription.not-found")
	other.premium().Is("state", "NONE", "capabilities", []any{})

	for range 3 {
		next := m.Signed(issue, Body{"operation_id": NewID(t)}).Want(http.StatusOK).Text("ticket_id")
		admob.Get(provider.adCallback(t, next, hex.EncodeToString(randomBytes(t, 16)))).Want(http.StatusOK).Is("outcome", "credited")
	}
	if day := when(t, m.premium().Text("valid_until")).Sub(until); day != 18*time.Hour {
		t.Errorf("three more ads added %s, want 18 h", day)
	}
	m.Signed(issue, Body{"operation_id": NewID(t)}).Refused(http.StatusTooManyRequests, "subscription.ad-daily-limit")
	m.Post(offer, m.Session()).Want(http.StatusOK).Is("credited_today", 4, "can_request", false, "reason", "daily-limit")
}

func when(t T, text string) time.Time {
	t.Helper()
	moment, err := time.Parse(time.RFC3339, text)
	if err != nil {
		t.Fatalf("not a time: %v", err)
	}
	return moment
}

// playRevoked is Google's notification type for a refunded subscription.
const playRevoked = 12

// playNotice is one message of Google Play about a purchase, pushed by Pub/Sub
// with Google's identity token.
func (p *Provider) playNotice(c *Client, token string, kind int) *http.Request {
	c.t.Helper()
	now := time.Now()
	event, err := json.Marshal(Body{"version": "1.0", "packageName": PlayPackage, "eventTimeMillis": strconv.FormatInt(now.UnixMilli(), 10),
		"subscriptionNotification": Body{"version": "1.0", "notificationType": kind, "purchaseToken": token, "subscriptionId": PlayProduct}})
	if err != nil {
		c.t.Fatalf("store notice: %v", err)
	}
	request := c.Request(http.MethodPost, "/v1/premium/provider-notifications", Body{"subscription": playSubscription, "message": Body{
		"messageId": hex.EncodeToString(randomBytes(c.t, 8)), "publishTime": now.UTC().Format(time.RFC3339Nano), "data": base64.StdEncoding.EncodeToString(event)}})
	request.Header.Set("Authorization", "Bearer "+p.googleToken(c.t, Body{"aud": playPushAudience, "email": playPushAccount}))
	return request
}

// playPremium buys Premium in the app: the server asks Google about the token,
// the worker acknowledges the purchase, and a refund ends the access.
func playPremium(t T, target *Target) {
	m, provider := NewMember(t, target), target.Stack.Provider
	const verify, restore = "/v1/premium/purchases/verify", "/v1/premium/purchases/restore"
	catalog := m.Get("/v1/premium/catalog").Want(http.StatusOK).Is("store_offers.0.provider", "play",
		"store_offers.0.products.0.product_id", PlayProduct, "store_offers.0.products.0.plan_ids", []any{PlayPlan})
	if catalog.Has("store_offers.0.account_binding") {
		t.Errorf("the public catalog names an account: %s", catalog.Raw)
	}
	m.premium().Is("state", "NONE", "payments_configured", true, "store_offers.0.account_binding", target.Stack.playAccount(m.ID))

	token := "play-" + hex.EncodeToString(randomBytes(t, 24))
	buy := Body{"operation_id": NewID(t), "purchase_token": token, "provider": "play"}
	m.Signed(verify, buy).Refused(http.StatusForbidden, "subscription.proof-denied") // Google does not know it
	expires := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Second)
	provider.AddPurchase(token, Purchase{Account: target.Stack.playAccount(m.ID), Product: PlayProduct, Plan: PlayPlan, Expires: expires})

	// A token that belongs to another person is worth nothing to a thief.
	thief := NewMember(t, target)
	thief.Signed(verify, buy.With(Body{"operation_id": NewID(t)})).Refused(http.StatusForbidden, "subscription.proof-denied")
	thief.premium().Is("state", "NONE", "capabilities", []any{})
	m.Post(verify, m.Session().With(buy)).Refused(http.StatusUnauthorized, "subscription.auth-required")

	compare := Body{"station_ids": []string{stationID(1), stationID(8)}}
	m.Signed(comparison, compare).Refused(http.StatusForbidden, "official.capability-required")

	buy["operation_id"] = NewID(t)
	m.Signed(verify, buy).Want(http.StatusOK).Is("operation_id", buy["operation_id"], "replayed", false, "status.state", "ACTIVE")
	usualPrice(t, target, m, compare)
	m.Signed(verify, buy).Want(http.StatusOK).Is("replayed", true, "status.state", "ACTIVE")
	m.premium().Is("state", "ACTIVE", "reason", "verified", "valid_until", expires.Format(time.RFC3339), "capabilities.0", "cloud.sync", "tiers.0.source", "play")
	Eventually(t, 30*time.Second, "the worker acknowledged no purchase", func() bool { return provider.Acknowledged(token) > 0 })
	m.Signed(restore, buy.With(Body{"operation_id": NewID(t)})).Want(http.StatusOK).Is("status.state", "ACTIVE")

	if times := provider.Acknowledged(token); times != 1 {
		t.Errorf("the purchase was acknowledged %d times", times)
	}

	// Google sends the refund to the server; the phone may be off.
	stranger := NewClient(t, target)
	forged := provider.playNotice(stranger, token, playRevoked)
	forged.Header.Set("Authorization", "Bearer "+provider.googleToken(t, Body{"aud": playPushAudience, "email": "someone@example.invalid"}))
	stranger.Send(forged).Refused(http.StatusUnauthorized, "subscription.auth-required")
	provider.AddPurchase(token, Purchase{Account: target.Stack.playAccount(m.ID), Product: PlayProduct, Plan: PlayPlan, Expires: time.Now().Add(-time.Minute), State: "SUBSCRIPTION_STATE_EXPIRED", Acknowledged: 1})
	stranger.Send(provider.playNotice(stranger, token, playRevoked)).Want(http.StatusNoContent)
	Eventually(t, 30*time.Second, "the refunded purchase still gives Premium", func() bool {
		return m.premium().Value("state") != "ACTIVE"
	})
	m.premium().Is("capabilities", []any{}, "retained_data_access", true)
	m.Signed(comparison, compare).Refused(http.StatusForbidden, "official.capability-required")
}

const comparison = "/v1/prices/comparison"

// usualPrice reads what Premium adds to the public prices: how the station
// usually stands beside its city. Two weeks are enough for the last four and
// not for the last twelve.
func usualPrice(t T, target *Target, m *Member, compare Body) {
	t.Helper()
	target.Operator.finishJob(t, "official-comparison-refresh")
	m.Post(comparison, m.Session().With(compare)).Refused(http.StatusUnauthorized, "official.auth-required")
	m.Signed(comparison, compare).Want(http.StatusOK).Is(
		"stations.0.station_id", stationID(1), "stations.0.fuels.1.fuel_product", "GASOLINE_REGULAR", "stations.0.fuels.1.city.municipality_code", "5103403",
		"stations.0.fuels.1.windows.0.observed_weeks", 2, "stations.0.fuels.1.windows.0.deviation_milli_brl", -275, "stations.0.fuels.1.windows.0.position", "BELOW",
		"stations.0.fuels.1.windows.1.sample", "INSUFFICIENT_SAMPLE", "stations.0.fuels.1.windows.1.deviation_milli_brl", nil,
		"stations.1.station_id", stationID(8), "stations.1.fuels", []any{})
}
