package domain_test

import (
	"errors"
	"testing"
	"time"

	track "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// emp4Ref is an identity of the models: 0 is an absent one.
type emp4Ref struct{ Organization, ID int }

func (r emp4Ref) session(t *testing.T) track.SessionRef {
	if r.ID == 0 {
		return track.SessionRef{}
	}
	return must(track.NewSessionRef(scopeOf(t, r.Organization), uuid(r.ID)))
}

func (r emp4Ref) trip(t *testing.T) trip.TripRef {
	if r.ID == 0 {
		return trip.TripRef{}
	}
	return must(trip.NewTripRef(scopeOf(t, r.Organization), uuid(20+r.ID)))
}

func (r emp4Ref) member(t *testing.T) trip.MembershipRef {
	if r.ID == 0 {
		return trip.MembershipRef{}
	}
	return must(trip.NewMembershipRef(scopeOf(t, r.Organization), uuid(30+r.ID)))
}

type emp4Facts struct {
	Ref, Driver emp4Ref
	State       trip.State
}

func (f emp4Facts) read(t *testing.T) track.TripFacts {
	return track.TripFacts{Ref: f.Ref.trip(t), Driver: f.Driver.member(t), State: f.State}
}

func emp4At(minute *int) time.Time {
	if minute == nil {
		return time.Time{}
	}
	return at(*minute)
}

func emp4Minute(instant time.Time) int { return int(instant.Sub(baseInstant) / time.Minute) }

type emp4Entry struct {
	State      track.State
	Cause      track.Cause
	Actor      track.Actor
	Permission track.Permission
	Minute     int
}

func emp4History(s track.Session) []emp4Entry {
	out := []emp4Entry{}
	for _, h := range s.History() {
		out = append(out, emp4Entry{h.State(), h.Cause(), h.Actor(), h.Permission(), emp4Minute(h.At())})
	}
	return out
}

func emp4Refusal(t *testing.T, err error) string {
	t.Helper()
	for code, known := range map[string]error{"SCOPE": track.ErrScope, "INVALID": track.ErrInvalid, "FORBIDDEN": track.ErrForbidden,
		"TRACKING_OFF": track.ErrTrackingOff, "PERSONAL_TRIP": track.ErrPersonalTrip, "IMPLICIT_START": track.ErrImplicitStart,
		"SESSION_EXISTS": track.ErrSessionExists, "INVALID_TRANSITION": track.ErrInvalidTransition,
		"TRIP_STATE": track.ErrTripState, "OUT_OF_ORDER": track.ErrOutOfOrder} {
		if errors.Is(err, known) {
			return code
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return ""
}

// B-BR-EMP-421 and 424: every opening, also of a trip that already has a session.
func TestLeanContractEmp4SessionOpen(t *testing.T) {
	defer guard(t)
	type in struct {
		Organization int
		Session      emp4Ref
		Trip         emp4Facts
		Author       emp4Ref
		Origin       track.Origin
		Policy       track.Policy
		Minute       *int
		Existing     *emp4Ref
	}
	type out struct {
		Refusal string
		History []emp4Entry
	}
	leancontract.Replay(t, "emp4/session-open", func(c in) out {
		order := track.OpenInput{Session: c.Session.session(t), Trip: c.Trip.read(t), Author: c.Author.member(t),
			Origin: c.Origin, Policy: c.Policy, At: emp4At(c.Minute)}
		if e := c.Existing; e != nil {
			driver := emp4Ref{e.Organization, 1}.member(t)
			old := must(track.Open(scopeOf(t, e.Organization), track.OpenInput{Session: emp4Ref{e.Organization, 8}.session(t),
				Trip:   track.TripFacts{Ref: e.trip(t), Driver: driver, State: trip.InProgress},
				Author: driver, Origin: track.OriginTripScreen, Policy: track.PolicyOptional, At: at(0)}))
			order.Existing = &old
		}
		s, err := track.Open(scopeOf(t, c.Organization), order)
		if err != nil {
			return out{emp4Refusal(t, err), []emp4Entry{}}
		}
		if s.Reference() != order.Session || s.Trip() != order.Trip.Ref || s.Owner() != order.Author || s.Policy() != c.Policy {
			t.Errorf("%+v: the session is not of what was asked", c)
		}
		return out{"", emp4History(s)}
	})
}

// B-BR-EMP-422 to 426: every command on every state, with the history and the recorded times that it leaves.
func TestLeanContractEmp4SessionTrace(t *testing.T) {
	defer guard(t)
	type order struct {
		Kind         string
		Organization int
		Trip         emp4Facts
		Author       emp4Ref
		Origin       track.Origin
		Permission   track.Permission
		Visible      bool
		Cause        track.Cause
		Minute       *int
	}
	type period struct {
		Start     int
		Stop      *int
		Precision track.Permission
	}
	type out struct {
		Answers    []string
		State      track.State
		Precision  track.Permission
		History    []emp4Entry
		Periods    []period
		Collecting []string
	}
	home, one := scopeOf(t, 1), emp4Ref{1, 1}
	running := emp4Facts{Ref: one, Driver: one, State: trip.InProgress}
	leancontract.Replay(t, "emp4/session-trace", func(orders []order) out {
		s := must(track.Open(home, track.OpenInput{Session: emp4Ref{1, 9}.session(t), Trip: running.read(t), Author: one.member(t),
			Origin: track.OriginTripScreen, Policy: track.PolicyExpected, At: at(0)}))
		first := s
		got := out{Answers: []string{}, Periods: []period{}}
		for _, o := range orders {
			scope, facts, instant := scopeOf(t, o.Organization), o.Trip.read(t), emp4At(o.Minute)
			action := track.DriverAction{Trip: facts, Author: o.Author.member(t), Origin: o.Origin, At: instant,
				Device: track.Device{Permission: o.Permission, NotificationVisible: o.Visible}}
			event := track.Event{Trip: facts, Cause: o.Cause, Author: o.Author.member(t), At: instant}
			var next track.Session
			var err error
			switch o.Kind {
			case "START":
				next, err = s.Start(scope, action)
			case "RESUME":
				next, err = s.Resume(scope, action)
			case "SUSPEND":
				next, err = s.Suspend(scope, event)
			case "INTERRUPT":
				next, err = s.Interrupt(scope, event)
			case "REDUCE":
				next, err = s.ReducePrecision(scope, event)
			case "END":
				next, err = s.End(scope, event)
			case "FOLLOW":
				next, err = s.Follow(scope, facts, instant)
			default:
				t.Fatalf("unknown command %q", o.Kind)
			}
			got.Answers = append(got.Answers, emp4Refusal(t, err))
			if err == nil {
				s = next
			}
		}
		if len(first.History()) != 1 || s.Reference() != first.Reference() || s.Trip() != first.Trip() || s.Owner() != first.Owner() {
			t.Errorf("%+v: a command changed what it received", orders)
		}
		got.State, got.Precision, got.History = s.State(), s.Precision(), emp4History(s)
		for _, p := range s.RecordingPeriods() {
			one := period{Start: emp4Minute(p.Start()), Precision: p.Precision()}
			if end, closed := p.End(); closed {
				stop := emp4Minute(end)
				one.Stop = &stop
			}
			got.Periods = append(got.Periods, one)
		}
		other, paused, over := running, running, running
		other.Driver, paused.State, over.State = emp4Ref{1, 2}, trip.Paused, trip.Completed
		for _, facts := range []emp4Facts{running, other, paused, over} {
			precision, collects, err := s.Collecting(home, facts.read(t))
			if err != nil {
				t.Fatal(err)
			}
			if !collects {
				precision = "NO"
			}
			got.Collecting = append(got.Collecting, string(precision))
		}
		return got
	})
}

// B-BR-EMP-427: the quality of a track, on both sides of each limit.
func TestLeanContractEmp4TrackQuality(t *testing.T) {
	type in struct {
		Expected, Gap, Fixes int64
		Coarse               bool
	}
	type out struct {
		Coverage *int64
		Quality  track.Quality
	}
	leancontract.Replay(t, "emp4/track-quality", func(c in) *out {
		got, err := track.Classify(track.TrackEvidence{ExpectedSeconds: c.Expected, GapSeconds: c.Gap, AcceptedFixes: c.Fixes, Coarse: c.Coarse})
		if err != nil {
			if !errors.Is(err, track.ErrInvalid) || got != (track.Classification{}) {
				t.Errorf("%+v: %v, %v", c, got, err)
			}
			return nil
		}
		answer := out{Quality: got.Quality()}
		if coverage, known := got.Coverage(); known {
			answer.Coverage = &coverage
		}
		return &answer
	})
}

// B-BR-EMP-462, 463 and 464: which positions count, the gaps and the distance of one track. The models measure whole
// metres on one line; here a metre is 90 units of a degree to the north, which are 1.00075 m on the sphere, so no
// rounding moves a figure below 1300 m.
func TestLeanContractEmp4TrackProcess(t *testing.T) {
	type interval struct{ Start, Stop int64 }
	type state struct {
		Start, Stop int64
		Precision   track.Permission
		Reason      track.GapReason
		Detector    track.Detector
	}
	type in struct {
		Running       []interval
		Opened, Ended int64
		States        []state
		EndReason     track.GapReason
		EndDetector   track.Detector
		Fixes         [][4]int64
	}
	type gap struct {
		Start, Stop int64
		Reason      track.GapReason
		Detector    track.Detector
	}
	type out struct {
		Expected, Gap                                  int64
		Coverage                                       *int64
		Quality                                        track.Quality
		Distance                                       *int64
		Accepted, Coarse, Outside, Inaccurate, TooFast int
		Lines                                          int
		Gaps                                           []gap
	}
	instant := func(ms int64) time.Time { return pt0.Add(time.Duration(ms) * time.Millisecond) }
	ms := func(instant time.Time) int64 { return instant.Sub(pt0).Milliseconds() }
	leancontract.Replay(t, "emp4/track-process", func(c in) *out {
		input := track.TrackInput{Opened: instant(c.Opened), Ended: instant(c.Ended), EndReason: c.EndReason, EndDetector: c.EndDetector}
		for _, r := range c.Running {
			input.Running = append(input.Running, track.Interval{From: instant(r.Start), To: instant(r.Stop)})
		}
		for _, s := range c.States {
			input.States = append(input.States, track.Span{From: instant(s.Start), To: instant(s.Stop), Recording: s.Precision != "",
				Precision: s.Precision, Reason: s.Reason, Detector: s.Detector})
		}
		for _, f := range c.Fixes {
			input.Fixes = append(input.Fixes, track.TrackFix{At: instant(f[0]), Lat: int32(90 * f[1]), Accuracy: int32(f[2]), Coarse: f[3] == 1})
		}
		got, err := track.ProcessTrack(input)
		if err != nil {
			if !errors.Is(err, track.ErrInvalid) {
				t.Fatal(err)
			}
			return nil
		}
		answer := out{Expected: got.ExpectedSeconds, Gap: got.GapSeconds, Quality: got.Classification.Quality(), Distance: got.DistanceMetres,
			Accepted: got.Accepted, Coarse: got.CoarseAccepted, Outside: got.RejectedOutside, Inaccurate: got.RejectedAccuracy,
			TooFast: got.RejectedSpeed, Lines: len(got.Lines), Gaps: []gap{}}
		if coverage, known := got.Classification.Coverage(); known {
			answer.Coverage = &coverage
		}
		for _, g := range got.Gaps {
			answer.Gaps = append(answer.Gaps, gap{ms(g.From), ms(g.To), g.Reason, g.Detector})
		}
		return &answer
	})
}
