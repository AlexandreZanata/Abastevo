package adapters

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

// emp3Minute is a minute of the models: they count from this instant.
func emp3Minute(n int64) time.Time {
	return time.Date(2026, 11, 14, 8, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Minute)
}

func emp3ID(n int) string { return fmt.Sprintf("5e300000-0000-4000-8000-%012d", n) }

// emp3Must fails the test for a value that every case can build.
func emp3Must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// B-BR-EMP-300 and 313: the decision of the asset and then the checks under the locks, as the intake calls them.
func TestLeanContractEmp3StartIntake(t *testing.T) {
	type in struct {
		Life             string
		InUse            bool
		Obstacle, Booked string
		Assigned         bool
		At               int64
		Disposition      app.Disposition
		DisposedAt       *int64
		Active           bool
	}
	type out struct{ Decision, Hold string }
	const member, mission = "employee-1", "mission-7"
	from, to := emp3Minute(100), emp3Minute(280)
	booked := func(id, employee, of string) fleet.ReservationFact {
		return fleet.ReservationFact{ID: id, EmployeeID: employee, MissionID: of, Reservation: fleet.Reservation{
			State: fleet.ReservationConfirmed, Window: fleet.ReservationWindow{From: from, To: to}, Tolerance: time.Hour, Confirmed: true}}
	}
	bookings := map[string][]fleet.ReservationFact{"": nil, "MEMBER": {booked("r1", member, "")}, "OTHER": {booked("r1", "employee-2", "")},
		"MISSION": {booked("r1", "", mission)}, "MEMBER_AND_OTHER": {booked("r1", member, ""), booked("r2", "employee-2", "")}}
	leancontract.Replay(t, "emp3/start-intake", func(c in) out {
		facts := fleet.AvailabilityFacts{Lifecycle: fleet.State(c.Life)}
		if c.InUse {
			facts.Uses = []fleet.UseFact{{ID: "trip-1", From: emp3Minute(0)}}
		}
		switch c.Obstacle {
		case "MAINTENANCE":
			facts.Holds = []fleet.HoldFact{{ID: "hold-1", From: from, To: &to}}
		case "BLOCK":
			facts.Blocks = []fleet.BlockFact{{ID: "block-1", Reason: fleet.SafetyBlock, Period: fleet.AssignmentPeriod{From: from, To: &to}}}
		case "CHECKLIST":
			facts.Checklists = []fleet.ChecklistBlockFact{{ID: "run-1", From: from, To: &to}}
		case "":
		default:
			t.Fatalf("unknown obstacle %q", c.Obstacle)
		}
		list, ok := bookings[c.Booked]
		if !ok {
			t.Fatalf("unknown reservations %q", c.Booked)
		}
		facts.Reservations = list
		decision, err := fleet.DecideStart(facts, fleet.Starter{EmployeeID: member, Assigned: c.Assigned, MissionID: mission},
			emp3Minute(c.At), emp3Minute(120))
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		found := app.StartFacts{AssetState: c.Life}
		if c.DisposedAt != nil {
			at := emp3Minute(*c.DisposedAt)
			found.DisposedAt = &at
		}
		if c.Active {
			found.ActiveTripID = "trip-2"
		}
		return out{Decision: string(decision.Code), Hold: startHold(c.Disposition, found, decision,
			app.StartInput{Event: app.Event{Declared: orgtimeDeclaration(emp3Minute(c.At))}})}
	})
}

type emp3Member struct{ Organization, ID int }

type emp3Order struct {
	Kind                       string
	Organization               int
	Author, Receiver, Employee emp3Member
	Expected                   int64
	Reason                     string
	Time                       *string
}

func (o emp3Order) apply(t *testing.T, scope kernel.OrgScope, tr trip.Trip) (trip.Trip, error) {
	t.Helper()
	author := emp3Must[trip.MembershipRef](t)(trip.NewMembershipRef(scope, emp3ID(40+o.Author.ID)))
	minute := emp3Must[int64](t)(strconv.ParseInt(*o.Time, 10, 64))
	declared := orgtimeDeclaration(emp3Minute(minute))
	in := trip.LifecycleInput{Author: author, Expected: o.Expected, Declared: &declared}
	if o.Reason == "GOOD" {
		reason := "Reason"
		in.Reason = &reason
	}
	missing := emp3Must[meter.Missing](t)(meter.NewMissing("No reading"))
	switch o.Kind {
	case "PAUSE":
		return tr.Pause(scope, in)
	case "RESUME":
		return tr.Resume(scope, in)
	case "CANCEL":
		return tr.Cancel(scope, in)
	case "FINISH":
		return tr.Finish(scope, trip.FinishInput{Author: author, Final: emp3Must[trip.MeterObservation](t)(trip.AbsentReading(missing)), Declared: &declared})
	case "HANDOVER":
		return tr.Handover(scope, trip.HandoverInput{Recorder: author, Expected: o.Expected,
			Reason: in.Reason, At: declared.OccurredAt,
			Receiver:         emp3Must[trip.MembershipRef](t)(trip.NewMembershipRef(scope, emp3ID(40+o.Receiver.ID))),
			ReceiverEmployee: emp3Must[trip.EmployeeRef](t)(trip.NewEmployeeRef(scope, emp3ID(30+o.Employee.ID)))})
	case "CLOSE":
		return tr.Close(scope, trip.CloseInput{Closer: author, Absence: missing,
			CloserEmployee: emp3Must[trip.EmployeeRef](t)(trip.NewEmployeeRef(scope, emp3ID(30+o.Employee.ID)))})
	}
	t.Fatalf("unknown command %q", o.Kind)
	return trip.Trip{}, nil
}

// emp3Begun is the trip of member 1 on its own record, after what happened to it.
func emp3Begun(t *testing.T, scope kernel.OrgScope, startedAt int64, before []emp3Order) trip.Trip {
	t.Helper()
	missing := emp3Must[meter.Missing](t)(meter.NewMissing("No reading"))
	declared := orgtimeDeclaration(emp3Minute(startedAt))
	tr := emp3Must[trip.Trip](t)(trip.Start(scope, trip.StartInput{
		Reference: emp3Must[trip.TripRef](t)(trip.NewTripRef(scope, emp3ID(11))),
		Author:    emp3Must[trip.MembershipRef](t)(trip.NewMembershipRef(scope, emp3ID(41))),
		Asset: emp3Must[fleet.AssetRef](t)(fleet.NewAssetRef(scope,
			emp3Must[fleet.AssetID](t)(fleet.ParseAssetID(emp3ID(21))))),
		Driver:    emp3Must[trip.EmployeeRef](t)(trip.NewEmployeeRef(scope, emp3ID(31))),
		Departure: emp3Must[trip.MeterObservation](t)(trip.AbsentReading(missing)), Declared: &declared,
		Zones: orgtime.ReportingZones{Organization: "UTC"}}))
	for _, o := range before {
		tr = emp3Must[trip.Trip](t)(o.apply(t, scope, tr))
	}
	return tr
}

// B-BR-EMP-320 and 323: what the intake answers to a signed event. The steps are those of eventHandler.Apply: the real
// parser, the real trip and the real map of refusals. The hold itself is a row of the store (B-BR-EMP-323).
func TestLeanContractEmp3EventReceipt(t *testing.T) {
	type in struct {
		StartedAt int64
		Before    []emp3Order
		Author    int
		Type      string
		Text      *string
		Minute    int64
	}
	const origin = "https://api.example.invalid"
	scope := emp3Must[kernel.OrgScope](t)(kernel.NewOrgScope(emp3Must[kernel.OrgID](t)(kernel.ParseOrgID(emp3ID(1)))))
	binding := emp3Must[protocol.Binding](t)(protocol.NewBinding(emp3ID(2), origin, emp3ID(1)))
	refused := func(err error) string {
		outcome, err := eventRefusal(err)
		if err == nil {
			if outcome.Result != protocol.Rejected {
				t.Errorf("a refusal that is %s", outcome.Result)
			}
			return outcome.Code
		}
		if code, known := orgapi.Registered(err); known {
			return string(code)
		}
		return protocol.Retry
	}
	leancontract.Replay(t, "emp3/event-receipt", func(c in) string {
		at := orgtimeDeclaration(emp3Minute(c.Minute))
		raw := emp3Must[[]byte](t)(json.Marshal(map[string]any{"schema_version": 1, "operation_id": emp3ID(3),
			"owner_account_id": emp3ID(2),
			"api_origin":       origin, "org_id": emp3ID(1), "membership_id": emp3ID(40 + c.Author), "enrollment_id": emp3ID(4),
			"type": app.EventOperationType, "operation_schema": 1,
			"entity":      map[string]any{"type": app.EventEntityType, "id": emp3ID(80), "expected_revision": nil},
			"occurred_at": orgtime.FormatInstant(at.OccurredAt), "entry_zone": at.EntryZone,
			"device_offset_seconds": at.DeviceOffsetSeconds,
			"depends_on":            []any{}, "soft_references": []any{}, "attachments": []any{},
			"payload": map[string]any{"trip_id": emp3ID(11), "type": c.Type, "text": c.Text}}))
		command, err := app.ParseEvent(emp3Must[protocol.Operation](t)(protocol.Seal(raw, binding)))
		if errors.Is(err, app.ErrMalformed) {
			return "MALFORMED"
		}
		if errors.Is(err, app.ErrUnsupported) {
			return protocol.Retry
		}
		v := emp3Must[app.EventInput](t)(command.Snapshot())
		_, err = emp3Begun(t, scope, c.StartedAt, c.Before).Log(scope, trip.LogbookInput{
			Reference: emp3Must[trip.LogbookRef](t)(trip.NewLogbookRef(scope, v.EventID)),
			Author:    emp3Must[trip.MembershipRef](t)(trip.NewMembershipRef(scope, v.AuthorMembershipID)),
			Type:      string(v.Type), Text: v.Text, Declared: &v.Declared})
		switch {
		case err == nil:
			return protocol.Accepted
		case errors.Is(err, trip.ErrEventAfterFinish):
			return app.TripAlreadyClosed
		}
		return refused(err)
	})
}

// B-BR-EMP-391: the answer of the intake to a pause, a resume and a cancellation of the stored trip.
func TestLeanContractEmp3TripReceipt(t *testing.T) {
	type in struct {
		StartedAt int64
		Before    []emp3Order
		Order     emp3Order
	}
	type out struct {
		Result   string
		Revision int64
	}
	scope := emp3Must[kernel.OrgScope](t)(kernel.NewOrgScope(emp3Must[kernel.OrgID](t)(kernel.ParseOrgID(emp3ID(1)))))
	leancontract.Replay(t, "emp3/trip-receipt", func(c in) out {
		tr := emp3Begun(t, scope, c.StartedAt, c.Before)
		next, err := c.Order.apply(t, scope, tr)
		if code := transitionHold(app.Record{State: tr.State()}, err); code != "" {
			return out{Result: code}
		}
		if err == nil {
			return out{Result: string(protocol.Accepted), Revision: next.Revision()}
		}
		outcome, err := transitionRefusal(err)
		if err != nil {
			code, _ := orgapi.Registered(err)
			return out{Result: string(code)}
		}
		if outcome.Result != protocol.Rejected {
			t.Errorf("%+v: a refusal that is %s", c, outcome.Result)
		}
		return out{Result: outcome.Code}
	})
}

// B-BR-EMP-397: the store compares two people by account, by membership and by every employee record of a merge chain.
// Any one of them is enough, and two people without an account are not the same person for that.
func TestEmp3OnePersonIsKnownByAccountMembershipOrEmployee(t *testing.T) {
	who := func(account, member string, employees ...string) app.Person {
		return app.Person{AccountID: account, MembershipID: member, Employees: employees}
	}
	one := who("a1", "m1", "e1", "e2")
	for name, c := range map[string]struct {
		other app.Person
		same  bool
	}{
		"another account, membership and employee": {who("a9", "m9", "e9"), false},
		"the same account in another membership":   {who("a1", "m9", "e9"), true},
		"the same membership":                      {who("a9", "m1", "e9"), true},
		"an employee record that was merged":       {who("a9", "m9", "e9", "e2"), true},
		"nothing known":                            {who("", ""), false},
	} {
		if samePerson(one, c.other) != c.same || samePerson(c.other, one) != c.same {
			t.Errorf("%s: want %v", name, c.same)
		}
	}
	if samePerson(who("", "", "e1"), who("", "", "e9")) {
		t.Error("two people without an account and a membership were taken as one")
	}
}
