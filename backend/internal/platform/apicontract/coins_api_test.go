package apicontract

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	coinsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	coins "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// The six owner routes of docs/product/community/coins.md are POST, private
// and documented with every refusal that they can answer.
func TestCoinsRoutesContract(t *testing.T) {
	doc := loadSpec(t)
	signed := []string{"join", "leave", "settings", "redeem"}
	for route, request := range map[string]string{
		"wallet": "CoinsSessionRequest", "ledger": "CoinsLedgerRequest", "join": "CoinsJoinRequest",
		"leave": "CoinsSessionRequest", "settings": "CoinsSettingsRequest", "redeem": "CoinsRedeemRequest",
	} {
		item := doc.Paths.Find("/v1/coins/" + route)
		if item == nil || item.Post == nil || len(item.Operations()) != 1 {
			t.Fatalf("%s: POST only", route)
		}
		if body := item.Post.RequestBody.Value.Content.Get("application/json").Schema.Ref; !strings.HasSuffix(body, "/"+request) {
			t.Errorf("%s: body %s", route, body)
		}
		for _, status := range []int{200, 400, 401, 503} {
			if item.Post.Responses.Status(status) == nil {
				t.Errorf("%s: no %d", route, status)
			}
		}
		if limited := item.Post.Responses.Status(429) != nil; limited != slices.Contains(signed, route) {
			t.Errorf("%s: quota documented %v", route, limited)
		}
		if refusal := item.Post.Responses.Status(409) != nil; refusal != slices.Contains([]string{"join", "settings", "redeem"}, route) {
			t.Errorf("%s: conflict documented %v", route, refusal)
		}
	}
	for _, code := range []string{"insufficient", "first-exchange", "premium-active", "premium-bank-full", "suspended", "conflict"} {
		if text := *doc.Paths.Find("/v1/coins/redeem").Post.Responses.Status(409).Value.Description; !strings.Contains(text, "coins."+code) {
			t.Errorf("redeem does not name coins.%s", code)
		}
	}
	if !slices.Contains(enumOf(doc, "TierStatus", "source"), "coins") {
		t.Error("the tier source coins is not documented (B-BR-COIN-16)")
	}
}

func enumOf(doc *openapi3.T, schema, property string) (values []string) {
	for _, value := range doc.Components.Schemas[schema].Value.Properties[property].Value.Enum {
		values = append(values, value.(string))
	}
	return values
}

// What the server writes fits the closed schemas, full and empty.
func TestCoinsResponsesFitTheContract(t *testing.T) {
	doc := loadSpec(t)
	at := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	const id = "11111111-1111-4111-8111-111111111111"
	member := coinsapp.Membership{Joined: true, JoinedAt: &at, TermsVersion: coins.CurrentTermsVersion, Suspended: true, SuspendedTill: &at}
	limits := coinsapp.Limits{DayLimit: 3, WeekLimit: 100, DayResetsAt: at, WeekResetsAt: at}
	first := coinsapp.FirstExchange{AccountReadyAt: at, VisitsNeeded: 5, DaysNeeded: 3}
	full := coinsapp.Wallet{
		Enabled: true, Policy: coins.PolicyVersion, TermsVersion: coins.CurrentTermsVersion, Membership: member,
		Limits: limits, FirstExchange: first, PremiumUntil: &at, OwnStationIDs: []string{id},
		Visits: []coinsapp.VisitView{{ID: id, ReceivedAt: at, State: coins.Open}, {ID: id, StationID: id, StationName: "Posto", ReceivedAt: at, State: coins.Pending, Coins: 20, InReview: true, ReleaseAt: &at}},
	}
	for _, offer := range coins.Offers() {
		full.Offers = append(full.Offers, coinsapp.OfferView{Offer: offer, Reason: coins.ExchangeOff})
	}
	empty := coinsapp.Wallet{Policy: coins.PolicyVersion, Limits: limits, FirstExchange: first, Offers: []coinsapp.OfferView{}, Visits: []coinsapp.VisitView{}, OwnStationIDs: []string{}}
	for name, c := range map[string]struct {
		schema string
		value  any
	}{
		"full wallet":  {"CoinsWallet", full},
		"empty wallet": {"CoinsWallet", empty},
		"member":       {"CoinsMembership", member},
		"never joined": {"CoinsMembership", coinsapp.Membership{}},
		"earned":       {"CoinsLedgerEntry", coinsapp.LedgerEntry{Sequence: 1, Kind: coinsapp.KindEarn, Coins: 20, Balance: 20, VisitID: id, At: at}},
		"redeemed":     {"CoinsLedgerEntry", coinsapp.LedgerEntry{Sequence: 2, Kind: coinsapp.KindRedeem, Coins: -100, Offer: coins.OfferWeek, PremiumUntil: &at, At: at}},
		"redemption":   {"CoinsRedemption", coinsapp.Redemption{OperationID: id, Offer: coins.Offers()[0], PremiumUntil: at, At: at, Replayed: true}},
	} {
		raw, err := json.Marshal(c.value)
		if err != nil {
			t.Fatal(err)
		}
		var body any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if err := doc.Components.Schemas[c.schema].Value.VisitJSON(body); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Every code that the server can answer is one that the app can explain.
	reasons := []string{
		string(coins.ReasonPriceRemoved), string(coins.ReasonSuspended), string(coins.ReasonBlocked), string(coins.ReasonOwnStation),
		string(coins.ReasonTooFar), string(coins.ReasonNoLocation), string(coins.ReasonRecentPrice), string(coins.ReasonDailyLimit),
		string(coins.ReasonStationLimit), string(coins.ReasonWeeklyLimit), string(coins.ReasonReviewExpired), string(coins.ReasonRejected),
		string(coins.ReasonFraud), string(coins.ReasonExpired),
	}
	if got := enumOf(doc, "CoinsVisit", "reason"); !slices.Equal(got, reasons) {
		t.Errorf("visit reasons: %v", got)
	}
	exchange := []string{
		string(coins.ExchangeOK), string(coins.ExchangeOff), string(coins.ExchangeSuspended), string(coins.ExchangeFirst),
		string(coins.ExchangeBalance), string(coins.ExchangePremiumActive), string(coins.ExchangeBankFull),
	}
	if got := enumOf(doc, "CoinsOffer", "reason"); !slices.Equal(got, exchange) {
		t.Errorf("offer reasons: %v", got)
	}
}
