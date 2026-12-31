package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/agreement/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp5Agreement.lean; products and vouchers are read as in
// lean_access_contract_test.go.

func TestLeanEmp5AgreementProposal(t *testing.T) {
	type in struct {
		From, Until int64
		Terms       []struct {
			Product int
			Price   int64
		}
	}
	codes := map[error]string{domain.ErrWindowInvalid: "WINDOW", domain.ErrTermsRequired: "TERMS",
		domain.ErrProductInvalid: "PRODUCT",
		domain.ErrPriceInvalid:   "PRICE", domain.ErrTermDuplicate: "DUPLICATE"}
	leancontract.Replay(t, "emp5/agreement-proposal", func(c in) string {
		var terms []domain.Term
		for _, term := range c.Terms {
			product := leanProducts[term.Product]
			terms = append(terms, domain.Term{Product: product[0], Unit: product[1], PriceMilliBRL: term.Price})
		}
		agreement, err := domain.Propose(time.Unix(c.From, 0), time.Unix(c.Until, 0), terms)
		if err != nil {
			return codes[err]
		}
		if agreement.State() != domain.Proposed || agreement.Revision() != 1 || len(agreement.Terms()) != len(terms) {
			t.Errorf("%+v opened as %s, revision %d", c, agreement.State(), agreement.Revision())
		}
		return ""
	})
}

func leanVoucherBack(product int, v domain.Voucher) leanVoucher {
	return leanVoucher{Status: v.State(), Product: product, MaxQuantity: v.MaxQuantityMilli(), MaxTotal: v.MaxCentavos(),
		ValidUntil: v.ValidUntil().Unix(), Attempts: v.FailedAttempts()}
}

func TestLeanEmp5VoucherIssue(t *testing.T) {
	type in struct {
		Product               int
		MaxQuantity, MaxTotal int64
		Until, Now            int64
	}
	leancontract.Replay(t, "emp5/voucher-issue", func(c in) *leanVoucher {
		product := leanProducts[c.Product]
		voucher, err := domain.Issue(product[0], product[1], c.MaxQuantity, c.MaxTotal, time.Unix(c.Until, 0),
			time.Unix(c.Now, 0))
		if err != nil {
			return nil
		}
		back := leanVoucherBack(c.Product, voucher)
		return &back
	})
}

func TestLeanEmp5VoucherLife(t *testing.T) {
	type in struct {
		Voucher leanVoucher
		Acts    []struct {
			Kind                 string
			Product              int
			Quantity, Price, Now int64
		}
	}
	type out struct {
		Voucher leanVoucher
		Paid    []int64
	}
	leancontract.Replay(t, "emp5/voucher-life", func(c in) out {
		voucher, answer := c.Voucher.voucher(), out{Paid: []int64{}}
		for _, act := range c.Acts {
			next, err := voucher, error(nil)
			switch act.Kind {
			case "REDEEM":
				product, total := leanProducts[act.Product], domain.TotalCentavos(act.Quantity, act.Price)
				if err = voucher.Consume(product[0], product[1], act.Quantity, total, time.Unix(act.Now, 0)); err == nil {
					// The store keeps the voucher as redeemed with the amount of the receipt.
					next = domain.VoucherOf(domain.Redeemed, domain.VoucherProduct(voucher.Product(), voucher.Unit()),
						domain.VoucherLimits(voucher.MaxQuantityMilli(), voucher.MaxCentavos()),
						domain.VoucherValidUntil(voucher.ValidUntil()),
						domain.VoucherAttempts(voucher.FailedAttempts()))
					answer.Paid = append([]int64{total}, answer.Paid...)
				}
			case "REFUSED":
				next, err = voucher.Attempt()
			case "CANCEL":
				next, err = voucher.Cancel()
			}
			switch {
			case err == nil:
				voucher = next
			case act.Kind != "REDEEM" && !errors.Is(err, domain.ErrAuthorizationTransitionRefused):
				t.Errorf("%+v: %v", act, err)
			}
		}
		answer.Voucher = leanVoucherBack(c.Voucher.Product, voucher)
		return answer
	})
}
