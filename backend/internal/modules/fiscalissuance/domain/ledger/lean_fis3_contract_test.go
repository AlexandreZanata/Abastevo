package ledger

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type fis3Posting struct {
	Kind string
	N    []int64
}

func fis3Balance(n []int64) Balance { return Balance{QuantityMilli: n[0], ValueCentavos: n[1]} }

func (p fis3Posting) posting() Posting {
	n := p.N
	return Posting{Kind: Kind(p.Kind), Before: fis3Balance(n), After: fis3Balance(n[2:]), QuantityDeltaMilli: n[4],
		ValueDeltaCentavos: n[5], RevenueCentavos: n[6], CostCentavos: n[7], ExpenseCentavos: n[8], AdjustmentCentavos: n[9],
		OpeningCentavos: n[10], AcquiredBefore: fis3Balance(n[11:]), AcquiredAfter: fis3Balance(n[13:])}
}

func fis3Of(p Posting) fis3Posting {
	return fis3Posting{string(p.Kind), []int64{p.Before.QuantityMilli, p.Before.ValueCentavos, p.After.QuantityMilli,
		p.After.ValueCentavos, p.QuantityDeltaMilli, p.ValueDeltaCentavos, p.RevenueCentavos, p.CostCentavos, p.ExpenseCentavos,
		p.AdjustmentCentavos, p.OpeningCentavos, p.AcquiredBefore.QuantityMilli, p.AcquiredBefore.ValueCentavos,
		p.AcquiredAfter.QuantityMilli, p.AcquiredAfter.ValueCentavos}}
}

func fis3Refused(t *testing.T, err error) string {
	t.Helper()
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrInvalid):
		return "invalid"
	case errors.Is(err, ErrInsufficientStock):
		return "insufficient"
	case errors.Is(err, ErrStale):
		return "stale"
	}
	t.Fatal(err)
	return ""
}

type fis3Answer struct {
	Refused string
	Posting fis3Posting
}

func fis3Apply(t *testing.T, before Balance, c Command) fis3Answer {
	t.Helper()
	p, err := Apply(before, c)
	if err != nil {
		return fis3Answer{fis3Refused(t, err), fis3Posting{N: []int64{}}}
	}
	return fis3Answer{"", fis3Of(p)}
}

func TestLeanContractTransfer(t *testing.T) {
	type out struct {
		Refused   string
		Out, In   *fis3Posting
		UndoneOut *fis3Answer `json:"undone_out"`
		UndoneIn  *fis3Answer `json:"undone_in"`
		LateOut   *fis3Answer `json:"late_out"`
		LateIn    *fis3Answer `json:"late_in"`
	}
	leancontract.Replay(t, "fis3/transfer", func(c struct {
		From, To []int64
		Quantity int64
	}) out {
		o, i, err := Move(fis3Balance(c.From), fis3Balance(c.To), c.Quantity)
		if err != nil {
			return out{Refused: fis3Refused(t, err)}
		}
		undo := func(p Posting, quantity, value int64) *fis3Answer {
			now := Balance{p.After.QuantityMilli + quantity, p.After.ValueCentavos + value}
			answer := fis3Apply(t, now, Command{Kind: Reversal, Original: &p})
			return &answer
		}
		a, b := fis3Of(o), fis3Of(i)
		return out{"", &a, &b, undo(o, 0, 0), undo(i, 0, 0), undo(o, 1, 0), undo(i, 0, 1)}
	})
}

func TestLeanContractReturnSeries(t *testing.T) {
	type out struct {
		Refused  string
		Postings []fis3Posting
	}
	leancontract.Replay(t, "fis3/return-series", func(c struct {
		Source fis3Posting
		Base   []int64
		Parts  []struct {
			Before   []int64
			Quantity int64
		}
	}) (answer out) {
		base := fis3Balance(c.Base)
		remaining := base
		for _, part := range c.Parts {
			p, err := ReturnByQuantity(fis3Balance(part.Before), c.Source.posting(), base, remaining, part.Quantity)
			if err != nil {
				return out{Refused: fis3Refused(t, err)}
			}
			answer.Postings, remaining = append(answer.Postings, fis3Of(p)), p.AcquiredAfter
		}
		return answer
	})
}

func TestLeanContractOpeningAccount(t *testing.T) {
	leancontract.Replay(t, "fis3/opening-account", func(c struct {
		Before, Acquired []int64
		Kind             string
		Quantity, Amount int64
		Original         *fis3Posting
	}) fis3Answer {
		command := Command{Kind: Kind(c.Kind), QuantityMilli: c.Quantity, AmountCentavos: c.Amount}
		if c.Original != nil {
			original := c.Original.posting()
			command.Original = &original
		}
		return fis3Apply(t, fis3Balance(c.Before), command)
	})
}
