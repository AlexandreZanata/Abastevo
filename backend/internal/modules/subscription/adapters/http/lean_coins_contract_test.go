package http

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanAds is both dependencies of the callback: the verifier of the signature and the store of the tickets.
type leanAds struct {
	app.AdRewardStore
	callback app.AdCallback
	verdict  error
	outcome  *string
	asked    bool
}

func (a *leanAds) Verify(context.Context, string) (app.AdCallback, error) {
	return a.callback, a.verdict
}

func (a *leanAds) CreditAdTicket(
	_ context.Context, ticket, digest string, _ domain.AdRewardPolicy, _ time.Time,
) (string, error) {
	a.asked = ticket == adTicketID && digest != "" && digest != a.callback.TransactionID
	if a.outcome == nil {
		return "", domain.ErrUnavailable
	}
	return *a.outcome, nil
}

// The route, the service and their fakes at the edges: what AdMob receives for one callback.
func TestLeanContractAdCallback(t *testing.T) {
	type in struct {
		Configured, Iphone, Ticket, Transaction bool
		Signature, Unit                         string
		Store                                   *string
	}
	type out struct {
		Status  int
		Outcome string
		Asked   bool
	}
	leancontract.Replay(t, "coins/ad-callback", func(c in) out {
		edge := &leanAds{outcome: c.Store, callback: app.AdCallback{
			AdUnit: map[string]string{"android": "1111111111", "iphone": "2222222222", "other": "3333333333"}[c.Unit]}}
		if c.Ticket {
			edge.callback.CustomData = adTicketID
		}
		if c.Transaction {
			edge.callback.TransactionID = "synthetic-transaction"
		}
		switch c.Signature {
		case "keys-missing":
			edge.verdict = app.ErrAdKeys
		case "bad":
			edge.verdict = errors.New("bad signature")
		}
		ads := &app.AdRewards{Store: edge, Verifier: edge, Policy: domain.DefaultAdRewardPolicy()}
		if c.Configured {
			ads.AdUnit = "ca-app-pub-1234567890123456/1111111111"
		}
		if c.Iphone {
			ads.IOSAdUnit = "ca-app-pub-1234567890123456/2222222222"
		}
		h := handler(&apiProbe{})
		h.Ads = ads
		w := callback(h, "synthetic=1")
		var body struct{ Outcome string }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return out{Status: w.Code, Outcome: body.Outcome, Asked: edge.asked}
	})
}

// B-BR-STORE-07: a notification of Google Play names a purchase to read again
// and nothing else. The number of its type never reaches the store, and one
// about another app asks for nothing.
func TestAPlayNotificationOnlyNamesThePurchase(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	send := func(sender string, kind int) (int, *playReceipts) {
		store := &playReceipts{}
		data, err := json.Marshal(map[string]any{
			"version": "1.0", "packageName": sender, "eventTimeMillis": strconv.FormatInt(now.UnixMilli(), 10),
			"subscriptionNotification": map[string]any{
				"version": "1.0", "notificationType": kind, "purchaseToken": "synthetic-token",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(map[string]any{"subscription": "projects/p/subscriptions/rtdn", "message": map[string]any{
			"messageId": "m-1", "publishTime": now.Format(time.RFC3339Nano), "data": base64.StdEncoding.EncodeToString(data),
		}})
		if err != nil {
			t.Fatal(err)
		}
		handler := ProviderHandler{
			Store: store, Environment: "production", PackageName: "com.example.fuel",
			Subscription: "projects/p/subscriptions/rtdn", Now: func() time.Time { return now },
			Verify: func(context.Context, string) error { return nil },
		}
		request := httptest.NewRequest("POST", "/v1/premium/provider-notifications", strings.NewReader(string(body)))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer proof")
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, request)
		return answer.Code, store
	}
	purchase := domain.TokenDigest("production", "com.example.fuel", "synthetic-token")
	for kind := 1; kind <= 20; kind++ {
		code, store := send("com.example.fuel", kind)
		if code != 204 || len(store.notes) != 1 {
			t.Fatalf("type %d: %d %+v", kind, code, store.notes)
		}
		note := store.notes[0]
		note.PayloadHash = "" // the digest of the whole message, for the ledger of receipts
		if note != (app.Notification{
			Provider: domain.ProviderPlay, Environment: "production", PackageName: "com.example.fuel",
			MessageID: "m-1", Digest: purchase,
		}) {
			t.Errorf("type %d: %+v", kind, note)
		}
	}
	if code, store := send("com.example.other", 2); code != 400 || len(store.notes) != 0 {
		t.Errorf("another app: %d %+v", code, store.notes)
	}
}
