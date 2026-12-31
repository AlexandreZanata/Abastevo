package fiscal_test

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/domain/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/Emp2Fiscal.lean.

type emp2Input struct{ Text string }

type emp2Answer struct {
	Outcome fiscal.Outcome
	Reason  fiscal.Reason
	Checks  []fiscal.Check
	// Command is the state of the Structure dimension that the result asks for.
	Command string
}

func emp2Answered(t *testing.T, r fiscal.Result) emp2Answer {
	t.Helper()
	command, some := r.StructureTransition()
	if some != (command.To != "") {
		t.Errorf("%s: a command without a state", r.Reason())
	}
	if _, some := r.AccessKey(); some != (r.Outcome() == fiscal.StructureOK) {
		t.Errorf("%s: a key comes only out of a sound input", r.Reason())
	}
	if r.Outcome() != fiscal.StructureOK && r.Reason().Outcome() != r.Outcome() {
		t.Errorf("%s: the outcome is not the one of the reason", r.Reason())
	}
	return emp2Answer{Outcome: r.Outcome(), Reason: r.Reason(), Checks: r.Checks(), Command: string(command.To)}
}

func TestLeanEmp2FiscalKey(t *testing.T) {
	type out struct {
		emp2Answer
		State, YearMonth, Issuer, Model, Series, Number, Emission, Code, Digit string
	}
	leancontract.Replay(t, "emp2/fiscal-key", func(c emp2Input) out {
		r := fiscal.CheckAccessKey(c.Text)
		k, sound := r.AccessKey()
		if sound && k.Text() != c.Text {
			t.Errorf("%q came out as another key", c.Text)
		}
		return out{emp2Answered(t, r), k.State(), k.YearMonth(), k.Issuer(), k.Model(), k.Series(), k.Number(), k.EmissionType(), k.NumericCode(), k.CheckDigit()}
	})
}

func TestLeanEmp2FiscalQR(t *testing.T) {
	type out struct {
		emp2Answer
		Key, Version, Total string
		Environment         fiscal.Environment
		Layout              fiscal.Layout
		Centavos            *int64
	}
	leancontract.Replay(t, "emp2/fiscal-qr", func(c emp2Input) out {
		r := fiscal.CheckQRCode(c.Text)
		q, sound := r.QRCode()
		if sound != (r.Outcome() == fiscal.StructureOK) {
			t.Errorf("%q: a reference comes only out of a sound code", c.Text)
		}
		answer := out{emp2Answer: emp2Answered(t, r), Key: q.AccessKey().Text(), Version: q.Version(), Environment: q.Environment(), Layout: q.Layout()}
		if total, some := q.Total(); some {
			answer.Total = total.Text()
			if n, exact := total.Centavos(); exact {
				answer.Centavos = &n
			}
		}
		return answer
	})
}

func TestLeanEmp2FiscalCompare(t *testing.T) {
	type in struct{ Left, Right string }
	leancontract.Replay(t, "emp2/fiscal-compare", func(c in) string {
		r, err := fiscal.Compare(fiscal.CheckAccessKey(c.Left), fiscal.CheckAccessKey(c.Right))
		switch {
		case errors.Is(err, fiscal.ErrNotComparable):
			return "NOT_COMPARABLE"
		case err != nil:
			t.Fatal(err)
		case r.Reason() != "":
			return string(r.Reason())
		}
		return string(r.Outcome())
	})
}
