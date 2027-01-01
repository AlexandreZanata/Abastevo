package http

import (
	"bytes"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

func TestCashRecordStrictBody(t *testing.T) {
	const (
		command  = `{"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000002311","entry_id":"7b0e2a54-0000-4000-8000-000000002301","revision":2,`
		original = `"original_id":"7b0e2a54-0000-4000-8000-000000002310"`
		amount   = `"amount_centavos":450,"reference":"SYNTHETIC-02310"`
		settle   = command + `"kind":"SETTLE","method":"PIX",` + amount
		refund   = command + `"kind":"REFUND","method":"CARD",` + amount
		match    = command + `"kind":"MATCH","direction":"OUT",` + original + "," + amount
		reverse  = command + `"kind":"REVERSE",` + original
	)
	for kind, body := range map[string]string{"SETTLE": settle, "REFUND": refund, "MATCH": match, "REVERSE": reverse} {
		var in cashRecord
		if err := httpapi.DecodeJSON([]byte(body+"}"), &in); err != nil || !in.CashInput.Valid() ||
			in.Kind != kind || in.Revision == nil || *in.Revision != 2 || in.SchemaVersion != 1 ||
			in.OperationID != "7b0e2a54-0000-4000-8000-000000002311" {
			t.Errorf("valid %s did not decode", kind)
		}
	}
	for name, body := range map[string]string{
		"explicit empty":              settle + `,"original_id":""`,
		"empty direction":             refund + `,"direction":""`,
		"empty method":                match + `,"method":""`,
		"null amount":                 reverse + `,"amount_centavos": null`,
		"null method":                 reverse + `,"method":null`,
		"null reference":              reverse + `,"reference":null`,
		"null original":               settle + `,"original_id":null`,
		"duplicate amount":            settle + `,"amount_centavos":450`,
		"duplicate alias":             settle + `,"AMOUNT_CENTAVOS":1`,
		"escaped duplicate":           match + `,"\u006bind":"MATCH"`,
		"unknown":                     settle + `,"bank":"SYNTHETIC"`,
		"credential":                  settle + `,"access_token":"SYNTHETIC"`,
		"noncanonical key":            strings.Replace(settle, "method", "METHOD", 1),
		"null revision":               strings.Replace(settle, `"revision":2`, `"revision":null`, 1),
		"missing revision":            strings.Replace(settle, `"revision":2,`, "", 1),
		"missing method":              strings.Replace(settle, `"method":"PIX",`, "", 1),
		"missing match original":      strings.Replace(match, original+",", "", 1),
		"missing match direction":     strings.Replace(match, `"direction":"OUT",`, "", 1),
		"missing reversal original":   command + `"kind":"REVERSE"`,
		"missing reference":           strings.Replace(settle, `,"reference":"SYNTHETIC-02310"`, "", 1),
		"settlement original":         settle + "," + original,
		"refund direction":            refund + `,"direction":"IN"`,
		"match method":                match + `,"method":"PIX"`,
		"reversal amount":             reverse + `,"amount_centavos":450`,
		"reversal reference":          reverse + `,"reference":"SYNTHETIC-02310"`,
		"wrong field with same count": strings.Replace(settle, `"method":"PIX"`, `"direction":"OUT"`, 1),
		"fractional amount":           strings.Replace(settle, "450", "4.50", 1),
		"trailing object":             settle + "}{",
	} {
		var in cashRecord
		if httpapi.DecodeJSON([]byte(body+"}"), &in) == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestCashReadStrictBodies(t *testing.T) {
	for _, tc := range []struct {
		name, field, value string
		target             func() any
	}{
		{"overview", "month", "2026-12", func() any { return new(cashOverview) }},
		{"history", "entry_id", "7b0e2a54-0000-4000-8000-000000002301", func() any { return new(cashHistory) }},
	} {
		base := `{"` + tc.field + `":"` + tc.value + `"`
		for _, suffix := range []string{`}`, `,"cursor":""}`, `,"cursor":"opaque"}`} {
			if httpapi.DecodeJSON([]byte(base+suffix), tc.target()) != nil {
				t.Errorf("valid %s page rejected", tc.name)
			}
		}
		for i, body := range []string{
			`{}`, `{"` + tc.field + `":null}`, `{"` + tc.field + `":""}`,
			base + `,"cursor":null}`, base + `,"cursor":"","cursor":""}`,
			base + `,"limit":10}`, base + `,"reference":"SYNTHETIC"}`,
		} {
			if httpapi.DecodeJSON([]byte(body), tc.target()) == nil {
				t.Errorf("%s accepted invalid body %d", tc.name, i)
			}
		}
	}
}

// The longest position of a month still fits the key that the gateway stores.
func TestCashCursorHoldsTheLongestPosition(t *testing.T) {
	const most = "-9223372036854775808"
	at := time.Date(2026, 12, 31, 23, 59, 59, 999999000, time.UTC)
	id := "7b0e2a54-0000-4000-8000-000000002311"
	company, err := kernel.ParseOrgID(id)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(company)
	if err != nil {
		t.Fatal(err)
	}
	cursor := cashCursor(orgapi.Gateway{Origin: "https://empresas.test", CursorSecret: bytes.Repeat([]byte{7}, 32)},
		app.Principal{Scope: scope, Member: id, Actor: org.CompanyActor{AccountID: id}}, "cash/read", "2026-12")
	full := app.CashPosition{AsOf: at, Before: at, BeforeDay: "2026-12-31", ID: id, Revision: 1 << 53, Totals: app.CashTotals{
		FinancialIncome: most, FinancialExpense: most, Receivable: most, Payable: most, Inflow: most, Outflow: most, Net: most, Unmatched: math.MaxInt64,
		Balance: &app.CashBalance{EntryID: id, Day: "2026-12-31", Opening: math.MinInt64, Closing: most}}}
	bare := app.CashPosition{AsOf: at, Before: at, ID: id, Revision: 1, Totals: app.CashTotals{Receivable: "0", Payable: "0", Inflow: "0", Outflow: "0", Net: "0"}}
	for name, want := range map[string]app.CashPosition{"every total": full, "no opening": bare} {
		page := app.CashPage{More: true, Next: want}
		if err := cursor.seal(&page); err != nil || len(page.Cursor) > 2048 {
			t.Fatal(name, err, len(page.Cursor))
		}
		if got, err := cursor.open(page.Cursor); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
	}
	cursor.gateway.CursorSecret = nil
	if err := cursor.seal(&app.CashPage{More: true, Next: bare}); !errors.Is(err, app.ErrUnavailable) {
		t.Fatal("a cursor that the server cannot write is not a fault of the request:", err)
	}
}
