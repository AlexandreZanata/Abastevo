package domain_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/Emp2Fleet.lean; they count minutes from leanAt(0).

func leanMinute(at time.Time) *int64 {
	minute := int64(at.Sub(leanAt(0)) / time.Minute)
	return &minute
}

func TestLeanEmp2FleetText(t *testing.T) {
	leancontract.Replay(t, "emp2/fleet-text", fleet.ValidReason)
}

// The bounds are microseconds and the question is in nanoseconds.
func TestLeanEmp2AllocationInstant(t *testing.T) {
	type in struct {
		From  int64
		To    *int64
		Nanos int64
	}
	type out struct {
		Floor int64
		Holds bool
	}
	leancontract.Replay(t, "emp2/allocation-instant", func(c in) out {
		period := fleet.AllocationPeriod{From: leanAt(0).Add(time.Duration(c.From) * time.Microsecond)}
		if c.To != nil {
			end := leanAt(0).Add(time.Duration(*c.To) * time.Microsecond)
			period.To = &end
		}
		asked := leanAt(0).Add(time.Duration(c.Nanos))
		instant, err := fleet.AllocationInstant(asked)
		if err != nil {
			t.Fatal(err)
		}
		if period.Contains(instant) != period.Contains(asked) {
			t.Errorf("%+v: the rounded instant has another answer", c)
		}
		return out{Floor: int64(instant.Sub(leanAt(0))), Holds: period.Contains(instant)}
	})
}

func TestLeanEmp2FleetBlock(t *testing.T) {
	type in struct {
		Kind   fleet.BlockReason
		Period leanPeriod
		Now    int64
	}
	type out struct {
		Allowed bool
		Removed *int64
	}
	leancontract.Replay(t, "emp2/fleet-block", func(c in) out {
		period := c.Period.assignment()
		got := out{Allowed: fleet.ValidNewBlock(c.Kind, period, leanAt(c.Now)) == nil}
		if removed, err := fleet.RemoveBlockAt(period, leanAt(c.Now)); err == nil {
			got.Removed = leanMinute(*removed.To)
			if _, err := fleet.RemoveBlockAt(removed, leanAt(c.Now)); !errors.Is(err, fleet.ErrBlockEnded) {
				t.Errorf("%+v: removed twice: %v", c, err)
			}
		}
		return got
	})
}

func TestLeanEmp2ReservationNew(t *testing.T) {
	type in struct{ From, To, Tolerance, Now int64 }
	leancontract.Replay(t, "emp2/reservation-new", func(c in) bool {
		return fleet.ValidNewReservation(fleet.ReservationWindow{From: leanAt(c.From), To: leanAt(c.To)},
			time.Duration(c.Tolerance)*time.Minute, leanAt(c.Now)) == nil
	})
}

// The job stores what was due when it ran; a command is judged by the state at its own instant.
func TestLeanEmp2ReservationSettled(t *testing.T) {
	type in struct {
		Reservation leanReservation
		Ran, Now    int64
	}
	type out struct {
		Stored, State, Confirm, Cancel fleet.ReservationState
		Holds                          bool
	}
	leancontract.Replay(t, "emp2/reservation-settled", func(c in) out {
		fresh := c.Reservation.reservation(t)
		stored := fresh
		if due, command, ok := fresh.DueAt(); ok && !leanAt(c.Ran).Before(due) {
			next, err := fleet.ReservationTransition(fresh.State, command)
			if err != nil {
				t.Fatalf("%+v: %v", c, err)
			}
			stored.State = next
		}
		if stored.StateAt(leanAt(c.Now)) != fresh.StateAt(leanAt(c.Now)) ||
			stored.HoldsAt(leanAt(120), leanAt(c.Now)) != fresh.HoldsAt(leanAt(120), leanAt(c.Now)) {
			t.Errorf("%+v: the job changed an answer", c)
		}
		got := out{Stored: stored.State, State: stored.StateAt(leanAt(c.Now)), Holds: stored.HoldsAt(leanAt(120), leanAt(c.Now))}
		got.Confirm, _ = fleet.ReservationTransition(got.State, fleet.ConfirmReservation)
		got.Cancel, _ = fleet.ReservationTransition(got.State, fleet.CancelReservation)
		return got
	})
}

func TestLeanEmp2Availability(t *testing.T) {
	type fact struct {
		ID   int
		From int64
		To   *int64
	}
	type in struct {
		Life                            fleet.State
		Uses, Holds, Blocks, Checklists []fact
		Reservations                    []leanReservation
		At, Now                         int64
	}
	type cause struct {
		Status   fleet.Availability
		Source   fleet.CauseKind
		ID       int
		From, To *int64
	}
	type out struct {
		Status fleet.Availability
		Causes []cause
	}
	leancontract.Replay(t, "emp2/availability", func(c in) out {
		facts := fleet.AvailabilityFacts{Lifecycle: c.Life}
		for _, f := range c.Uses {
			facts.Uses = append(facts.Uses, fleet.UseFact{ID: fmt.Sprint(f.ID), From: leanAt(f.From)})
		}
		for _, f := range c.Holds {
			facts.Holds = append(facts.Holds, fleet.HoldFact{ID: fmt.Sprint(f.ID), From: leanAt(f.From), To: leanEnd(f.To)})
		}
		for _, f := range c.Blocks {
			facts.Blocks = append(facts.Blocks, fleet.BlockFact{ID: fmt.Sprint(f.ID), Reason: fleet.LentOutBlock,
				Period: fleet.AssignmentPeriod{From: leanAt(f.From), To: leanEnd(f.To)}})
		}
		for _, f := range c.Checklists {
			facts.Checklists = append(facts.Checklists,
				fleet.ChecklistBlockFact{ID: fmt.Sprint(f.ID), From: leanAt(f.From), To: leanEnd(f.To)})
		}
		for _, r := range c.Reservations {
			facts.Reservations = append(facts.Reservations, fleet.ReservationFact{ID: fmt.Sprint(r.ID),
				EmployeeID: leanID("employee", r.Employee), Reservation: r.reservation(t)})
		}
		assessed, err := fleet.Assess(facts, leanAt(c.At), leanAt(c.Now))
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		got := out{Status: assessed.Availability, Causes: []cause{}}
		for _, x := range assessed.Causes {
			row := cause{Status: x.Availability, Source: x.Kind}
			_, _ = fmt.Sscan(x.ID, &row.ID)
			if !x.From.IsZero() {
				row.From = leanMinute(x.From)
			}
			if x.To != nil {
				row.To = leanMinute(*x.To)
			}
			if (x.Block == fleet.LentOutBlock) != (x.Kind == fleet.BlockCause) || (x.Lifecycle == c.Life) != (x.Kind == fleet.LifecycleCause) {
				t.Errorf("%+v: the cause %+v lost its kind", c, x)
			}
			got.Causes = append(got.Causes, row)
		}
		return got
	})
}
