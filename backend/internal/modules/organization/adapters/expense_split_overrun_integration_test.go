//go:build integration

package adapters_test

import "testing"

// B-BR-EMP-791, 802 and 806 together: an exception counts what each line
// receives after a split, and a split passes no line even while the company
// allows exceptions.
func TestBudgetExceptionsWithASplitExpense(t *testing.T) {
	x := overruns(t, "1000000")
	s := splitFixture{levelsFixture: x.levelsFixture, owner: x.owner, finance: x.finance}
	x.rule(t, 0, true, "0")
	vehicle, north := x.vehicle.AssetID, s.truck(t, "Truck north", "NOR1T01", true)
	recorded, received := s.line(t, "ASSET", vehicle, "4000"), s.line(t, "ASSET", north, "4000")
	except := func(amount string, over int) string {
		t.Helper()
		id := x.underReview(t, x.owner, amount, amount)
		approve := x.decision(t, "APPROVE", 2)
		offer := x.refused(t, x.finance, expenseDecision(id), approve)
		x.call(t, x.finance, expenseDecision(id), excepted(t, approve, 1, passed(recorded, over)), 200, "", "")
		if lines := offer["budget"].(map[string]any)["lines"].([]any); len(lines) != 1 {
			t.Fatal("lines of the refusal", lines)
		}
		return id
	}
	total := func(when, all, here, there string) {
		t.Helper()
		s.consumes(t, when, map[string]string{x.line: all, recorded: here, received: there})
	}
	first := except("6000", 2000)
	total("approved as an exception", "6000", "6000", "0")
	s.save(t, x.finance, first, splitBody(t, 0, "ASSET", vehicle, "3000", north, "3000"), 200, "")
	total("divided", "6000", "3000", "3000")

	// Only the part that stayed counts, so the second cost passes by less.
	second := except("5003", 4003)
	total("a second exception", "11003", "8003", "3000")
	s.save(t, x.finance, second, splitBody(t, 0, "ASSET", vehicle, "4002", north, "1001"), 409, "BUDGET_EXCEEDED")
	total("refused split", "11003", "8003", "3000")
	s.save(t, x.finance, second, splitBody(t, 0, "ASSET", vehicle, "4003", north, "1000"), 200, "")
	total("divided up to the limit", "11003", "7003", "4000")
	if items, _ := x.exceptions(t, recorded, map[string]any{}); len(items) != 2 {
		t.Fatal("exceptions of the recorded vehicle", items)
	}
	if items, _ := x.exceptions(t, received, map[string]any{}); len(items) != 0 {
		t.Fatal("exceptions of the other vehicle", items)
	}
}
