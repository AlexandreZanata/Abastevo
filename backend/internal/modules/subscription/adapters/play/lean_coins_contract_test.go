package play

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanAsk struct {
	Account, Package, Token string
	Live, Sandbox           bool
}

type leanPurchase struct {
	Refused, State, Product, Plan, Linked string
	Stop                                  *int64
	Acknowledged                          bool
}

func leanEnvironment(live bool) string {
	if live {
		return "production"
	}
	return "test"
}

// The answer of Google Play is canned, so what is replayed is the whole Verify and not a part of it.
func TestLeanContractPlayPurchase(t *testing.T) {
	leancontract.Replay(t, "coins/play-purchase", func(in struct {
		Live, Test                                 bool
		Ask                                        leanAsk
		HTTP, Items                                int
		Account, Product, Plan, State, Ack, Linked string
		Expiry                                     any
	}) leanPurchase {
		item := map[string]any{"productId": in.Product, "offerDetails": map[string]any{"basePlanId": in.Plan}}
		switch expiry := in.Expiry.(type) {
		case float64:
			item["expiryTime"] = time.Unix(int64(expiry), 0).UTC().Format(time.RFC3339Nano)
		case string:
			item["expiryTime"] = expiry
		}
		items := []any{}
		for range in.Items {
			items = append(items, item)
		}
		answer := map[string]any{"subscriptionState": in.State, "acknowledgementState": in.Ack, "lineItems": items,
			"linkedPurchaseToken":        in.Linked,
			"externalAccountIdentifiers": map[string]any{"obfuscatedExternalAccountId": in.Account}}
		if in.Test {
			answer["testPurchase"] = map[string]any{}
		}
		body, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		transport := roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: in.HTTP, Header: http.Header{},
				Body: io.NopCloser(strings.NewReader(string(body)))}, nil
		})
		client, err := New(Config{PackageName: "app.example", Environment: leanEnvironment(in.Live),
			Plans: map[string][]string{"premium": {"monthly", "yearly"}, "other": {"weekly"}}},
			&http.Client{Transport: transport}, func(context.Context) (string, error) { return "synthetic", nil })
		if err != nil {
			t.Fatal(err)
		}
		got, err := client.Verify(t.Context(), app.ProviderRequest{Token: in.Ask.Token, ExpectedAccount: in.Ask.Account,
			PackageName: in.Ask.Package, Environment: leanEnvironment(in.Ask.Live), AllowSandbox: in.Ask.Sandbox})
		switch {
		case errors.Is(err, domain.ErrDenied):
			return leanPurchase{Refused: "denied"}
		case errors.Is(err, domain.ErrNotFound):
			return leanPurchase{Refused: "not-found"}
		case errors.Is(err, domain.ErrUnavailable):
			return leanPurchase{Refused: "unavailable"}
		case err != nil:
			t.Fatal(err)
		}
		s := got.Snapshot
		out := leanPurchase{State: string(s.State), Product: s.ProductID, Plan: s.BasePlanID,
			Acknowledged: s.Acknowledged, Linked: got.LinkedToken}
		if !s.ValidUntil.IsZero() {
			stop := s.ValidUntil.Unix()
			out.Stop = &stop
		}
		return out
	})
}
