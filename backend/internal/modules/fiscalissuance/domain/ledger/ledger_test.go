package ledger

import (
	"errors"
	"math"
	"math/big"
	"testing"
)

func post(t testing.TB, before Balance, cmd Command) Posting {
	t.Helper()
	p, err := Apply(before, cmd)
	if err != nil {
		t.Fatalf("apply %s: %v", cmd.Kind, err)
	}
	if p.Kind != cmd.Kind || p.Before != before ||
		p.After.QuantityMilli != before.QuantityMilli+p.QuantityDeltaMilli ||
		p.After.ValueCentavos != before.ValueCentavos+p.ValueDeltaCentavos {
		t.Fatalf("inconsistent posting: %+v", p)
	}
	return p
}

func refuse(t testing.TB, before Balance, cmd Command, want error) {
	t.Helper()
	p, err := Apply(before, cmd)
	if !errors.Is(err, want) || p != (Posting{}) {
		t.Fatalf("apply %s: got %+v %v, want no posting and %v", cmd.Kind, p, err, want)
	}
}

// BUC-FIS-LED-01, including the existing VAL-32 receipt and issue.
func TestMerchandiseAndOperatingCosts(t *testing.T) {
	before := Balance{100_000, 60_000}
	for _, tc := range []struct {
		cmd                              Command
		after                            Balance
		revenue, cost, expense, variance int64
	}{
		{Command{Kind: Purchase, QuantityMilli: 50_000, AmountCentavos: 33_000}, Balance{150_000, 93_000}, 0, 0, 0, 0},
		{Command{Kind: Sale, QuantityMilli: 30_000, AmountCentavos: 25_000}, Balance{120_000, 74_400}, 25_000, 18_600, 0, 0},
		{Command{Kind: Withdrawal, QuantityMilli: 20_000}, Balance{100_000, 62_000}, 0, 0, 12_400, 0},
		{Command{Kind: Expense, AmountCentavos: 2_500}, Balance{100_000, 62_000}, 0, 0, 2_500, 0},
		{Command{Kind: Count, QuantityMilli: 90_000}, Balance{90_000, 55_800}, 0, 0, 0, -6_200},
		{Command{Kind: Count, QuantityMilli: 90_000}, Balance{90_000, 55_800}, 0, 0, 0, 0},
		{Command{Kind: Count, QuantityMilli: 92_000, AmountCentavos: 1_500}, Balance{92_000, 57_300}, 0, 0, 0, 1_500},
		{Command{Kind: Count}, Balance{}, 0, 0, 0, -57_300},
	} {
		p := post(t, before, tc.cmd)
		if p.After != tc.after || p.RevenueCentavos != tc.revenue || p.CostCentavos != tc.cost ||
			p.ExpenseCentavos != tc.expense || p.AdjustmentCentavos != tc.variance {
			t.Fatalf("unexpected stock or double posting: %+v", p)
		}
		before = p.After
	}
}

func TestRoundedCostConservesResidual(t *testing.T) {
	for _, tc := range []struct {
		before         Balance
		quantity, cost int64
	}{
		{Balance{100_000, 10_001}, 30_000, 3_000},
		{Balance{2, 1}, 1, 1},
		{Balance{3, 1}, 1, 0},
		{Balance{1_000_000_000, 1_000_000_000_000}, 999_999_999, 999_999_999_000},
	} {
		first := post(t, tc.before, Command{Kind: Withdrawal, QuantityMilli: tc.quantity})
		last := post(t, first.After, Command{Kind: Withdrawal, QuantityMilli: first.After.QuantityMilli})
		if first.ExpenseCentavos != tc.cost || first.ExpenseCentavos+last.ExpenseCentavos != tc.before.ValueCentavos ||
			last.After != (Balance{}) {
			t.Fatalf("residual lost: %+v then %+v", first, last)
		}
	}
}

func TestReturnAfterRevaluation(t *testing.T) {
	sale := post(t, Balance{3, 10}, Command{Kind: Sale, QuantityMilli: 2, AmountCentavos: 95})
	later := post(t, sale.After, Command{Kind: Purchase, QuantityMilli: 1, AmountCentavos: 1_000})
	ret := post(t, later.After, Command{Kind: Return, Original: &sale})
	if ret.After != (Balance{4, 1_010}) || ret.CostCentavos != -7 || ret.RevenueCentavos != -95 ||
		ret.ExpenseCentavos != 0 || ret.AdjustmentCentavos != 0 {
		t.Fatalf("return repriced or counted as a second cost: %+v", ret)
	}
	refuse(t, later.After, Command{Kind: Reversal, Original: &sale}, ErrStale)
	refuse(t, Balance{1_000_000_000, 1}, Command{Kind: Return, Original: &sale}, ErrInvalid)
	refuse(t, Balance{1, 1_000_000_000_000}, Command{Kind: Return, Original: &sale}, ErrInvalid)
	refuse(t, ret.After, Command{Kind: Reversal, Original: &ret}, ErrInvalid)
}

func TestReverseOneOriginalExactly(t *testing.T) {
	for _, cmd := range []Command{
		{Kind: Purchase, QuantityMilli: 7, AmountCentavos: 241},
		{Kind: Sale, QuantityMilli: 5, AmountCentavos: 197},
		{Kind: Withdrawal, QuantityMilli: 3},
		{Kind: Count, QuantityMilli: 9, AmountCentavos: 22},
		{Kind: Count, QuantityMilli: 2},
		{Kind: Expense, AmountCentavos: 91},
	} {
		p := post(t, Balance{5, 101}, cmd)
		rev := post(t, p.After, Command{Kind: Reversal, Original: &p})
		if rev.After != p.Before || rev.RevenueCentavos != -p.RevenueCentavos || rev.CostCentavos != -p.CostCentavos ||
			rev.ExpenseCentavos != -p.ExpenseCentavos || rev.AdjustmentCentavos != -p.AdjustmentCentavos {
			t.Fatalf("reversal mismatch: %+v %+v", p, rev)
		}
		refuse(t, rev.After, Command{Kind: Reversal, Original: &rev}, ErrInvalid)
		if cmd.Kind != Sale {
			refuse(t, p.After, Command{Kind: Return, Original: &p}, ErrInvalid)
		}
		if cmd.Kind != Expense {
			refuse(t, Balance{10, 999}, Command{Kind: Reversal, Original: &p}, ErrStale)
		}
	}
}

func TestRejectInvalidInputsWithoutPosting(t *testing.T) {
	valid := Balance{10, 10}
	sale := post(t, valid, Command{Kind: Sale, QuantityMilli: 1, AmountCentavos: 1})
	for _, b := range []Balance{
		{0, 1}, {-1, 1}, {1, -1}, {1_000_000_001, 1}, {1, 1_000_000_000_001},
		{math.MaxInt64, math.MinInt64},
	} {
		refuse(t, b, Command{Kind: Withdrawal, QuantityMilli: 1}, ErrInvalid)
	}
	for _, cmd := range []Command{
		{}, {Kind: "PAYMENT", AmountCentavos: 1}, {Kind: "sale", QuantityMilli: 1, AmountCentavos: 1},
		{Kind: Purchase, QuantityMilli: 1}, {Kind: Purchase, AmountCentavos: 1},
		{Kind: Purchase, QuantityMilli: 1_000_000_000, AmountCentavos: 1},
		{Kind: Purchase, QuantityMilli: 1, AmountCentavos: 1_000_000_000_000},
		{Kind: Purchase, QuantityMilli: math.MaxInt64, AmountCentavos: math.MaxInt64},
		{Kind: Sale, AmountCentavos: 1}, {Kind: Sale, QuantityMilli: 1},
		{Kind: Sale, QuantityMilli: -1, AmountCentavos: 1},
		{Kind: Sale, QuantityMilli: 1, AmountCentavos: -1},
		{Kind: Sale, QuantityMilli: 1, AmountCentavos: 1_000_000_000_001},
		{Kind: Sale, QuantityMilli: 1, AmountCentavos: 1, Original: &sale},
		{Kind: Withdrawal}, {Kind: Withdrawal, QuantityMilli: 1, AmountCentavos: 2},
		{Kind: Count, QuantityMilli: -1}, {Kind: Count, QuantityMilli: 11},
		{Kind: Count, QuantityMilli: 10, AmountCentavos: 1}, {Kind: Count, QuantityMilli: 9, AmountCentavos: 1},
		{Kind: Count, QuantityMilli: 11, AmountCentavos: 1_000_000_000_000},
		{Kind: Expense}, {Kind: Expense, QuantityMilli: 1, AmountCentavos: 1},
		{Kind: Return}, {Kind: Reversal}, {Kind: Reversal, Original: &Posting{}},
		{Kind: Return, Original: &sale, QuantityMilli: 1}, {Kind: Reversal, Original: &sale, AmountCentavos: 1},
	} {
		refuse(t, valid, cmd, ErrInvalid)
	}
	refuse(t, valid, Command{Kind: Sale, QuantityMilli: 11, AmountCentavos: 5}, ErrInsufficientStock)
	refuse(t, Balance{}, Command{Kind: Withdrawal, QuantityMilli: 1}, ErrInsufficientStock)
}

func TestRejectInconsistentOriginal(t *testing.T) {
	sale := post(t, Balance{10, 20}, Command{Kind: Sale, QuantityMilli: 3, AmountCentavos: 4})
	for _, change := range []func(*Posting){
		func(p *Posting) { p.Before.QuantityMilli++ },
		func(p *Posting) { p.After.ValueCentavos = -1 },
		func(p *Posting) { p.After.ValueCentavos++ },
		func(p *Posting) { p.CostCentavos++ },
		func(p *Posting) { p.RevenueCentavos = 0 },
		func(p *Posting) { p.ExpenseCentavos++ },
		func(p *Posting) { p.AdjustmentCentavos++ },
		func(p *Posting) { p.ValueDeltaCentavos = math.MinInt64 },
		func(p *Posting) { p.QuantityDeltaMilli = math.MinInt64 },
		func(p *Posting) { p.Kind = Reversal },
	} {
		bad := sale
		change(&bad)
		refuse(t, sale.After, Command{Kind: Return, Original: &bad}, ErrInvalid)
		refuse(t, sale.After, Command{Kind: Reversal, Original: &bad}, ErrInvalid)
	}
}

func TestConcurrentReturnCalculationsLeaveStoredPostingUnchanged(t *testing.T) {
	original := post(t, Balance{12, 120}, Command{Kind: Sale, QuantityMilli: 3, AmountCentavos: 40})
	snapshot := original
	for range 32 {
		t.Run("independent reader", func(t *testing.T) {
			t.Parallel()
			p := post(t, Balance{80, 300}, Command{Kind: Return, Original: &original})
			if p.After != (Balance{83, 330}) || p.RevenueCentavos != -40 || p.CostCentavos != -30 || original != snapshot {
				t.Fatal("shared state or incorrect compensation")
			}
		})
	}
}

// Check the bounded implementation against an independent arbitrary-precision oracle.
func FuzzIssueMatchesRationalCost(f *testing.F) {
	for _, v := range [][3]uint64{
		{1, 0, 1}, {2, 1, 1}, {3, 100, 2}, {999_999_997, 999_999_999_999, 999_999_990},
		{1_000_000_000, 1_000_000_000_000, 1_000_000_000},
	} {
		f.Add(v[0], v[1], v[2])
	}
	f.Fuzz(func(t *testing.T, quantity, amount, issued uint64) {
		q := int64(min(quantity, 1_000_000_000))
		v := int64(min(amount, 1_000_000_000_000))
		x := int64(min(issued, 1_000_000_000))
		if q == 0 || x == 0 || x > q {
			return
		}
		p := post(t, Balance{q, v}, Command{Kind: Sale, QuantityMilli: x, AmountCentavos: 1})
		num := new(big.Int).Mul(big.NewInt(v), big.NewInt(x))
		num.Add(num, big.NewInt(q/2))
		want := num.Quo(num, big.NewInt(q)).Int64()
		if p.CostCentavos != want || p.After != (Balance{q - x, v - want}) {
			t.Fatalf("expected cost %d, got %+v", want, p)
		}
	})
}

func BenchmarkSale(b *testing.B) {
	before := Balance{999_999_997, 999_999_999_999}
	cmd := Command{Kind: Sale, QuantityMilli: 876_543_210, AmountCentavos: 900_000_000_000}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Apply(before, cmd); err != nil {
			b.Fatal(err)
		}
	}
}

func TestServiceRevenueAndCompensationNeverChangeStock(t *testing.T) {
	balance := Balance{50, 80}
	service := post(t, balance, Command{Kind: Service, AmountCentavos: 7_500})
	if service != (Posting{Kind: Service, Before: balance, After: balance, RevenueCentavos: 7_500}) {
		t.Fatalf("unexpected service effect: %+v", service)
	}
	changed := Balance{20, 32}
	for _, kind := range []Kind{Return, Reversal} {
		reversed := post(t, changed, Command{Kind: kind, Original: &service})
		if reversed != (Posting{Kind: kind, Before: changed, After: changed, RevenueCentavos: -7_500}) {
			t.Fatalf("unexpected service compensation: %+v", reversed)
		}
	}
	for _, cmd := range []Command{
		{Kind: Service}, {Kind: Service, AmountCentavos: -1},
		{Kind: Service, AmountCentavos: 1, QuantityMilli: 1},
		{Kind: Service, AmountCentavos: 1, Original: &service},
	} {
		refuse(t, balance, cmd, ErrInvalid)
	}
	service.CostCentavos = 1
	refuse(t, balance, Command{Kind: Return, Original: &service}, ErrInvalid)
}
