package cash

import (
	"strconv"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The accounts, commands and answers are the ones of lean_fis1_contract_test.go.
func TestLeanContractAdjustedAccount(t *testing.T) {
	type out struct {
		Position       []string
		Settle, Refund []leanAnswer
	}
	leancontract.Replay(t, "fis3/adjusted-account", func(c struct {
		Account leanAccount
		Amounts []int64
	}) out {
		a := c.Account.account()
		p, err := a.Position()
		o := out{Position: []string{p.State, p.Direction, strconv.FormatInt(p.Due, 10), strconv.FormatInt(p.Balance, 10)}}
		if err != nil {
			o.Position = []string{leanRefusal(t, err)}
		}
		for _, amount := range c.Amounts {
			for kind, answers := range map[string]*[]leanAnswer{"SETTLE": &o.Settle, "REFUND": &o.Refund} {
				e, err := Apply(a, Command{Kind: kind, Method: "PIX", Digest: leanDigest(7), Amount: amount, Revision: a.Revision})
				*answers = append(*answers, leanAnswered(t, e, err))
			}
		}
		return o
	})
}

func TestLeanContractDividedCheck(t *testing.T) {
	for _, model := range []string{"fis3/divided-check", "fis3/opening-cash-account"} {
		leancontract.Replay(t, model, func(c struct {
			Account leanAccount
			Command leanCommand
		}) leanAnswer {
			e, err := Apply(c.Account.account(), c.Command.command())
			return leanAnswered(t, e, err)
		})
	}
}
