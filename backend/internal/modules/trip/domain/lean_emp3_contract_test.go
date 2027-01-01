package domain_test

import (
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// emp3Member is a person of the models: 0 is an absent identity.
type emp3Member struct{ Organization, ID int }

func (m emp3Member) membership(t *testing.T) trip.MembershipRef {
	if m.ID == 0 {
		return trip.MembershipRef{}
	}
	return must(trip.NewMembershipRef(scope(t, m.Organization), uuid(40+m.ID)))
}

func (m emp3Member) employee(t *testing.T) trip.EmployeeRef {
	if m.ID == 0 {
		return trip.EmployeeRef{}
	}
	return must(trip.NewEmployeeRef(scope(t, m.Organization), uuid(30+m.ID)))
}

// emp3Declared reads a time of the models: null, "BAD" or a minute.
func emp3Declared(t *testing.T, raw *string) *orgtime.Declaration {
	t.Helper()
	if raw == nil {
		return nil
	}
	if *raw == "BAD" {
		return &orgtime.Declaration{}
	}
	minute, err := strconv.ParseInt(*raw, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return leanDeclared(&minute)
}

func emp3Reason(code string) *string {
	switch code {
	case "GOOD":
		return text("Reason")
	case "BAD":
		return text(" ")
	}
	return nil
}

// emp3Number is the number of a person in the models.
func emp3Number(t *testing.T, id string) int {
	t.Helper()
	for n := range 10 {
		if uuid(40+n) == id {
			return n
		}
	}
	t.Fatalf("unknown identity %s", id)
	return 0
}

type emp3Order struct {
	Kind                       string
	Organization               int
	Author, Receiver, Employee emp3Member
	Expected                   int64
	Reason                     string
	Time                       *string
}

func (o emp3Order) apply(t *testing.T, tr trip.Trip) (trip.Trip, error) {
	t.Helper()
	s, declared := scope(t, o.Organization), emp3Declared(t, o.Time)
	change := trip.LifecycleInput{Author: o.Author.membership(t), Expected: o.Expected, Reason: emp3Reason(o.Reason), Declared: declared}
	switch o.Kind {
	case "PAUSE":
		return tr.Pause(s, change)
	case "RESUME":
		return tr.Resume(s, change)
	case "CANCEL":
		return tr.Cancel(s, change)
	case "FINISH":
		in := trip.FinishInput{Author: change.Author, Declared: declared}
		if o.Reason == "GOOD" {
			in.Final = leanEvidence(t, s, 72, nil)
		}
		return tr.Finish(s, in)
	case "HANDOVER":
		in := trip.HandoverInput{Recorder: change.Author, Receiver: o.Receiver.membership(t),
			ReceiverEmployee: o.Employee.employee(t), Expected: o.Expected, Reason: change.Reason}
		if declared != nil {
			in.At = declared.OccurredAt
		}
		return tr.Handover(s, in)
	case "CLOSE":
		return tr.Close(s, trip.CloseInput{Closer: change.Author, CloserEmployee: o.Employee.employee(t),
			Absence: must(meter.NewMissing("Closed by the supervisor"))})
	}
	t.Fatalf("unknown command %q", o.Kind)
	return trip.Trip{}, nil
}

func emp3Run(t *testing.T, s kernel.OrgScope, startedAt int64, orders []emp3Order) trip.Trip {
	t.Helper()
	tr := leanBegun(t, s, startedAt, nil)
	for _, o := range orders {
		if next, err := o.apply(t, tr); err == nil {
			tr = next
		}
	}
	return tr
}

// B-BR-EMP-390, 394 to 397 and 399: every command of one trip with its handovers and its closure.
func TestLeanContractEmp3TripCommands(t *testing.T) {
	defer guard(t)
	type in struct {
		StartedAt int64
		Orders    []emp3Order
	}
	type answer struct {
		Refusal string
		Missing []string
	}
	type handover struct {
		Revision                  int64
		Giver, Receiver, Recorder int
		Minute                    int64
	}
	type fact struct {
		Kind     string
		Revision int64
		Author   int
	}
	type out struct {
		Answers       []answer
		State         trip.State
		Revision      int64
		Responsible   int
		EndedAt       *int64
		ResponsibleAt []int
		Handovers     []handover
		Facts         []fact
	}
	leancontract.Replay(t, "emp3/trip-commands", func(c in) out {
		tr := leanBegun(t, scope(t, 1), c.StartedAt, nil)
		before := tr
		got := out{Handovers: []handover{}, Facts: []fact{}}
		for _, o := range c.Orders {
			next, err := o.apply(t, tr)
			a := answer{Refusal: leanRefusal(t, err), Missing: []string{}}
			var parts *trip.IncompleteError
			if errors.As(err, &parts) {
				for _, m := range parts.Missing() {
					a.Missing = append(a.Missing, string(m))
				}
			}
			got.Answers = append(got.Answers, a)
			if err == nil {
				tr = next
			}
		}
		if tr.Reference() != before.Reference() || tr.Started() != before.Started() || tr.Driver() != before.Driver() ||
			tr.Asset() != before.Asset() || tr.Reporting() != before.Reporting() {
			t.Errorf("%+v: a command changed what the trip is about", c)
		}
		for _, f := range tr.Lifecycle() {
			got.Facts = append(got.Facts, fact{string(f.Command()), f.Revision(), emp3Number(t, f.Author().ID())})
		}
		if f, ok := tr.Finished(); ok {
			got.Facts = append(got.Facts, fact{"FINISH", tr.Revision(), emp3Number(t, f.Author().ID())})
			got.EndedAt = leanMinute(f.Declared())
		}
		if f, ok := tr.Cancellation(); ok {
			got.EndedAt = leanMinute(f.Declared())
		}
		if f, ok := tr.Closed(); ok {
			got.Facts = append(got.Facts, fact{"CLOSE", tr.Revision(), emp3Number(t, f.Closer().ID())})
		}
		for _, h := range tr.Handovers() {
			got.Handovers = append(got.Handovers, handover{h.Revision(), emp3Number(t, h.From().ID()), emp3Number(t, h.To().ID()),
				emp3Number(t, h.Recorder().ID()), *leanMinute(orgtime.Declaration{OccurredAt: h.At()})})
		}
		for _, minute := range []int64{0, 109, 110, 111, 119, 120, 121, 999} {
			got.ResponsibleAt = append(got.ResponsibleAt, emp3Number(t, tr.ResponsibleAt(leanDeclared(&minute).OccurredAt).ID()))
		}
		got.State, got.Revision, got.Responsible = tr.State(), tr.Revision(), emp3Number(t, tr.Responsible().ID())
		return got
	})
}

// B-BR-EMP-320, 323 and 395: what becomes of a logbook event.
func TestLeanContractEmp3TripLogbook(t *testing.T) {
	defer guard(t)
	type event struct {
		Organization      int
		Reference, Author emp3Member
		Type              string
		Text              *string
		Time              *string
	}
	type in struct {
		StartedAt int64
		Before    []emp3Order
		Event     event
	}
	type out struct{ Refusal string }
	names := map[error]string{trip.ErrScope: "SCOPE", trip.ErrInvalid: "INVALID",
		trip.ErrUnsupportedEvent: "UNSUPPORTED_EVENT",
		trip.ErrForbidden:        "FORBIDDEN", trip.ErrEventBeforeStart: "EVENT_BEFORE_START",
		trip.ErrEventAfterFinish: "EVENT_AFTER_FINISH",
		nil:                      ""}
	leancontract.Replay(t, "emp3/trip-logbook", func(c in) out {
		s := scope(t, c.Event.Organization)
		tr := emp3Run(t, scope(t, 1), c.StartedAt, c.Before)
		var ref trip.LogbookRef
		if r := c.Event.Reference; r.ID != 0 {
			ref = must(trip.NewLogbookRef(scope(t, r.Organization), uuid(80+r.ID)))
		}
		entry, err := tr.Log(s, trip.LogbookInput{Reference: ref, Author: c.Event.Author.membership(t), Type: c.Event.Type,
			Text: c.Event.Text, Declared: emp3Declared(t, c.Event.Time)})
		if err == nil && (string(entry.Type()) != c.Event.Type || entry.Author() != c.Event.Author.membership(t)) {
			t.Errorf("%+v: the fact is not the event", c)
		}
		got, ok := names[err]
		if !ok {
			t.Fatalf("a refusal that the model does not know: %v", err)
		}
		return out{Refusal: got}
	})
}

// B-BR-EMP-324: the timeline does not show the order in which the facts arrived.
func TestLeanContractEmp3TripTimeline(t *testing.T) {
	type item struct {
		Minute int64
		Rank   int
		ID     int
	}
	kinds := []trip.TimelineKind{trip.TimelineStart, trip.TimelineEvent, trip.TimelineFinish}
	leancontract.Replay(t, "emp3/trip-timeline", func(c []item) []item {
		items, back := []trip.TimelineItem{}, map[string]item{}
		for _, i := range c {
			id := fmt.Sprint(uuid(i.ID), kinds[i.Rank])
			back[id] = i
			items = append(items, trip.TimelineItem{Kind: kinds[i.Rank], ID: id, At: leanDeclared(&i.Minute).OccurredAt})
		}
		trip.SortTimeline(items)
		got := []item{}
		for _, i := range items {
			got = append(got, back[i.ID])
		}
		return got
	})
}

// emp3MissionRefusal names the refusals of a mission as the models write them.
func emp3MissionRefusal(t *testing.T, err error) string {
	t.Helper()
	names := map[error]string{nil: "", trip.ErrScope: "SCOPE", trip.ErrInvalid: "INVALID", trip.ErrForbidden: "FORBIDDEN",
		trip.ErrConflict: "CONFLICT", trip.ErrInvalidTransition: "INVALID_TRANSITION", trip.ErrUnsupportedCommand: "UNSUPPORTED_COMMAND"}
	name, ok := names[err]
	if !ok {
		t.Fatalf("a refusal that the model does not know: %v", err)
	}
	return name
}

func (m emp3Member) asset(t *testing.T) trip.MissionAssetRef {
	if m.ID == 0 {
		return trip.MissionAssetRef{}
	}
	return must(trip.NewMissionAssetRef(scope(t, m.Organization), uuid(20+m.ID)))
}

func (m emp3Member) unit(t *testing.T) trip.UnitRef {
	if m.ID == 0 {
		return trip.UnitRef{}
	}
	return must(trip.NewUnitRef(scope(t, m.Organization), uuid(50+m.ID)))
}

// B-BR-EMP-353 and 381: the table of the missions.
func TestLeanContractEmp3MissionTable(t *testing.T) {
	type in struct {
		From    trip.MissionState
		Command trip.MissionCommand
	}
	type out struct {
		To      trip.MissionState
		Refusal string
	}
	leancontract.Replay(t, "emp3/mission-table", func(c in) out {
		to, err := trip.MissionTransition(c.From, c.Command)
		return out{To: to, Refusal: emp3MissionRefusal(t, err)}
	})
}

// B-BR-EMP-353 to 356, 381 and 387: every order on every stored mission.
func TestLeanContractEmp3MissionOrders(t *testing.T) {
	defer guard(t)
	type assignee struct{ Member, Employee int }
	type answer struct {
		Accepted bool
		Member   int
	}
	type mission struct {
		Unit, Vehicle int
		State         trip.MissionState
		Revision      int64
		Assignee      *assignee
		Answer        *answer
	}
	type order struct {
		Kind                      string
		Organization              int
		Member, Employee, Vehicle emp3Member
		Response, Reason          string
		Expected                  int64
	}
	type in struct {
		Mission mission
		Order   order
	}
	type out struct {
		Refusal string
		Mission *mission
	}
	home, zero, end := scope(t, 1), int64(0), int64(60)
	window := trip.MissionWindow{From: leanDeclared(&zero).OccurredAt, To: leanDeclared(&end).OccurredAt}
	number := func(id string, base int) int {
		for n := range 10 {
			if uuid(base+n) == id {
				return n
			}
		}
		t.Fatalf("unknown identity %s", id)
		return 0
	}
	leancontract.Replay(t, "emp3/mission-orders", func(c in) out {
		stored := trip.MissionSnapshot{Reference: must(trip.NewMissionRef(home, uuid(12))), Unit: emp3Member{1, c.Mission.Unit}.unit(t),
			Title: "Delivery", Window: window, State: c.Mission.State, Revision: c.Mission.Revision}
		if c.Mission.Vehicle != 0 {
			asset := emp3Member{1, c.Mission.Vehicle}.asset(t)
			stored.Asset = &asset
		}
		if a := c.Mission.Assignee; a != nil {
			stored.Assignee = &trip.MissionAssignee{Employee: emp3Member{1, a.Employee}.employee(t), Member: emp3Member{1, a.Member}.membership(t)}
		}
		if a := c.Mission.Answer; a != nil {
			stored.Answer = &trip.MissionAnswer{Kind: trip.ResponseAccept, Member: emp3Member{1, a.Member}.membership(t)}
			if !a.Accepted {
				stored.Answer.Kind, stored.Answer.Reason = trip.ResponseDecline, text("Reason")
			}
		}
		before := must(trip.RestoreMission(home, stored))
		s, o, reason := scope(t, c.Order.Organization), c.Order, emp3Reason(c.Order.Reason)
		required := ""
		if reason != nil {
			required = *reason
		}
		var next trip.Mission
		var err error
		switch o.Kind {
		case "PLAN":
			place := "Warehouse"
			next, _, err = before.Plan(s, o.Expected, trip.PlanInput{DestinationText: &place, Reason: required, Load: "NONE"})
		case "ASSIGN":
			next, err = before.Assign(s, o.Expected, trip.MissionAssignee{Employee: o.Employee.employee(t), Member: o.Member.membership(t)})
		case "RESPOND":
			next, err = before.Respond(s, o.Expected, o.Member.membership(t), o.Response, reason)
		case "CANCEL":
			next, err = before.Cancel(s, o.Expected, required)
		case "VEHICLE":
			next, err = before.ChangeVehicle(s, o.Expected, o.Vehicle.asset(t), required)
		default:
			t.Fatalf("unknown order %q", o.Kind)
		}
		if err != nil {
			return out{Refusal: emp3MissionRefusal(t, err)}
		}
		got := next.Snapshot()
		if got.Title != "Delivery" || got.Window != before.Snapshot().Window || got.Reference != stored.Reference {
			t.Errorf("%+v: the order changed the content of the mission", c)
		}
		if _, err := trip.RestoreMission(home, got); err != nil {
			t.Errorf("%+v: the result cannot be stored: %v", c, err)
		}
		after := mission{Unit: number(got.Unit.ID(), 50), State: got.State, Revision: got.Revision}
		if got.Asset != nil {
			after.Vehicle = number(got.Asset.ID(), 20)
		}
		if got.Assignee != nil {
			after.Assignee = &assignee{Member: number(got.Assignee.Member.ID(), 40), Employee: number(got.Assignee.Employee.ID(), 30)}
		}
		if got.Answer != nil {
			after.Answer = &answer{Accepted: got.Answer.Kind == trip.ResponseAccept, Member: number(got.Answer.Member.ID(), 40)}
		}
		return out{Mission: &after}
	})
}

// B-BR-EMP-382: what a plan may hold.
func TestLeanContractEmp3MissionPlan(t *testing.T) {
	defer guard(t)
	type in struct {
		Place        *string
		Unit, Centre *emp3Member
		Reason, Load string
		Cargo        *string
		Passengers   *int
	}
	leancontract.Replay(t, "emp3/mission-plan", func(c in) string {
		input := trip.PlanInput{DestinationText: c.Place, Reason: c.Reason, Load: c.Load, CargoDescription: c.Cargo, Passengers: c.Passengers}
		if c.Unit != nil {
			unit := c.Unit.unit(t)
			input.DestinationUnit = &unit
		}
		if c.Centre != nil {
			centre := trip.CostCentreRef{}
			if c.Centre.ID != 0 {
				centre = must(trip.NewCostCentreRef(scope(t, c.Centre.Organization), uuid(60+c.Centre.ID)))
			}
			input.CostCentre = &centre
		}
		plan, err := trip.NewPlan(scope(t, 1), input)
		if plan.Valid() != (err == nil) {
			t.Errorf("%+v: a plan that is valid %t with %v", c, plan.Valid(), err)
		}
		return emp3MissionRefusal(t, err)
	})
}

// B-BR-EMP-354: the content of a new mission.
func TestLeanContractEmp3MissionDraft(t *testing.T) {
	defer guard(t)
	type in struct {
		Organization    int
		Reference, Unit emp3Member
		Vehicle         *emp3Member
		Title           string
		Starts, Ends    int64
	}
	type out struct {
		Refusal  string
		State    trip.MissionState
		Revision int64
	}
	zero := int64(0)
	leancontract.Replay(t, "emp3/mission-draft", func(c in) out {
		base := leanDeclared(&zero).OccurredAt
		input := trip.MissionInput{Unit: c.Unit.unit(t), Title: c.Title,
			Window: trip.MissionWindow{From: base.Add(time.Duration(c.Starts)), To: base.Add(time.Duration(c.Ends))}}
		if c.Reference.ID != 0 {
			input.Reference = must(trip.NewMissionRef(scope(t, c.Reference.Organization), uuid(12)))
		}
		if c.Vehicle != nil {
			asset := c.Vehicle.asset(t)
			input.Asset = &asset
		}
		m, err := trip.NewMission(scope(t, c.Organization), input)
		got := m.Snapshot()
		if got.Assignee != nil || got.Answer != nil {
			t.Errorf("%+v: a new mission that is assigned", c)
		}
		return out{Refusal: emp3MissionRefusal(t, err), State: got.State, Revision: got.Revision}
	})
}
