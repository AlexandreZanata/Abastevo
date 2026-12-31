package meter_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-EMP-482 and 489: usage between two instants, the running total and the
// display that never changed, with the two examples of the contract.
func TestLeanContractEmp4MeterUsage(t *testing.T) {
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
	type between struct {
		Reason   meter.Insufficient
		Value    int64
		From, To int
	}
	type total struct {
		Reason            meter.Insufficient
		Value, Equivalent int64
		To                int
	}
	type out struct {
		Between *between
		Total   total
	}
	leancontract.Replay(t, "emp4/meter-usage", func(c in) out {
		var spans []meter.Span
		for i, s := range c.Spans {
			one := meter.Span{ID: fmt.Sprint("s", i), Meter: s.Meter, Reason: s.Reason, OpenedAt: leanSecond(s.Opened), Open: s.Open, Close: leanOptional(s.Close)}
			if s.Closed != nil {
				one.Closed, one.ClosedAt = true, leanSecond(*s.Closed)
			}
			spans = append(spans, one)
		}
		numbers := map[string]int{"": 0}
		var anchors []meter.Anchor
		for _, a := range c.Anchors {
			one := meter.Anchor{ID: fmt.Sprint("r", a.ID), Segment: fmt.Sprint("s", a.Span), Value: a.Value, OccurredAt: leanSecond(a.Occurred), ReceivedAt: leanSecond(a.Occurred)}
			anchors, numbers[one.ID] = append(anchors, one), a.ID
		}
		slices.Reverse(anchors)
		track, err := meter.NewTrack(meter.Odometer, spans, anchors)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		sum, err := track.Cumulative(leanSecond(c.To))
		if err != nil || sum.Known() != (sum.Reason == "") || sum.From != "" {
			t.Fatalf("%+v: %+v, %v", c, sum, err)
		}
		answer := out{Total: total{Reason: sum.Reason, Value: sum.Value, Equivalent: sum.Equivalent, To: numbers[sum.To]}}
		got, err := track.Between(leanSecond(c.From), leanSecond(c.To))
		if err != nil {
			if !errors.Is(err, meter.ErrInvalid) || got != (meter.Figure{}) {
				t.Errorf("%+v: %+v, %v", c, got, err)
			}
			return answer
		}
		answer.Between = &between{Reason: got.Reason, Value: got.Value, From: numbers[got.From], To: numbers[got.To]}
		return answer
	})
}
