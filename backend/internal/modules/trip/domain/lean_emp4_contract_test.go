package domain_test

import (
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-EMP-413: a refused command leaves the mission where it was, as the store does.
func TestLeanContractEmp4MissionPath(t *testing.T) {
	type in struct {
		State    trip.MissionState
		Commands []trip.MissionCommand
	}
	leancontract.Replay(t, "emp4/mission-path", func(c in) []trip.MissionState {
		now, trail := c.State, []trip.MissionState{}
		for _, command := range c.Commands {
			next, err := trip.MissionTransition(now, command)
			switch {
			case err == nil:
				now = next
			case next != "" || !errors.Is(err, trip.ErrInvalidTransition):
				t.Fatalf("%+v: %q: %q, %v", c, command, next, err)
			}
			trail = append(trail, now)
		}
		return trail
	})
}

// B-BR-EMP-414: the request of a reservation keeps the mission, one revision later.
func TestLeanContractEmp4MissionReserve(t *testing.T) {
	defer guard(t)
	type mission struct {
		State    trip.MissionState
		Revision int64
		Vehicle  int
	}
	type in struct {
		Mission  mission
		Expected int64
	}
	type out struct {
		Refusal string
		Mission *mission
	}
	home, zero, end := scope(t, 1), int64(0), int64(60)
	member := trip.MissionAssignee{Employee: emp3Member{1, 1}.employee(t), Member: emp3Member{1, 1}.membership(t)}
	leancontract.Replay(t, "emp4/mission-reserve", func(c in) out {
		stored := trip.MissionSnapshot{Reference: must(trip.NewMissionRef(home, uuid(12))), Unit: emp3Member{1, 1}.unit(t),
			Title: "Delivery", State: c.Mission.State, Revision: c.Mission.Revision,
			Window: trip.MissionWindow{From: leanDeclared(&zero).OccurredAt, To: leanDeclared(&end).OccurredAt}}
		if c.Mission.Vehicle != 0 {
			asset := emp3Member{1, c.Mission.Vehicle}.asset(t)
			stored.Asset = &asset
		}
		if s := c.Mission.State; s != trip.MissionDraft && s != trip.MissionPlanned {
			stored.Assignee = &member
			if s == trip.MissionDeclined {
				stored.Answer = &trip.MissionAnswer{Kind: trip.ResponseDecline, Member: member.Member, Reason: text("Reason")}
			} else if s != trip.MissionAssigned {
				stored.Answer = &trip.MissionAnswer{Kind: trip.ResponseAccept, Member: member.Member}
			}
		}
		before := must(trip.RestoreMission(home, stored))
		next, err := before.Reserve(home, c.Expected)
		if err != nil {
			return out{Refusal: emp3MissionRefusal(t, err)}
		}
		got, want := next.Snapshot(), before.Snapshot()
		want.Revision++
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%+v: the request changed the mission", c)
		}
		after := c.Mission
		after.State, after.Revision = got.State, got.Revision
		return out{Mission: &after}
	})
}

// B-BR-EMP-475: the intermediate stops of a plan and its legs.
func TestLeanContractEmp4StopsPlanned(t *testing.T) {
	type in struct{ Stops []string }
	type out struct {
		OK    bool
		Stops []string
		Legs  [][]string
	}
	name := func(p trip.PlannedPoint) string {
		if p.Kind == trip.PointStop {
			return string(p.Kind) + strconv.Itoa(p.Stop)
		}
		if p.Stop != 0 {
			t.Fatal("a point that is no stop has a number", p)
		}
		return string(p.Kind)
	}
	leancontract.Replay(t, "emp4/stops-planned", func(c in) out {
		got, err := trip.NewPlannedStops(c.Stops)
		if err != nil {
			return out{}
		}
		answer := out{OK: true, Stops: append([]string{}, got.Places()...)}
		for i, leg := range got.Legs() {
			if leg.Sequence != i+1 {
				t.Errorf("%+v: leg %d has the number %d", c, i+1, leg.Sequence)
			}
			answer.Legs = append(answer.Legs, []string{name(leg.From), name(leg.To)})
		}
		return answer
	})
}

// B-BR-EMP-476 and 477: the observed stops and legs of a trip. The identity
// 0 is a missing one, and instants are minutes.
func TestLeanContractEmp4StopsObserved(t *testing.T) {
	type fact struct {
		Mark string
		ID   int
		At   int
	}
	type in struct {
		Start fact
		End   *fact
		Facts []fact
	}
	type piece struct {
		Arrival, Departure int
		Issue              string
	}
	type out struct {
		OK          bool
		Stops, Legs []piece
		After       []int
	}
	noon := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	real := func(f fact) trip.StopFact {
		id := ""
		if f.ID != 0 {
			id = uuid(f.ID)
		}
		return trip.StopFact{Mark: trip.StopMark(f.Mark), ID: id, At: noon.Add(time.Duration(f.At) * time.Minute)}
	}
	leancontract.Replay(t, "emp4/stops-observed", func(c in) out {
		// Each boundary is compared as the whole fact that was sent.
		known := map[trip.StopFact]int{real(c.Start): c.Start.ID}
		var end *trip.StopFact
		if c.End != nil {
			e := real(*c.End)
			end, known[e] = &e, c.End.ID
		}
		var facts []trip.StopFact
		for _, f := range c.Facts {
			facts = append(facts, real(f))
			known[real(f)] = f.ID
		}
		number := func(f *trip.StopFact) int {
			if f == nil {
				return 0
			}
			n, ok := known[*f]
			if !ok {
				t.Errorf("%+v: the fact %+v was not sent", c, *f)
			}
			return n
		}
		got, err := trip.ObserveStops(real(c.Start), end, facts)
		if err != nil {
			return out{}
		}
		answer := out{OK: true, Stops: []piece{}, Legs: []piece{}, After: []int{}}
		for i, s := range got.Stops {
			if s.Sequence != i+1 {
				t.Errorf("%+v: stop %d has the number %d", c, i+1, s.Sequence)
			}
			answer.Stops = append(answer.Stops, piece{number(s.Arrival), number(s.Departure), string(s.Issue)})
		}
		for i, l := range got.Legs {
			if l.Sequence != i+1 {
				t.Errorf("%+v: leg %d has the number %d", c, i+1, l.Sequence)
			}
			answer.Legs = append(answer.Legs, piece{number(l.Arrival), number(l.Departure), string(l.Issue)})
		}
		for i := range got.AfterEnd {
			answer.After = append(answer.After, number(&got.AfterEnd[i]))
		}
		return answer
	})
}
