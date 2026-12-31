package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanRefusal names the refusals of a trip as the models write them.
func leanRefusal(t *testing.T, err error) string {
	t.Helper()
	for name, one := range map[string]error{"SCOPE": trip.ErrScope, "INVALID": trip.ErrInvalid,
		"INCOMPLETE": trip.ErrIncomplete,
		"FORBIDDEN":  trip.ErrForbidden, "SELF_CLOSURE": trip.ErrSelfClosure, "INVALID_TRANSITION": trip.ErrInvalidTransition,
		"UNSUPPORTED_COMMAND": trip.ErrUnsupportedCommand, "CONFLICT": trip.ErrConflict,
		"FINISH_BEFORE_START": trip.ErrFinishBeforeStart, "BEFORE_START": trip.ErrBeforeStart} {
		if errors.Is(err, one) {
			return name
		}
	}
	if err != nil {
		t.Fatalf("a refusal that the models do not know: %v", err)
	}
	return ""
}

// leanDeclared is a minute of the models: they count from this instant.
func leanDeclared(minute *int64) *orgtime.Declaration {
	if minute == nil {
		return nil
	}
	at := time.Date(2026, 11, 14, 8, 0, 0, 0, time.UTC).Add(time.Duration(*minute) * time.Minute)
	return &orgtime.Declaration{OccurredAt: at, EntryZone: "America/Cuiaba", DeviceOffsetSeconds: -14400}
}

func leanMinute(d orgtime.Declaration) *int64 {
	zero := int64(0)
	minute := int64(d.OccurredAt.Sub(leanDeclared(&zero).OccurredAt) / time.Minute)
	return &minute
}

type leanReading struct{ Segment, Value int64 }

// leanEvidence is the reading of a trip, or the stated reason why there is none.
func leanEvidence(t *testing.T, s kernel.OrgScope, number int, reading *leanReading) trip.MeterObservation {
	t.Helper()
	if reading == nil {
		return must(trip.AbsentReading(must(meter.NewMissing("Odometer not readable"))))
	}
	reference := readingRef(t, s, assetRef(t, s, 21), 51, 60+int(reading.Segment), number, meter.Odometer)
	return observed(t, reference, reading.Value)
}

func leanBegun(t *testing.T, s kernel.OrgScope, startedAt int64, departure *leanReading) trip.Trip {
	t.Helper()
	return must(trip.Start(s, trip.StartInput{Reference: must(trip.NewTripRef(s, uuid(11))),
		Author: must(trip.NewMembershipRef(s, uuid(41))),
		Asset:  assetRef(t, s, 21), Driver: must(trip.NewEmployeeRef(s, uuid(31))),
		Departure: leanEvidence(t, s, 71, departure),
		Declared:  leanDeclared(&startedAt), Zones: orgtime.ReportingZones{Organization: "America/Cuiaba"}}))
}

func TestLeanContractTripTransition(t *testing.T) {
	type in struct {
		From    trip.State
		Command trip.Command
	}
	type out struct {
		To      trip.State
		Refusal string
	}
	leancontract.Replay(t, "money/trip-transition", func(c in) out {
		to, err := trip.Transition(c.From, c.Command)
		return out{To: to, Refusal: leanRefusal(t, err)}
	})
}

func TestLeanContractTripCommands(t *testing.T) {
	defer guard(t)
	type order struct {
		Command                                  string
		Organization, Author, Employee, Expected int
		Evidence                                 bool
		At                                       *int64
	}
	type in struct {
		StartedAt int64
		Orders    []order
	}
	type fact struct {
		Command  string
		Revision int64
		To       trip.State
		Author   int
		At       *int64
	}
	type out struct {
		Answers                             []string
		Organization, Asset, Driver, Author int
		StartedAt                           int64
		State                               trip.State
		Revision                            int64
		History                             []fact
	}
	apply := func(tr trip.Trip, o order) (trip.Trip, error) {
		s := scope(t, o.Organization)
		author := must(trip.NewMembershipRef(s, uuid(40+o.Author)))
		change := trip.LifecycleInput{Author: author, Expected: int64(o.Expected), Declared: leanDeclared(o.At)}
		if o.Evidence {
			change.Reason = text("Reason")
		}
		switch o.Command {
		case "PAUSE":
			return tr.Pause(s, change)
		case "RESUME":
			return tr.Resume(s, change)
		case "CANCEL":
			return tr.Cancel(s, change)
		case "FINISH":
			finish := trip.FinishInput{Author: author, Declared: leanDeclared(o.At)}
			if o.Evidence {
				finish.Final = leanEvidence(t, s, 72, &leanReading{Segment: 1, Value: 200000})
			}
			return tr.Finish(s, finish)
		case "CLOSE":
			return tr.Close(s, trip.CloseInput{Closer: author, CloserEmployee: must(trip.NewEmployeeRef(s, uuid(30+o.Employee))),
				Absence: must(meter.NewMissing("Closed by the supervisor"))})
		}
		t.Fatalf("unknown command %q", o.Command)
		return trip.Trip{}, nil
	}
	number := func(id string, base int) int {
		for n := range 10 {
			if uuid(base+n) == id {
				return n
			}
		}
		t.Fatalf("unknown identity %s", id)
		return 0
	}
	leancontract.Replay(t, "money/trip-commands", func(c in) out {
		tr := leanBegun(t, scope(t, 1), c.StartedAt, &leanReading{Segment: 1, Value: 100000})
		got := out{Answers: []string{}, History: []fact{}}
		for _, o := range c.Orders {
			next, err := apply(tr, o)
			got.Answers = append(got.Answers, leanRefusal(t, err))
			if err == nil {
				tr = next
			}
		}
		for _, f := range tr.Lifecycle() {
			got.History = append(got.History, fact{Command: string(f.Command()), Revision: f.Revision(), To: f.To(),
				Author: number(f.Author().ID(), 40), At: leanMinute(f.Declared())})
		}
		if f, ok := tr.Finished(); ok {
			got.History = append(got.History, fact{Command: "FINISH", Revision: tr.Revision(), To: tr.State(),
				Author: number(f.Author().ID(), 40), At: leanMinute(f.Declared())})
		}
		if f, ok := tr.Closed(); ok {
			got.History = append(got.History, fact{Command: "CLOSE", Revision: tr.Revision(), To: tr.State(),
				Author: number(f.Closer().ID(), 40)})
		}
		got.Organization, got.Asset = number(tr.OrganizationID().String(), 0), number(tr.Asset().ID().Value(), 20)
		got.Driver, got.Author = number(tr.Driver().ID(), 30), number(tr.Started().Author().ID(), 40)
		got.StartedAt, got.State, got.Revision = *leanMinute(tr.Started().Declared()), tr.State(), tr.Revision()
		return got
	})
}

func TestLeanContractTripUsage(t *testing.T) {
	defer guard(t)
	type in struct {
		Departure, Arrival *leanReading
		Ending             string
	}
	type out struct {
		Status trip.UsageStatus
		Reason trip.UsageReason
		Delta  *int64
	}
	leancontract.Replay(t, "money/trip-usage", func(c in) out {
		s, began, ended := scope(t, 1), int64(100), int64(200)
		tr := leanBegun(t, s, began, c.Departure)
		switch c.Ending {
		case "CANCELLED":
			tr = must(tr.Cancel(s, trip.LifecycleInput{Author: tr.Responsible(), Expected: 1, Reason: text("Reason"),
				Declared: leanDeclared(&ended)}))
		case "CLOSED":
			tr = must(tr.Close(s, trip.CloseInput{Closer: must(trip.NewMembershipRef(s, uuid(42))),
				CloserEmployee: must(trip.NewEmployeeRef(s, uuid(32))),
				Absence:        must(meter.NewMissing("Closed by the supervisor"))}))
		case "FINISHED":
			tr = must(tr.Finish(s, trip.FinishInput{Author: tr.Responsible(), Final: leanEvidence(t, s, 72, c.Arrival),
				Declared: leanDeclared(&ended)}))
		}
		usage := tr.MeterUsage()
		got := out{Status: usage.Status(), Reason: usage.Reason()}
		if delta, ok := usage.Delta(); ok {
			got.Delta = &delta
		} else if delta != 0 {
			t.Errorf("%+v: a distance of %d that was not measured", c, delta)
		}
		return got
	})
}
