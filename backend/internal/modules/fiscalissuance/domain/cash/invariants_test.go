package cash

import "testing"

// Follow a partial payment and its exact return. Count only signed cash
// effects, even when a statement match repeats an original amount.
func trace(t *testing.T, kind, dir, opposite string, face, amount, returned int64) {
	t.Helper()
	a := Account{Kind: kind, Face: face, Revision: 1}
	settled := Event{Kind: "SETTLE", Method: "PIX", Direction: dir, Amount: amount, Digest: reference}
	refund := Event{Kind: "REFUND", Method: "TRANSFER", Direction: opposite, Amount: returned, Digest: another}
	var net int64
	record := func(c Command, want Event) {
		t.Helper()
		c.Revision = a.Revision
		result(t, a, c, want, nil)
		a.Revision++
		switch want.Kind {
		case "SETTLE", "REFUND":
			a.Unmatched++
		case "MATCH":
			a.Unmatched--
			return
		case "REVERSE":
			if !c.Original.Matched {
				a.Unmatched--
			}
		}
		if want.Direction == "IN" {
			net += want.Amount
		} else {
			net -= want.Amount
		}
		a.Paid = net
		if dir == "OUT" {
			a.Paid = -net
		}
		if a.Paid < 0 || a.Paid > face {
			t.Fatal("net payment outside original face")
		}
	}
	check := func(due, paid, balance, unmatched int64, direction, state string) {
		t.Helper()
		p, err := a.Position()
		if err != nil || a.Paid != paid || a.Unmatched != unmatched || p != (Position{due, balance, direction, state}) {
			t.Fatalf("%s inconsistent position at revision %d: %+v, %v", kind, a.Revision, p, err)
		}
	}
	check(face, 0, face, 0, dir, "OPEN")
	record(Command{Kind: "SETTLE", Amount: amount, Method: "PIX", Digest: reference}, settled)
	state := "PARTIAL"
	if amount == face {
		state = "SETTLED"
	}
	check(face, amount, face-amount, 1, dir, state)
	a.Corrected = true
	a.Revision++
	check(0, amount, amount, 1, opposite, "OVERPAID")
	record(Command{Kind: "REFUND", Amount: returned, Method: "TRANSFER", Digest: another}, refund)
	if returned == amount {
		check(0, 0, 0, 2, dir, "CANCELLED")
	} else {
		check(0, amount-returned, amount-returned, 2, opposite, "OVERPAID")
	}
	// Both original flows remain matchable even after the source correction.
	for _, o := range []*Event{&settled, &refund} {
		record(Command{Kind: "MATCH", Original: o, Amount: o.Amount, Direction: o.Direction, Digest: o.Digest},
			Event{Kind: "MATCH", Amount: o.Amount, Direction: o.Direction, Method: o.Method})
		o.Matched = true
	}
	result(t, a, Command{Kind: "REVERSE", Original: &settled, Revision: a.Revision}, Event{}, ErrConflict)
	record(Command{Kind: "REVERSE", Original: &refund}, Event{Kind: "REVERSE", Amount: returned, Method: "TRANSFER", Direction: dir})
	check(0, amount, amount, 0, opposite, "OVERPAID")
	// Paid equals the pre-refund amount again, but revision 3 is stale.
	result(t, a, Command{Kind: "REVERSE", Original: &settled, Revision: 3}, Event{}, ErrConflict)
	record(Command{Kind: "REVERSE", Original: &settled}, Event{Kind: "REVERSE", Amount: amount, Method: "PIX", Direction: opposite})
	check(0, 0, 0, 0, dir, "CANCELLED")
}

func TestConservationAcrossDirections(t *testing.T) {
	for _, origin := range [][3]string{{"SALE", "IN", "OUT"}, {"SERVICE", "IN", "OUT"}, {"PURCHASE", "OUT", "IN"}, {"EXPENSE", "OUT", "IN"}} {
		t.Run(origin[0], func(t *testing.T) {
			t.Parallel()
			for face := int64(1); face <= 9; face++ {
				for paid := int64(1); paid <= face; paid++ {
					for refund := int64(1); refund <= paid; refund++ {
						trace(t, origin[0], origin[1], origin[2], face, paid, refund)
					}
				}
			}
			trace(t, origin[0], origin[1], origin[2], ceiling, ceiling, ceiling)
			trace(t, origin[0], origin[1], origin[2], ceiling, ceiling-1, 1)
		})
	}
}

func FuzzNetPaymentConservation(f *testing.F) {
	f.Add(uint64(0), uint64(0), uint64(0))
	f.Add(uint64(ceiling-1), uint64(ceiling-2), uint64(1))
	f.Fuzz(func(t *testing.T, rawFace, rawPaid, rawRefund uint64) {
		face := 1 + rawFace%ceiling
		paid := 1 + rawPaid%face
		refund := 1 + rawRefund%paid
		trace(t, "SALE", "IN", "OUT", int64(face), int64(paid), int64(refund))
		trace(t, "PURCHASE", "OUT", "IN", int64(face), int64(paid), int64(refund))
	})
}
