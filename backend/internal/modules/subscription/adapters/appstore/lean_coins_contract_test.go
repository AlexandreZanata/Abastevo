package appstore

import (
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

type leanServer struct {
	HTTP   int
	Live   bool
	Bundle string
	Last   *struct {
		Original, Inner, Bundle, Product, Account string
		Signed, Live, Renewable, Revoked          bool
		Expires                                   int64
		Status                                    int
		Renewal                                   *struct {
			Original             string
			Signed, Live, Renews bool
			Grace                *int64
		}
	}
}

type leanPurchase struct {
	Refused, State, Product, Plan, Linked string
	Stop                                  int64
	Acknowledged                          bool
}

type leanTransport func(*http.Request) (*http.Response, error)

func (f leanTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func leanEnvironment(live bool) string {
	if live {
		return "production"
	}
	return "test"
}

// Both servers of Apple are canned and every payload is really signed: a payload with a bad signature is signed by
// another root.
func TestLeanContractApplePurchase(t *testing.T) {
	trusted, foreign := newPKI(t, true, true), newPKI(t, true, true)
	key, _ := p8(t)
	sign := func(good bool, payload any) string {
		if good {
			return trusted.sign(t, payload)
		}
		return foreign.sign(t, payload)
	}
	answer := func(s leanServer) []byte {
		transactions := []any{}
		if l := s.Last; l != nil {
			tx := map[string]any{"originalTransactionId": l.Inner, "bundleId": l.Bundle, "productId": l.Product,
				"environment": appleEnvironment(leanEnvironment(l.Live)), "type": "Non-Consumable",
				"appAccountToken": l.Account, "expiresDate": l.Expires * 1000}
			if l.Renewable {
				tx["type"] = autoRenewable
			}
			if l.Revoked {
				tx["revocationDate"] = testNow.UnixMilli()
			}
			last := map[string]any{"originalTransactionId": l.Original, "status": l.Status,
				"signedTransactionInfo": sign(l.Signed, tx)}
			if n := l.Renewal; n != nil {
				renewal := map[string]any{"originalTransactionId": n.Original, "autoRenewStatus": 0,
					"environment": appleEnvironment(leanEnvironment(n.Live))}
				if n.Renews {
					renewal["autoRenewStatus"] = 1
				}
				if n.Grace != nil {
					renewal["gracePeriodExpiresDate"] = *n.Grace * 1000
				}
				last["signedRenewalInfo"] = sign(n.Signed, renewal)
			}
			transactions = append(transactions, last)
		}
		body, err := json.Marshal(map[string]any{"environment": appleEnvironment(leanEnvironment(s.Live)),
			"bundleId": s.Bundle, "data": []any{map[string]any{"lastTransactions": transactions}}})
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	leancontract.Replay(t, "coins/apple-purchase", func(in struct {
		Live, Review        bool
		Ask                 leanAsk
		Production, Sandbox leanServer
	}) leanPurchase {
		transport := leanTransport(func(r *http.Request) (*http.Response, error) {
			server := in.Sandbox
			if "https://"+r.URL.Host == productionAuthority {
				server = in.Production
			}
			return &http.Response{StatusCode: server.HTTP, Header: http.Header{},
				Body: io.NopCloser(strings.NewReader(string(answer(server))))}, nil
		})
		client, err := New(Config{BundleID: "app.example", Environment: leanEnvironment(in.Live), IssuerID: "issuer",
			KeyID: "key", PrivateKeyPEM: key, Products: []string{"premium.monthly"}, SandboxFallback: in.Review},
			&http.Client{Transport: transport}, trusted.roots)
		if err != nil {
			t.Fatal(err)
		}
		client.Now = func() time.Time { return testNow }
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
		if s.Provider != domain.ProviderAppStore || !s.VerifiedAt.Equal(testNow) {
			t.Fatal("the purchase does not name its store and its check")
		}
		return leanPurchase{State: string(s.State), Stop: s.ValidUntil.Unix(), Product: s.ProductID, Plan: s.BasePlanID,
			Acknowledged: s.Acknowledged, Linked: got.LinkedToken}
	})
}
