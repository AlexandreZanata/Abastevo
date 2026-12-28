package domain

import "testing"

func TestBudgetRoundsOnlyOnceAndRejectsUntrustedInputs(t *testing.T) {
	q := Quote{State: "SP", Fuel: "ETHANOL", Start: "2026-01-04", End: "2026-01-10", Count: 2, Numerator: 10001, Denominator: 2}
	if q.DisplayMean() != "5.001" {
		t.Fatal("display amount must be rounded independently")
	}
	for litres, want := range map[int]int64{1: 500, 10: 5001, 1000: 500050} {
		b, err := q.Budget(litres)
		if err != nil || b.Cents != want {
			t.Fatalf("%d litres = %+v %v", litres, b, err)
		}
	}
	for _, n := range []int{-1, 0, 1001} {
		if _, err := q.Budget(n); err == nil {
			t.Fatal("invalid litres")
		}
	}
	for _, bad := range []func(*Quote){func(x *Quote) { x.Fuel = "=formula" }, func(x *Quote) { x.State = "XX" }, func(x *Quote) { x.Start = "" }, func(x *Quote) { x.End = "2026-01-11" }, func(x *Quote) { x.Count = 0 }, func(x *Quote) { x.Denominator = 0 }, func(x *Quote) { x.Numerator = 1 << 62 }} {
		v := q
		bad(&v)
		if _, err := v.Budget(10); err == nil {
			t.Fatal("invalid quote")
		}
	}
}
