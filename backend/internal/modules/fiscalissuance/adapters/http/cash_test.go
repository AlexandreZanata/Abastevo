package http

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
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
