package meter_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractMeterEntry(t *testing.T) {
	type in struct {
		Kind          meter.Kind
		Form          meter.EntryForm
		Text, Minutes string
		Modulus       *int64
	}
	leancontract.Replay(t, "money/meter-entry", func(c in) *int64 {
		value, err := meter.ParseEntry(c.Kind, c.Form, c.Text, c.Minutes, c.Modulus)
		if err != nil {
			return nil
		}
		if value.Kind() != c.Kind {
			t.Errorf("%+v became a %s", c, value.Kind())
		}
		count := value.Count()
		return &count
	})
}

// leanPoint is a reading of the models: its instants are Unix nanoseconds.
type leanPoint struct {
	ID                        string
	Value, Occurred, Received int64
}

type leanEntry struct {
	leanPoint
	State meter.State
	Flags []meter.Flag
}

func (p leanPoint) point() meter.Point {
	return meter.Point{ID: p.ID, Value: p.Value, OccurredAt: time.Unix(0, p.Occurred),
		ReceivedAt: time.Unix(0, p.Received)}
}

func leanSeries(series []leanEntry) []meter.Entry {
	entries := make([]meter.Entry, len(series))
	for i, e := range series {
		entries[i] = meter.Entry{Point: e.point(), State: e.State, Flags: e.Flags}
	}
	return entries
}

func leanPlausibility(t *testing.T, limit, skew int64) meter.Plausibility {
	t.Helper()
	p, err := meter.NewPlausibility(limit, skew)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLeanContractMeterVerdict(t *testing.T) {
	type in struct {
		Kind        meter.Kind
		Limit, Skew int64
		Modulus     *int64
		Series      []leanEntry
		Candidate   leanPoint
	}
	type out struct {
		State          meter.State
		Flags          []meter.Flag
		Retroactive    bool
		Previous, Next string
	}
	leancontract.Replay(t, "money/meter-verdict", func(c in) out {
		policy := leanPlausibility(t, c.Limit, c.Skew)
		got, err := policy.CheckMeter(c.Kind, c.Modulus, leanSeries(c.Series), c.Candidate.point())
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		return out{State: got.State, Flags: append([]meter.Flag{}, got.Flags...), Retroactive: got.Retroactive,
			Previous: got.Previous, Next: got.Next}
	})
}

func TestLeanContractMeterReevaluate(t *testing.T) {
	type in struct {
		Kind        meter.Kind
		Limit, Skew int64
		Modulus     *int64
		Series      []leanEntry
	}
	type out struct {
		ID    string
		State meter.State
		Flags []meter.Flag
	}
	leancontract.Replay(t, "money/meter-reevaluate", func(c in) []out {
		changes, err := leanPlausibility(t, c.Limit, c.Skew).ReevaluateMeter(c.Kind, c.Modulus, leanSeries(c.Series))
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		after := make([]out, len(c.Series))
		for i, e := range c.Series {
			after[i] = out{ID: e.ID, State: e.State, Flags: append([]meter.Flag{}, e.Flags...)}
			for _, change := range changes {
				if change.ID == e.ID {
					after[i].State, after[i].Flags = change.Verdict.State, append([]meter.Flag{}, change.Verdict.Flags...)
				}
			}
		}
		return after
	})
}

// leanStart is the second zero of the models that count in seconds.
var leanStart = time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)

func leanSecond(n int64) time.Time { return leanStart.Add(time.Duration(n) * time.Second) }

func leanOptional(n *int64) *int64 {
	if n == nil {
		return nil
	}
	copied := *n
	return &copied
}

func TestLeanContractMeterUsage(t *testing.T) {
	type span struct {
		Meter         string
		Reason        meter.SegmentReason
		Opened        int64
		Closed, Close *int64
		Open          int64
	}
	type anchor struct {
		ID, Span        int
		Value, Occurred int64
	}
	type in struct {
		From, To int64
		Spans    []span
		Anchors  []anchor
	}
	type out struct {
		Between, Before, After                meter.Insufficient
		BetweenValue, BeforeValue, AfterValue int64
		From, To                              int
	}
	leancontract.Replay(t, "money/meter-usage", func(c in) out {
		spans := make([]meter.Span, len(c.Spans))
		for i, s := range c.Spans {
			spans[i] = meter.Span{ID: fmt.Sprint("s", i), Meter: s.Meter, Reason: s.Reason,
				OpenedAt: leanSecond(s.Opened), Open: s.Open,
				Close: leanOptional(s.Close)}
			if s.Closed != nil {
				spans[i].Closed, spans[i].ClosedAt = true, leanSecond(*s.Closed)
			}
		}
		anchors := make([]meter.Anchor, len(c.Anchors))
		for i, a := range c.Anchors {
			anchors[i] = meter.Anchor{ID: fmt.Sprint(a.ID), Segment: fmt.Sprint("s", a.Span), Value: a.Value,
				OccurredAt: leanSecond(a.Occurred), ReceivedAt: leanSecond(a.Occurred)}
		}
		// The store may answer in any order; the track sorts.
		slices.Reverse(anchors)
		track, err := meter.NewTrack(meter.Odometer, spans, anchors)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		between, err := track.Between(leanSecond(c.From), leanSecond(c.To))
		before, beforeErr := track.Cumulative(leanSecond(c.From))
		after, afterErr := track.Cumulative(leanSecond(c.To))
		if err = errors.Join(err, beforeErr, afterErr); err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		got := out{Between: between.Reason, BetweenValue: between.Value, Before: before.Reason, BeforeValue: before.Value,
			After: after.Reason, AfterValue: after.Value}
		for _, a := range c.Anchors {
			if fmt.Sprint(a.ID) == between.From {
				got.From = a.ID
			}
			if fmt.Sprint(a.ID) == between.To {
				got.To = a.ID
			}
		}
		return got
	})
}

func TestLeanContractMeterBoundary(t *testing.T) {
	type in struct {
		Plan                       string
		Kind                       meter.Kind
		Modulus, Final, NewModulus *int64
		At, After                  int64
		Target                     string
		Series                     []leanEntry
	}
	type out struct {
		Previous string
		Close    *int64
		Open     int64
		Implied  *int64
	}
	leancontract.Replay(t, "money/meter-boundary", func(c in) *out {
		series := make([]meter.Entry, len(c.Series))
		for i, e := range c.Series {
			series[i] = meter.Entry{Point: meter.Point{ID: e.ID, Value: e.Value, OccurredAt: leanSecond(e.Occurred),
				ReceivedAt: leanSecond(e.Received)}, State: e.State, Flags: e.Flags}
		}
		var got meter.Boundary
		var err error
		switch c.Plan {
		case "REPLACEMENT":
			got, err = meter.PlanReplacement(c.Kind, c.Modulus, series, leanSecond(c.At), c.Final, c.NewModulus, c.After)
		case "RESET":
			got, err = meter.PlanReset(c.Kind, c.Modulus, series, leanSecond(c.At), *c.Final, c.After)
		case "ROLLOVER":
			got, err = meter.PlanRollover(c.Kind, c.Modulus, series, c.Target)
		}
		if err != nil {
			return nil
		}
		answer := &out{Previous: got.Previous, Close: got.Close, Open: got.Open}
		if got.Reason == "" {
			answer.Implied = &got.Implied
		} else if got.Reason != meter.MeterGap || got.Implied != 0 {
			t.Errorf("%+v: %+v", c, got)
		}
		return answer
	})
}
