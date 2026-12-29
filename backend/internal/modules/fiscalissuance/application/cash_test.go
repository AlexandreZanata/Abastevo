package application

import (
	"fmt"
	"strings"
	"testing"
)

const (
	cashEntry    = "7b0e2a54-0000-4000-8000-000000002301"
	cashOriginal = "7b0e2a54-0000-4000-8000-000000002310"
)

func TestCashInputValid(t *testing.T) {
	minimum, maximum := int64(1), int64(1_000_000_000_000)
	negative, zero, large := int64(-1), int64(0), maximum+1
	payment := CashInput{EntryID: cashEntry, Kind: "SETTLE", Method: "PIX", Reference: "0_A-56", Amount: &minimum}
	match := CashInput{EntryID: cashEntry, Kind: "MATCH", OriginalID: cashOriginal, Direction: "IN", Reference: strings.Repeat("Z", 64), Amount: &maximum}
	reverse := CashInput{EntryID: cashEntry, Kind: "REVERSE", OriginalID: cashOriginal}
	for _, kind := range []string{"SETTLE", "REFUND"} {
		for _, method := range []string{"PIX", "CASH", "CARD", "TRANSFER", "OTHER"} {
			in := payment
			in.Kind, in.Method = kind, method
			if !in.Valid() {
				t.Errorf("rejected %s with %s", kind, method)
			}
		}
	}
	for _, direction := range []string{"IN", "OUT"} {
		in := match
		in.Direction = direction
		if !in.Valid() {
			t.Errorf("rejected %s match", direction)
		}
	}
	if !reverse.Valid() {
		t.Error("rejected reversal")
	}
	for _, id := range []string{"", "unknown", strings.ToUpper(cashEntry), "00000000-0000-0000-0000-000000000000"} {
		in, m, r := payment, match, reverse
		in.EntryID, m.OriginalID, r.OriginalID = id, id, id
		if in.Valid() || m.Valid() || r.Valid() {
			t.Error("accepted noncanonical ID")
		}
	}
	for _, reference := range []string{"", "SYNTH", "_ABCDE", "-ABCDE", "ABCdef", "A B_C1", "ABCDEF\n", "ABC.12", strings.Repeat("Z", 65)} {
		in, m := payment, match
		in.Reference, m.Reference = reference, reference
		if in.Valid() || m.Valid() {
			t.Error("accepted invalid statement reference")
		}
	}
	for _, amount := range []*int64{nil, &negative, &zero, &large} {
		in, m := payment, match
		in.Amount, m.Amount = amount, amount
		if in.Valid() || m.Valid() {
			t.Error("accepted missing or out-of-range amount")
		}
	}
	for _, tc := range []struct {
		name   string
		input  CashInput
		change func(*CashInput)
	}{
		{"unknown kind", payment, func(v *CashInput) { v.Kind = "PAY" }},
		{"missing method", payment, func(v *CashInput) { v.Method = "" }},
		{"unknown method", payment, func(v *CashInput) { v.Method = "pix" }},
		{"original on payment", payment, func(v *CashInput) { v.OriginalID = cashOriginal }},
		{"direction on refund", payment, func(v *CashInput) { v.Kind, v.Direction = "REFUND", "OUT" }},
		{"method on match", match, func(v *CashInput) { v.Method = "PIX" }},
		{"missing direction", match, func(v *CashInput) { v.Direction = "" }},
		{"unknown direction", match, func(v *CashInput) { v.Direction = "in" }},
		{"amount on reversal", reverse, func(v *CashInput) { v.Amount = &zero }},
		{"direction on reversal", reverse, func(v *CashInput) { v.Direction = "IN" }},
		{"method on reversal", reverse, func(v *CashInput) { v.Method = "PIX" }},
		{"reference on reversal", reverse, func(v *CashInput) { v.Reference = payment.Reference }},
	} {
		tc.change(&tc.input)
		if tc.input.Valid() {
			t.Errorf("accepted %s", tc.name)
		}
	}
}

func TestCashInputRedaction(t *testing.T) {
	amount := int64(12345)
	input := CashInput{EntryID: cashEntry, Kind: "MATCH", OriginalID: cashOriginal, Direction: "IN", Reference: "SYNTHETIC-001", Amount: &amount}
	for _, v := range []any{input, &input} {
		for _, format := range []string{"%v", "%+v", "%#v"} {
			if fmt.Sprintf(format, v) != "[private fiscal cash entry]" {
				t.Errorf("%T is not redacted in %s", v, format)
			}
		}
	}
}
