package application_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	fleetapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-EMP-491 to 494: the four sources of the distance of one trip, the
// travelled distance and the divergence. One unit of time is one minute.
func TestLeanContractEmp4TripDistances(t *testing.T) {
	type in struct {
		State             trip.State
		Start             int64
		Finish            *int64
		Closed            bool
		Meter, Reason     string
		Usage             int64
		From, To          *[2]int64
		Withheld, Session bool
		Quality           domain.Quality
		Distance          *int64
		Metres, Percent   int64
	}
	type out struct {
		Odometer                         *int64
		OdometerReason                   string
		Track                            *int64
		TrackStatus, TrackQuality, Basis string
		Travelled                        *int64
		Signal                           string
		Difference                       *int64
	}
	instant := func(minute int64) time.Time { return tripStart.Add(time.Duration(minute) * time.Minute) }
	reading := func(id int, a *[2]int64) *fleetapp.MeterUsageAnchor {
		if a == nil {
			return nil
		}
		return anchor(id, a[1], instant(a[0]))
	}
	metres := func(s domain.DistanceSource) (*int64, string) {
		if s.Status == domain.SourceOK {
			return &s.Metres, ""
		}
		if s.Metres != 0 {
			t.Errorf("a source without a value has %d metres", s.Metres)
		}
		return nil, string(s.Reason)
	}
	leancontract.Replay(t, "emp4/trip-distances", func(c in) *out {
		record := tripapp.Record{ID: policyID(80), AssetID: assetID, Declared: declaredAt(instant(c.Start)), State: c.State}
		meters := &fakeMeters{}
		if c.Finish != nil {
			record.Finish = &tripapp.FinishRecord{Declared: declaredAt(instant(*c.Finish))}
			meters.answer = fleetapp.MeterUsage{AssetID: assetID, Kind: meter.Odometer, From: instant(c.Start), To: instant(*c.Finish),
				Reason: meter.Insufficient(c.Reason), Usage: c.Usage, Start: reading(1, c.From), End: reading(2, c.To),
				Method: fleetapp.MeterUsageMethod, Revision: 7}
		}
		if c.Closed {
			record.Closure = &tripapp.ClosureRecord{ClosedAt: tripFinish}
		}
		switch c.Meter {
		case "NONE":
			meters.answer, meters.err = fleetapp.MeterUsage{}, fleetapp.ErrNotFound
		case "NOT_READY":
			meters.answer, meters.err = fleetapp.MeterUsage{}, fleetapp.ErrUnavailable
		}
		thresholds, err := domain.NewThresholds(c.Metres, c.Percent)
		if err != nil {
			return nil
		}
		odometer, err := readOdometer(t, record, meters)
		if err != nil {
			if !errors.Is(err, app.ErrUnavailable) {
				t.Fatal(err)
			}
			return nil
		}
		facts := app.DistanceFacts{Trip: record, Withheld: c.Withheld}
		if c.Session {
			facts.SessionID = policyID(90)
		}
		if c.Quality != "" {
			coverage, method := int64(950), domain.DistanceMethod
			facts.Summary = &app.SummaryFacts{Revision: 1, Method: domain.MethodVersion, Quality: c.Quality, CoveragePermille: &coverage,
				ExpectedSeconds: 1000, GapSeconds: 50, Gaps: 1, DistanceMetres: c.Distance, ProcessedAt: tripFinish}
			if c.Distance != nil {
				facts.Summary.DistanceMethod = &method
			}
		}
		view, err := app.ComposeDistances(facts, odometer, thresholds)
		if err != nil {
			if !errors.Is(err, app.ErrUnavailable) {
				t.Fatal(err)
			}
			return nil
		}
		if view.Odometer.Source != odometer.Source || view.Planned.Status != domain.SourceInsufficient || view.Planned.Reason != domain.ReasonNoRoutePlan ||
			view.Estimate.Status != domain.SourceInsufficient || view.Estimate.Reason != domain.ReasonNoRouteCompute {
			t.Errorf("%+v: a source is not its own", c)
		}
		if c.Withheld && (view.GPS != app.TrackDistance{Source: view.GPS.Source}) {
			t.Errorf("%+v: a withheld track left a trace", c)
		}
		var answer out
		answer.Odometer, answer.OdometerReason = metres(view.Odometer.Source)
		answer.Track, answer.TrackStatus = metres(view.GPS.Source)
		if view.GPS.Source.Status != domain.SourceInsufficient {
			answer.TrackStatus = string(view.GPS.Source.Status)
		}
		answer.TrackQuality, answer.Basis = string(view.GPS.Source.Quality), string(view.Travelled.Reason)
		if travelled, basis, known := view.Travelled.Value(); known {
			answer.Travelled, answer.Basis = &travelled, string(basis)
		}
		answer.Signal = string(view.Divergence.Reason)
		if view.Divergence.Status != domain.DivergenceNotEvaluated {
			answer.Signal, answer.Difference = string(view.Divergence.Status), &view.Divergence.Difference
		}
		return &answer
	})
}

func declaredAt(at time.Time) orgtime.Declaration { return orgtime.Declaration{OccurredAt: at} }

func minuteAt(minute int64) time.Time { return base.Add(time.Duration(minute) * time.Minute) }

func minuteOf(instant time.Time) int64 { return int64(instant.Sub(base) / time.Minute) }

// emp4Trip is the stored trip of the models: its start and what happened to it.
type emp4Trip struct {
	Start   int64
	Changes []struct {
		Minute int64
		To     trip.State
	}
}

func (j emp4Trip) record() tripapp.Record {
	r := tripRecord{start: minuteAt(j.Start)}.record()
	for _, c := range j.Changes {
		if c.To == trip.Completed {
			r.Finish = &tripapp.FinishRecord{AuthorMembershipID: id(3), Declared: declaredAt(minuteAt(c.Minute))}
		} else {
			r.Transitions = append(r.Transitions, tripapp.TransitionRecord{From: r.State, To: c.To, Declared: declaredAt(minuteAt(c.Minute))})
		}
		r.State = c.To
	}
	return r
}

// emp4Order is one operation of the session; its author is a member's number.
type emp4Order struct {
	Kind       string
	Permission domain.Permission
	Origin     domain.Origin
	Author     int
	Visible    bool
	Cause      domain.Cause
	Minute     int64
}

func emp4Member(number int) string { return id(map[int]int{1: 3, 2: 5}[number]) }

var emp4Kinds = map[string]string{"START": app.StartOperationType, "RESUME": app.ResumeOperationType, "SUSPEND": app.SuspendOperationType,
	"INTERRUPT": app.InterruptOperationType, "REDUCE": app.ReduceOperationType, "END": app.EndOperationType}

func (o emp4Order) input() app.SessionInput {
	return app.SessionInput{Type: emp4Kinds[o.Kind], OperationID: id(20), SessionID: id(11), TripID: id(21), AuthorMembershipID: emp4Member(o.Author),
		Declared: minuteAt(o.Minute), Origin: o.Origin, Permission: o.Permission, NotificationVisible: o.Visible, Cause: o.Cause}
}

// emp4Stored makes a stored session: opened at 0 by the driver of a trip in
// progress, then every order that the domain accepts.
func emp4Stored(t *testing.T, orders []emp4Order) domain.Session {
	t.Helper()
	facts, err := app.TripFactsAt(scope(t), emp4Trip{}.record(), minuteAt(0))
	if err != nil {
		t.Fatal(err)
	}
	reference, err := domain.NewSessionRef(scope(t), id(11))
	if err != nil {
		t.Fatal(err)
	}
	s, err := domain.Open(scope(t), domain.OpenInput{Session: reference, Trip: facts, Author: facts.Driver, Origin: domain.OriginTripScreen,
		Policy: domain.PolicyOptional, At: minuteAt(0)})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range orders {
		if s, err = app.Decide(scope(t), o.input(), facts, &s, app.PolicyVersion{}); err != nil {
			t.Fatal("a stored session of the models", err)
		}
	}
	return s
}

type emp4Entry struct {
	State      domain.State
	Cause      domain.Cause
	Actor      domain.Actor
	Permission domain.Permission
	Minute     int64
}

func emp4History(s domain.Session) []emp4Entry {
	out := []emp4Entry{}
	for _, h := range s.History() {
		out = append(out, emp4Entry{h.State(), h.Cause(), h.Actor(), h.Permission(), minuteOf(h.At())})
	}
	return out
}

// B-BR-EMP-429 and 432: the state of the trip at an instant and the times in
// which it ran.
func TestLeanContractEmp4TripClock(t *testing.T) {
	type in struct {
		Trip    emp4Trip
		Minutes []int64
	}
	type out struct {
		States []string
		Runs   []bool
	}
	leancontract.Replay(t, "emp4/trip-clock", func(c in) out {
		var got out
		record := c.Trip.record()
		bounds := app.Bounds(record)
		for _, minute := range c.Minutes {
			facts, err := app.TripFactsAt(scope(t), record, minuteAt(minute))
			state := string(facts.State)
			switch {
			case errors.Is(err, app.ErrMalformed):
				state = "MALFORMED"
			case errors.Is(err, app.ErrUnavailable):
				state = "UNAVAILABLE"
			case err != nil:
				t.Fatal(err)
			}
			got.States, got.Runs = append(got.States, state), append(got.Runs, bounds.Running(minuteAt(minute)))
		}
		return got
	})
}

// B-BR-EMP-429: one operation of the session after the stored trip, in the
// order of the intake: the facts at its instant, the trip followed, the
// decision.
func TestLeanContractEmp4SessionOperation(t *testing.T) {
	type in struct {
		Trip   emp4Trip
		Stored *[]emp4Order
		Policy domain.Policy
		Order  emp4Order
	}
	type out struct {
		Result  string
		History []emp4Entry
	}
	leancontract.Replay(t, "emp4/session-operation", func(c in) out {
		refused := func(err error) out {
			for name, kind := range map[string]error{"MALFORMED": app.ErrMalformed, "FORBIDDEN": domain.ErrForbidden, "OFF": app.ErrPolicyOff, "UNAVAILABLE": app.ErrUnavailable} {
				if errors.Is(err, kind) {
					return out{name, []emp4Entry{}}
				}
			}
			t.Fatal(err)
			return out{}
		}
		record, input := c.Trip.record(), c.Order.input()
		facts, err := app.TripFactsAt(scope(t), record, input.Declared)
		if err != nil {
			return refused(err)
		}
		var existing *domain.Session
		if c.Stored != nil {
			s, err := app.FollowTrip(scope(t), record, emp4Stored(t, *c.Stored), input.Declared)
			if err != nil {
				return refused(err)
			}
			existing = &s
		}
		s, err := app.Decide(scope(t), input, facts, existing, app.PolicyVersion{Policy: c.Policy, Revision: 1})
		if err != nil {
			return refused(app.Refusal(err))
		}
		return out{"ACCEPTED", emp4History(s)}
	})
}

// B-BR-EMP-432 and 433: which positions of a batch are stored, and how the
// others are counted.
func TestLeanContractEmp4BatchPositions(t *testing.T) {
	type in struct {
		Trip   emp4Trip
		Stored []emp4Order
		Seen   []int64
		Fixes  [][3]any
	}
	type out struct {
		Fixes                     [][2]any
		Duplicates, Outside, Mock int
	}
	leancontract.Replay(t, "emp4/batch-positions", func(c in) *out {
		batch := app.BatchInput{OperationID: id(200), SessionID: id(11), TripID: id(21), Seq: 7, Source: app.SourcePhone}
		for _, f := range c.Fixes {
			one := app.Fix{At: minuteAt(int64(f[0].(float64))), Accuracy: 8}
			if f[1].(bool) {
				one.Flags |= app.FlagMock
			}
			if f[2].(bool) {
				one.Flags |= app.FlagCoarse
			}
			batch.Fixes = append(batch.Fixes, one)
		}
		var seen []time.Time
		for _, minute := range c.Seen {
			seen = append(seen, minuteAt(minute))
		}
		record := c.Trip.record()
		last := batch.Fixes[len(batch.Fixes)-1].At
		session, err := app.FollowTrip(scope(t), record, emp4Stored(t, c.Stored), last.Add(time.Microsecond))
		if err != nil {
			if !errors.Is(err, app.ErrUnavailable) {
				t.Fatal(err)
			}
			return nil
		}
		segment, err := app.Admit(batch, session, app.Bounds(record), seen)
		if err != nil {
			t.Fatal(err)
		}
		got := out{[][2]any{}, segment.Duplicates, segment.Outside, segment.Mock}
		for _, f := range segment.Fixes {
			got.Fixes = append(got.Fixes, [2]any{float64(minuteOf(f.At)), f.Coarse})
		}
		return &got
	})
}

// B-BR-EMP-431: the limits of one batch, through the sealed operation.
func TestLeanContractEmp4BatchLimits(t *testing.T) {
	type in struct {
		Sequence    int64
		Phone, Boot bool
		Elapsed     *int64
		Lat, Lon    int64
		Dropped     [4]int64
		Fixes       [][7]*int64
	}
	leancontract.Replay(t, "emp4/batch-limits", func(c in) *[][3]int64 {
		list := make([]any, len(c.Fixes))
		for i, f := range c.Fixes {
			list[i] = f
		}
		body := map[string]any{"trip_id": id(21), "seq": c.Sequence, "source": "PHONE", "boot_id": "boot-a1", "base_elapsed_millis": c.Elapsed,
			"base": map[string]any{"lat_e7": c.Lat, "lon_e7": c.Lon}, "fixes": list,
			"dropped": map[string]any{"accuracy": c.Dropped[0], "stale": c.Dropped[1], "jump": c.Dropped[2], "mock": c.Dropped[3]}}
		if !c.Phone {
			body["source"] = "VEHICLE"
		}
		if !c.Boot {
			body["boot_id"] = nil
		}
		command, err := app.ParseBatch(operation(t, app.BatchOperationType, base, body, nil))
		if err != nil {
			if !errors.Is(err, app.ErrMalformed) {
				t.Fatal(err)
			}
			return nil
		}
		batch, err := command.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		got := [][3]int64{}
		for i, f := range batch.Fixes {
			got = append(got, [3]int64{f.At.Sub(base).Milliseconds(), int64(f.Lat), int64(f.Lon)})
			if sent := c.Fixes[i]; int64(f.Accuracy) != *sent[3] || (f.Speed == nil) != (sent[4] == nil) || (f.Bearing == nil) != (sent[5] == nil) || int64(f.Flags) != *sent[6] ||
				f.Speed != nil && int64(*f.Speed) != *sent[4] || f.Bearing != nil && int64(*f.Bearing) != *sent[5] {
				t.Errorf("a value changed: %v", sent)
			}
		}
		return &got
	})
}

// B-BR-EMP-468: the change of the tracking policy.
func TestLeanContractEmp4PolicyChange(t *testing.T) {
	type in struct {
		Operation bool
		Revision  int64
		Policy    string
		Notice    *string
		Since     string
	}
	leancontract.Replay(t, "emp4/policy-change", func(c in) string {
		change := app.PolicyCommandInput{OperationID: policyID(20), ExpectedRevision: c.Revision, Policy: c.Policy, NoticeVersion: c.Notice}
		if !c.Operation {
			change.OperationID = "x"
		}
		change.NoticeInForceAt = policyTime(c.Since)
		command, err := app.NewPolicyCommand(change)
		var field *app.PolicyField
		switch {
		case errors.As(err, &field):
			return field.Field + " " + field.Code
		case errors.Is(err, app.ErrMalformed):
			return "MALFORMED"
		case err != nil:
			t.Fatal(err)
		case command.Enabled() != (c.Policy != "OFF"):
			t.Errorf("%+v: enabled %t", c, command.Enabled())
		}
		return "ACCEPTED"
	})
}

// B-BR-EMP-466: which input of a session is later than that of a summary.
func TestLeanContractEmp4SummaryInput(t *testing.T) {
	type in struct{ Segments, Transitions, OldSegments, OldTransitions int }
	leancontract.Replay(t, "emp4/summary-input", func(c in) bool {
		return app.Watermark{Segments: c.Segments, Transitions: c.Transitions}.Newer(app.Watermark{Segments: c.OldSegments, Transitions: c.OldTransitions})
	})
}

func policyTime(code string) *time.Time {
	switch code {
	case "VALID":
		at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		return &at
	case "OUT_OF_CALENDAR":
		at := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
		return &at
	}
	return nil
}

// B-BR-EMP-469: the stored and the effective policy that a manager reads. Any
// other form is not served.
func TestLeanContractEmp4PolicyView(t *testing.T) {
	type in struct {
		Revision        int64
		Policy, Notice  string
		Since           bool
		Effective       string
		InForce         domain.Policy
		InForceRevision int64
	}
	ctx, scope, actor, decision := policyDecision(t, app.PolicyRead)
	leancontract.Replay(t, "emp4/policy-view", func(c in) bool {
		view := app.PolicyView{Revision: c.Revision, Policy: domain.Policy(c.Policy), NoticeVersion: c.Notice, EffectiveAt: policyTime(c.Effective),
			InForce: c.InForce, InForceRevision: c.InForceRevision}
		if c.Since {
			view.NoticeInForce = policyTime("VALID")
		}
		got, err := app.PolicyService{Enabled: true, Repository: &policyRepository{view: view}}.Read(ctx, scope, actor, decision)
		if err != nil && !errors.Is(err, app.ErrUnavailable) {
			t.Fatal(err)
		}
		if err == nil && got != view {
			t.Errorf("%+v: the answer is not what is stored", c)
		}
		return err == nil
	})
}

// B-BR-EMP-495: the policy in force that a driver reads.
func TestLeanContractEmp4PolicyMine(t *testing.T) {
	type in struct {
		Revision              int64
		Policy, Notice, Since string
	}
	ctx, decision := policyOwnDecision(t)
	scope, actor := policyScope(t, 1), app.PolicyActor{AccountID: policyID(2), SessionID: policyID(3)}
	leancontract.Replay(t, "emp4/policy-mine", func(c in) bool {
		stored := app.PolicyInForce{Revision: c.Revision, Policy: domain.Policy(c.Policy), NoticeVersion: c.Notice, NoticeInForce: policyTime(c.Since)}
		got, err := app.PolicyService{Enabled: true, Repository: &policyRepository{inForce: stored}}.Mine(ctx, scope, actor, decision)
		if err != nil && !errors.Is(err, app.ErrUnavailable) {
			t.Fatal(err)
		}
		if err == nil && got != stored {
			t.Errorf("%+v: the answer is not what is stored", c)
		}
		return err == nil
	})
}

// B-BR-EMP-462, 463 and 465: who found each gap, which the models are given
// as a fact, and the sum of every counter of the stored segments.
func TestEmp4SummaryNamesWhoFoundEachGapAndAddsEveryCounter(t *testing.T) {
	record := app.SessionRecord{ID: policyID(70), TripID: policyID(71), OwnerMembershipID: policyID(72), OperationID: policyID(73), Policy: domain.PolicyExpected, PolicyRevision: 1, OpenedAt: ps(10)}
	add := func(second int, state domain.State, cause domain.Cause, actor domain.Actor, permission domain.Permission) {
		record.Transitions = append(record.Transitions, app.StoredTransition{Seq: len(record.Transitions) + 1, State: state, Cause: cause, Actor: actor, Permission: permission, At: ps(second), OperationID: policyID(73)})
	}
	add(10, domain.NotStarted, domain.CauseNotStarted, domain.ActorDriver, "")
	add(10, domain.Recording, "", domain.ActorDriver, domain.PermissionPrecise)
	add(100, domain.Interrupted, domain.CauseProcessStopped, domain.ActorDevice, "")
	add(200, domain.Recording, "", domain.ActorDriver, domain.PermissionPrecise)
	add(300, domain.Interrupted, domain.CauseStoppedByDriver, domain.ActorDriver, "")
	add(400, domain.Recording, "", domain.ActorDriver, domain.PermissionPrecise)
	add(420, domain.Suspended, domain.CauseTripPaused, domain.ActorTrip, "")
	add(500, domain.Ended, domain.CauseMembershipEnded, domain.ActorServer, "")
	stored := finishedTrip(600)
	stored.Transitions = []tripapp.TransitionRecord{{From: trip.InProgress, To: trip.Paused, Declared: declaredAt(ps(420))}, {From: trip.Paused, To: trip.InProgress, Declared: declaredAt(ps(440))}}
	segments := []app.ProcessingSegment{
		{Seq: 1, Base: ps(10), Received: 1, Duplicates: 2, Outside: 3, Mock: 4, Dropped: app.Dropped{Accuracy: 5, Stale: 6, Jump: 7, Mock: 8}},
		{Seq: 2, Base: ps(20), Received: 10, Duplicates: 20, Outside: 30, Mock: 40, Dropped: app.Dropped{Accuracy: 50, Stale: 60, Jump: 70, Mock: 80}},
	}
	sum, err := app.Summarize(policyScope(t, 1), record, stored, segments)
	if err != nil {
		t.Fatal(err)
	}
	type gap struct {
		from, to int
		reason   domain.Cause
		detector domain.Detector
	}
	want := []gap{{0, 10, domain.CauseNotStarted, domain.DetectedByServer}, {100, 200, domain.CauseProcessStopped, domain.DetectedByDevice},
		{300, 400, domain.CauseStoppedByDriver, domain.DetectedByDevice}, {440, 500, domain.CauseTripPaused, domain.DetectedByServer},
		{500, 600, domain.CauseMembershipEnded, domain.DetectedByServer}}
	var got []gap
	for _, g := range sum.Result.Gaps {
		got = append(got, gap{int(g.From.Sub(p0).Seconds()), int(g.To.Sub(p0).Seconds()), domain.Cause(g.Reason), g.Detector})
	}
	if !slices.Equal(got, want) {
		t.Errorf("gaps %v, want %v", got, want)
	}
	counters := [8]int64{sum.Received, sum.Duplicates, sum.OutsideSession, sum.Mock, sum.DroppedAccuracy, sum.DroppedStale, sum.DroppedJump, sum.DroppedMock}
	if counters != [8]int64{11, 22, 33, 44, 55, 66, 77, 88} {
		t.Errorf("counters %v", counters)
	}
}

// B-BR-EMP-429: what the models leave out: an operation that names another
// session than the stored one, and a trip that changed its driver.
func TestEmp4AnOperationIsOfTheStoredSessionAndOfTheDriverAtItsInstant(t *testing.T) {
	record := emp4Trip{}.record()
	decide := func(o emp4Order, session string, existing *domain.Session) (domain.Session, error) {
		in := o.input()
		in.SessionID = session
		facts, err := app.TripFactsAt(scope(t), record, in.Declared)
		if err != nil {
			t.Fatal(err)
		}
		return app.Decide(scope(t), in, facts, existing, app.PolicyVersion{Policy: domain.PolicyExpected, Revision: 1})
	}
	start := emp4Order{Kind: "START", Permission: domain.PermissionPrecise, Origin: domain.OriginTripScreen, Author: 1, Visible: true, Minute: 10}
	suspend := emp4Order{Kind: "SUSPEND", Author: 1, Cause: domain.CauseLongStationary, Minute: 20}
	resume := start
	resume.Kind, resume.Minute = "RESUME", 30
	for _, c := range []struct {
		stored []emp4Order
		order  emp4Order
	}{
		{[]emp4Order{start}, suspend}, {[]emp4Order{start, suspend}, resume},
		{[]emp4Order{start}, emp4Order{Kind: "INTERRUPT", Author: 1, Cause: domain.CauseStoppedByDriver, Minute: 20}},
		{[]emp4Order{start}, emp4Order{Kind: "REDUCE", Author: 1, Cause: domain.CausePrecisionReduced, Minute: 20}},
		{[]emp4Order{start}, emp4Order{Kind: "END", Author: 1, Cause: domain.CauseMembershipEnded, Minute: 20}},
	} {
		session := emp4Stored(t, c.stored)
		if _, err := decide(c.order, id(11), &session); err != nil {
			t.Errorf("%s of the stored session: %v", c.order.Kind, err)
		}
		if _, err := decide(c.order, id(12), &session); !errors.Is(err, app.ErrUnavailable) {
			t.Errorf("%s of another session: %v", c.order.Kind, err)
		}
	}
	record.Handovers = []tripapp.HandoverRecord{{Revision: 2, FromMembershipID: emp4Member(1), ToMembershipID: emp4Member(2), HandedOverAt: minuteAt(15)}}
	for _, c := range []struct {
		author int
		minute int64
		owner  bool
	}{{1, 14, true}, {2, 14, false}, {1, 15, false}, {2, 15, true}} {
		o := start
		o.Author, o.Minute = c.author, c.minute
		s, err := decide(o, id(11), nil)
		if c.owner && (err != nil || s.Owner().ID() != emp4Member(c.author)) || !c.owner && !errors.Is(err, domain.ErrForbidden) {
			t.Errorf("member %d starts at %d: %v", c.author, c.minute, err)
		}
	}
}
