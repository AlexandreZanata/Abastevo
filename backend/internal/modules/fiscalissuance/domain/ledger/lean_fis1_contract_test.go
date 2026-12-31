package ledger

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanPosting struct {
	Kind string  `json:"kind"`
	N    []int64 `json:"n"`
}

type leanAnswer struct {
	Refused string      `json:"refused"`
	Posting leanPosting `json:"posting"`
}

func leanBalance(n []int64) Balance { return Balance{QuantityMilli: n[0], ValueCentavos: n[1]} }

func (p *leanPosting) posting() *Posting {
	if p == nil {
		return nil
	}
	n := p.N
	return &Posting{Kind: Kind(p.Kind), Before: leanBalance(n), After: leanBalance(n[2:]), QuantityDeltaMilli: n[4],
		ValueDeltaCentavos: n[5], RevenueCentavos: n[6], CostCentavos: n[7], ExpenseCentavos: n[8], AdjustmentCentavos: n[9],
		OpeningCentavos: n[10], AcquiredBefore: leanBalance(n[11:]), AcquiredAfter: leanBalance(n[13:])}
}

func leanAnswered(t *testing.T, p Posting, err error) leanAnswer {
	refused := ""
	for word, target := range map[string]error{"invalid": ErrInvalid, "insufficient": ErrInsufficientStock,
		"stale": ErrStale} {
		if errors.Is(err, target) {
			refused = word
		}
	}
	if (err != nil) != (refused != "") || err != nil && p != (Posting{}) {
		t.Fatalf("unexpected answer: %+v, %v", p, err)
	}
	if err != nil {
		return leanAnswer{Refused: refused, Posting: leanPosting{N: []int64{}}}
	}
	return leanAnswer{Posting: leanPosting{Kind: string(p.Kind), N: []int64{p.Before.QuantityMilli, p.Before.ValueCentavos,
		p.After.QuantityMilli, p.After.ValueCentavos, p.QuantityDeltaMilli, p.ValueDeltaCentavos, p.RevenueCentavos,
		p.CostCentavos,
		p.ExpenseCentavos, p.AdjustmentCentavos, p.OpeningCentavos, p.AcquiredBefore.QuantityMilli,
		p.AcquiredBefore.ValueCentavos,
		p.AcquiredAfter.QuantityMilli, p.AcquiredAfter.ValueCentavos}}}
}

func TestLeanContractFis1Post(t *testing.T) {
	type in struct {
		Before, Acquired []int64
		Kind             string
		Quantity, Amount int64
		Original         *leanPosting
	}
	for _, model := range []string{"fis1/ledger-post", "fis1/ledger-undo", "fis1/ledger-correction"} {
		leancontract.Replay(t, model, func(c in) leanAnswer {
			command := Command{Kind: Kind(c.Kind), QuantityMilli: c.Quantity, AmountCentavos: c.Amount,
				Original: c.Original.posting()}
			if c.Acquired != nil {
				acquired := leanBalance(c.Acquired)
				command.Acquired = &acquired
			}
			p, err := Apply(leanBalance(c.Before), command)
			return leanAnswered(t, p, err)
		})
	}
}

func TestLeanContractFis1Return(t *testing.T) {
	type in struct {
		Before, Base, Remaining []int64
		Source                  *leanPosting
		Quantity                int64
	}
	leancontract.Replay(t, "fis1/ledger-return", func(c in) leanAnswer {
		p, err := ReturnByQuantity(leanBalance(c.Before), *c.Source.posting(), leanBalance(c.Base),
			leanBalance(c.Remaining), c.Quantity)
		return leanAnswered(t, p, err)
	})
}

func TestLeanContractFis1Movement(t *testing.T) {
	type in struct {
		Posting, Original *leanPosting
	}
	leancontract.Replay(t, "fis1/ledger-movement", func(c in) bool {
		return c.Posting.posting().ValidStockMovement(c.Original.posting())
	})
}
