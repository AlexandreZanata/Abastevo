package settlement

import (
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanMonth struct {
	Days, Gap                       int64
	Snapshot, Invoice, Paid, Linked bool
	Adjustment                      string
}

// leanFacts writes the signed facts of the months that arrived. The first
// month starts at 1000050, inside the reservation made at 1000000.
func leanFacts(months []leanMonth) (facts []Fact, starts []int64) {
	base := Fact{Valid: true, Plan: "STARTER", Amount: 29990, Subscription: "sub", Customer: "customer"}
	checkout := base
	checkout.Type, checkout.EventID, checkout.ClientReference, checkout.Session = checkoutType, "checkout", "ref",
		"session"
	checkout.Invoice, checkout.Status, checkout.CreatedUnix = "invoice0", "complete", 1000060
	facts = append(facts, checkout)
	end := int64(1000050)
	for i, m := range months {
		id := fmt.Sprint(i)
		start := end + m.Gap
		end = start + m.Days*86400
		starts = append(starts, start)
		term := base
		term.Invoice, term.StartUnix, term.EndUnix = "invoice"+id, start, end
		if m.Snapshot {
			f := term
			f.Type, f.EventID, f.Status, f.CreatedUnix = "customer.subscription.updated", "snapshot"+id, "active", start+20
			facts = append(facts, f)
		}
		if m.Invoice {
			f := term
			f.Type, f.EventID, f.Status, f.CreatedUnix, f.PaidUnix, f.Initial = paidType, "paid"+id, "paid", start+15,
				start+10, i == 0
			if !m.Paid {
				f.Type, f.Status, f.PaidUnix = failedType, "open", 0
			}
			facts = append(facts, f)
		}
		if !m.Linked {
			continue
		}
		payment := Fact{Valid: true, Type: paymentType, EventID: "payment" + id, Plan: base.Plan, Amount: base.Amount,
			Invoice:       term.Invoice,
			PaymentIntent: "intent" + id, Status: "paid", CreatedUnix: start + 16}
		facts = append(facts, payment)
		later := Fact{Valid: true, PaymentIntent: payment.PaymentIntent, Charge: "charge" + id, Amount: base.Amount,
			CreatedUnix: start + 18}
		switch m.Adjustment {
		case "PART_REFUND":
			later.Type, later.EventID, later.Refunded = refundType, "refund"+id, 100
		case "OPEN":
			later.Type, later.EventID, later.Dispute, later.Status, later.Disputed = "charge.dispute.created",
				"dispute"+id, "dispute"+id, "needs_response", true
		case "LOST":
			later.Type, later.EventID, later.Dispute, later.Status, later.Disputed = "charge.dispute.closed",
				"dispute"+id, "dispute"+id, "lost", true
		case "WON":
			later.Type, later.EventID, later.Dispute, later.Status = "charge.dispute.closed", "dispute"+id, "dispute"+id, "won"
		default:
			continue
		}
		facts = append(facts, later)
	}
	// Another customer of the same merchant never changes the answer.
	return append(facts, Fact{Valid: true, Type: refundType, EventID: "unrelated", PaymentIntent: "unrelated",
		Charge: "unrelated",
		Amount: base.Amount, Refunded: base.Amount, CreatedUnix: 1000070}), starts
}

func TestLeanContractFis1Chain(t *testing.T) {
	type in struct {
		Months []leanMonth
		Into   int64
	}
	leancontract.Replay(t, "fis1/billing-chain", func(c in) []int64 {
		facts, starts := leanFacts(c.Months)
		now := starts[len(starts)-1] + c.Into
		answer := []int64{}
		// The provider guarantees no order: read the facts both ways.
		for round := range 2 {
			state, start, end := ResolveTerm(now, 1000000, "ref", "STARTER", 29990, facts)
			got := []int64{}
			switch state {
			case Active:
				got = append(got, start-starts[0], end-starts[0])
			case Review:
				if start != 0 || end != 0 {
					t.Errorf("a review answers a term: %d to %d", start, end)
				}
			default:
				t.Errorf("unexpected state %s for %+v", state, c)
			}
			if round == 1 && fmt.Sprint(got) != fmt.Sprint(answer) {
				t.Errorf("the order of the facts changes the answer for %+v", c)
			}
			answer = got
			for i, j := 0, len(facts)-1; i < j; i, j = i+1, j-1 {
				facts[i], facts[j] = facts[j], facts[i]
			}
		}
		return answer
	})
}
