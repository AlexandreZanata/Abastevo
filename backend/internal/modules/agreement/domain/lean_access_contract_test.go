package domain_test

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/agreement/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/AccessAgreement.lean: times are seconds.

func TestLeanAccessAgreementMove(t *testing.T) {
	type in struct{ From, To domain.State }
	now := time.Unix(1000, 0)
	moves := map[domain.State]func(domain.Agreement) (domain.Agreement, error){
		domain.Active:    func(a domain.Agreement) (domain.Agreement, error) { return a.Accept(now) },
		domain.Declined:  func(a domain.Agreement) (domain.Agreement, error) { return a.Decline(now) },
		domain.Suspended: func(a domain.Agreement) (domain.Agreement, error) { return a.Suspend(now) },
		domain.Ended:     func(a domain.Agreement) (domain.Agreement, error) { return a.End(now) },
	}
	leancontract.Replay(t, "access/agreement-move", func(c in) bool {
		next, err := moves[c.To](domain.AgreementOf(c.From))
		return err == nil && next.State() == c.To && next.Revision() == 2
	})
}

func TestLeanAccessAgreementUsable(t *testing.T) {
	type in struct {
		State            domain.State
		From, Until, Now int64
	}
	leancontract.Replay(t, "access/agreement-usable", func(c in) bool {
		return domain.AgreementOf(c.State, domain.WithWindow(time.Unix(c.From, 0), time.Unix(c.Until, 0))).Usable(time.Unix(c.Now, 0))
	})
}

type leanVoucher struct {
	Status                domain.VoucherState
	Product               int
	MaxQuantity, MaxTotal int64
	ValidUntil            int64
	Attempts              int
}

// The model numbers each product with its unit.
var leanProducts = map[int][2]string{1: {"DIESEL_S10", "L"}, 2: {"ETHANOL", "L"}, 3: {"DIESEL_S10", "M3"}}

func (v leanVoucher) voucher() domain.Voucher {
	product := leanProducts[v.Product]
	return domain.VoucherOf(v.Status, domain.VoucherProduct(product[0], product[1]), domain.VoucherLimits(v.MaxQuantity, v.MaxTotal),
		domain.VoucherValidUntil(time.Unix(v.ValidUntil, 0)), domain.VoucherAttempts(v.Attempts))
}

func TestLeanAccessVoucherConsume(t *testing.T) {
	type in struct {
		Voucher              leanVoucher
		Product              int
		Quantity, Total, Now int64
	}
	leancontract.Replay(t, "access/voucher-consume", func(c in) string {
		product := leanProducts[c.Product]
		err := c.Voucher.voucher().Consume(product[0], product[1], c.Quantity, c.Total, time.Unix(c.Now, 0))
		if err != nil && domain.ErrorCode(err) == "" {
			t.Fatal(err)
		}
		return domain.ErrorCode(err)
	})
}
