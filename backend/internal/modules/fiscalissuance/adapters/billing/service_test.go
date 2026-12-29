package billing

import "testing"

// The final retained slot may be settled or replayed. Starting the 33rd
// checkout would make its own subscription impossible to reconcile.
func TestSalesRequireAnAvailableReconciliationSlot(t *testing.T) {
	for _, tc := range []struct {
		sales bool
		used  int
		want  bool
	}{{true, 0, true}, {true, 31, true}, {true, 32, false}, {true, 33, false}, {false, 0, false}} {
		s := Service{sales: tc.sales}
		if got := s.acceptsNewCheckout(tc.used); got != tc.want {
			t.Errorf("sales=%v used=%d got=%v", tc.sales, tc.used, got)
		}
	}
}
