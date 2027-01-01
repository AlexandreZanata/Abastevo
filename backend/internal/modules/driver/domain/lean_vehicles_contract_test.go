package domain

import (
	"errors"
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

var leanWindow = Window{Owner: "me", Vehicle: "car", Currency: "BRL", FromMillis: 1_000, ToMillis: 2_000}

func leanWindowOf(here bool) Window {
	window := leanWindow
	if !here {
		window.ToMillis++
	}
	return window
}

func leanRefused(t *testing.T, err error) bool {
	t.Helper()
	if err != nil && !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	return err != nil
}

func TestLeanVehiclesWorkEarned(t *testing.T) {
	leancontract.Replay(t, "vehicles/work-earned", func(slip Earnings) *int64 {
		earned, err := slip.Earned()
		if leanRefused(t, err) {
			return nil
		}
		return &earned
	})
}

func TestLeanVehiclesWorkViews(t *testing.T) {
	type in struct {
		Earned []int64
		Cash   []CashMovement
	}
	type out struct{ Earned, Bank, Cash, Wallet int64 }
	leancontract.Replay(t, "vehicles/work-views", func(c in) *out {
		seen, err := Views(c.Earned, c.Cash)
		if leanRefused(t, err) {
			return nil
		}
		return &out{seen.Earned, seen.Received["BANK"], seen.Received["CASH"], seen.Received["WALLET"]}
	})
}

type leanCost struct {
	ID     string
	Amount int64
	Here   bool
}

func leanCosts(costs []leanCost) []Cost {
	out := []Cost{}
	for _, c := range costs {
		out = append(out, Cost{ID: c.ID, Amount: c.Amount, Window: leanWindowOf(c.Here)})
	}
	return out
}

func TestLeanVehiclesWorkResult(t *testing.T) {
	type in struct {
		Earned     int64
		SameWindow bool `json:"same_window"`
		Complete   bool
		Costs      []leanCost
		Estimates  []leanCost
	}
	type out struct {
		Recorded, Modeled *int64
		Missing           string
	}
	leancontract.Replay(t, "vehicles/work-result", func(c in) *out {
		var estimates []Cost
		if c.Estimates != nil {
			estimates = leanCosts(c.Estimates)
		}
		costs := leanCosts(c.Costs)
		got, err := Result(c.Earned, leanWindowOf(c.SameWindow), leanWindow, costs, c.Complete, estimates, nil, nil)
		if leanRefused(t, err) {
			return nil
		}
		return &out{got.Recorded, got.Modeled, got.Unknown}
	})
}

func TestLeanVehiclesWorkReserve(t *testing.T) {
	type in struct {
		Reserves []struct {
			ID     string
			Amount *int64
		}
		Actual []leanCost
		Links  [][2]string
	}
	type out struct {
		Additional *int64
		Actual     int64
		Missing    string
	}
	leancontract.Replay(t, "vehicles/work-reserve", func(c in) *out {
		var reserves []Reserve
		for _, r := range c.Reserves {
			reserves = append(reserves, Reserve{ID: r.ID, Amount: r.Amount, Window: leanWindow})
		}
		var links []ReserveReplacement
		for _, l := range c.Links {
			links = append(links, ReserveReplacement{ReserveID: l[0], ActualID: l[1]})
		}
		got, err := ReconcileReserves(leanWindow, reserves, leanCosts(c.Actual), links)
		if leanRefused(t, err) {
			return nil
		}
		return &out{got.AdditionalModeled, got.ActualRecorded, got.Unknown}
	})
}

func TestLeanVehiclesWorkAllocate(t *testing.T) {
	type in struct {
		Source int64
		Parts  []struct {
			ID     string
			Weight int64
		}
	}
	leancontract.Replay(t, "vehicles/work-allocate", func(c in) map[string]int64 {
		var weights []Weight
		for _, p := range c.Parts {
			weights = append(weights, Weight{ID: p.ID, Value: p.Weight})
		}
		got, err := Allocate(&c.Source, weights)
		if err != nil {
			t.Fatal(err)
		}
		if got.Unknown != "" {
			return nil
		}
		return got.Amounts
	})
}

func TestLeanVehiclesWorkRatios(t *testing.T) {
	type window struct{ Amount, Metres, Seconds int64 }
	type out struct {
		PerKm   string `json:"per_km"`
		PerHour string `json:"per_hour"`
	}
	leancontract.Replay(t, "vehicles/work-ratios", func(windows []window) out {
		var amounts, metres, seconds []int64
		for _, w := range windows {
			amounts, metres, seconds = append(amounts, w.Amount), append(metres, w.Metres), append(seconds, w.Seconds)
		}
		got, err := WeightedRatios(amounts, metres, seconds)
		if err != nil {
			t.Fatal(err)
		}
		return out{got.PerKm, got.PerHour}
	})
}

func TestLeanVehiclesWorkDistance(t *testing.T) {
	type in struct {
		Basis        string
		Observations []struct {
			ID, Basis           string
			Metres              *int64
			Complete, Gap, Here bool
		}
	}
	type out struct {
		Metres  *int64
		Missing string
	}
	leancontract.Replay(t, "vehicles/work-distance", func(c in) *out {
		var observations []DistanceObservation
		for _, o := range c.Observations {
			observations = append(observations, DistanceObservation{
				ID: o.ID, Segment: "one", Basis: o.Basis, Window: leanWindowOf(o.Here), Metres: o.Metres,
				Complete: o.Complete, HasGap: o.Gap,
			})
		}
		got, err := SelectDistance(leanWindow, c.Basis, observations)
		if leanRefused(t, err) {
			return nil
		}
		return &out{got.Metres, got.Unknown}
	})
}

func TestLeanVehiclesWorkPartition(t *testing.T) {
	type in struct {
		All                  int64
		Work, Paid, Personal *int64
		Complete             bool
	}
	type out struct {
		Empty       *int64
		PaidPercent string `json:"paid_percent"`
		Missing     string
	}
	leancontract.Replay(t, "vehicles/work-partition", func(c in) *out {
		got, err := PartitionDistance(c.All, c.Work, c.Paid, c.Personal, c.Complete)
		if leanRefused(t, err) {
			return nil
		}
		return &out{got.EmptyMetres, got.PaidPercent, got.Unknown}
	})
}

func TestLeanVehiclesWorkOnline(t *testing.T) {
	leancontract.Replay(t, "vehicles/work-online", func(spans [][2]int64) int64 {
		var apps []TimeSpan
		for _, s := range spans {
			apps = append(apps, TimeSpan{From: s[0], To: s[1]})
		}
		seconds, err := OnlineUnion(apps)
		if err != nil {
			t.Fatal(err)
		}
		return seconds
	})
}

func leanID(n int64) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

func TestLeanVehiclesWorkSession(t *testing.T) {
	type command struct {
		ID, Expected, Elapsed, UTC int64
		Action, Boot               string
		Gap, Work                  *int64
	}
	type out struct {
		State                     string
		Version, Active, Reviewed int64
		Gaps                      []string
		Seconds                   *int64
	}
	policy := ClockPolicy{MaximumCheckpointGapMillis: 60_000, WallToleranceMillis: 2_000}
	leancontract.Replay(t, "vehicles/work-session", func(commands []command) []*out {
		shift, err := NewShift(leanID(901), leanID(902), "phone", leanID(903), "America/Sao_Paulo")
		if err != nil {
			t.Fatal(err)
		}
		var answers []*out
		for _, c := range commands {
			sent := ShiftCommand{
				ID: leanID(c.ID), Action: c.Action, ExpectedVersion: c.Expected, ReviewedWorkMillis: c.Work,
				Clock: Clock{BootID: c.Boot, ElapsedMillis: c.Elapsed, UTCMillis: c.UTC},
			}
			if c.Gap != nil {
				sent.GapID = leanID(*c.Gap)
			}
			next, err := shift.Apply(sent, policy)
			if leanRefused(t, err) {
				answers = append(answers, nil)
				continue
			}
			shift = next.Shift
			got := &out{
				State: shift.State, Version: shift.Version, Active: shift.ActiveMillis,
				Reviewed: shift.ManuallyReviewedMillis, Gaps: []string{}, Seconds: shift.CompleteWorkSeconds(),
			}
			for _, gap := range shift.Gaps {
				got.Gaps = append(got.Gaps, gap.Reason)
			}
			answers = append(answers, got)
		}
		return answers
	})
}
