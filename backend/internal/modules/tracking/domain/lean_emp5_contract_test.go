package domain

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are contracts/lean/Abastevo/Rules/Emp5Live.lean and Emp5Route.lean: a place, a product or a station is a
// number and an instant is a number of seconds.

// leanEpoch is the second zero of leanSecond.
var leanEpoch = leanSecond(0).Unix()

type leanLiveFix struct{ Place, Collected, Received int64 }

func leanSecondOf(s *int64) *time.Time {
	if s == nil {
		return nil
	}
	at := leanSecond(*s)
	return &at
}

func TestLeanEmp5LivePlace(t *testing.T) {
	type in struct {
		Fixes           []leanLiveFix
		Ended           *int64
		Now, Fresh, Old int64
	}
	type seen struct {
		Fix       *leanLiveFix
		Freshness Freshness
	}
	type out struct {
		Contact  *int64
		Revision int64
		Seen     *seen
	}
	leancontract.Replay(t, "emp5/live-place", func(c in) out {
		var position LivePosition
		for _, f := range c.Fixes {
			next, err := AdvanceLivePosition(position, LiveFix{CollectedAt: leanSecond(f.Collected),
				ReceivedAt: leanSecond(f.Received),
				Lat:        int32(f.Place), Lon: int32(-f.Place), Accuracy: 5})
			if err != nil {
				t.Fatalf("%+v: %v", f, err)
			}
			position = next
		}
		answer := out{Revision: position.Revision}
		if position.LastCommunicationAt != nil {
			contact := position.LastCommunicationAt.Unix() - leanEpoch
			answer.Contact = &contact
		}
		// The stored deadline and the end of the trip must agree on what is still visible.
		ended := leanSecondOf(c.Ended)
		var deadline *time.Time
		if ended != nil {
			at := ended.Add(LivePositionRetention)
			deadline = &at
		}
		gone := LivePositionExpired(ended, leanSecond(c.Now))
		if gone != LivePositionExpiryReached(deadline, leanSecond(c.Now)) {
			t.Errorf("%+v: the end of the trip and the stored deadline disagree", c)
		}
		if gone {
			return answer
		}
		freshness, _, err := EvaluateFreshness(position, leanSecond(c.Now), FreshnessLimits{CurrentSeconds: c.Fresh,
			StaleSeconds: c.Old})
		if err != nil {
			t.Fatal(err)
		}
		answer.Seen = &seen{Freshness: freshness}
		if f := position.Fix; f != nil {
			if f.Lon != -f.Lat {
				t.Errorf("%+v: the latitude and the longitude are of two fixes", c)
			}
			answer.Seen.Fix = &leanLiveFix{Place: int64(f.Lat), Collected: f.CollectedAt.Unix() - leanEpoch,
				Received: f.ReceivedAt.Unix() - leanEpoch}
		}
		return answer
	})
}

func TestLeanEmp5RawTrack(t *testing.T) {
	type expiry struct {
		Ended *int64
		Days  int
		Now   int64
	}
	leancontract.Replay(t, "emp5/raw-expiry", func(c expiry) string {
		gone, err := RawTrackExpired(leanSecondOf(c.Ended), c.Days, leanSecond(c.Now))
		switch {
		case err != nil:
			return "REFUSED"
		case gone:
			return "GONE"
		}
		return "KEPT"
	})
	type trim struct {
		Fixes []int64
		End   *int64
	}
	type trimmed struct {
		Kept    []int64
		Trimmed int
	}
	leancontract.Replay(t, "emp5/raw-trim", func(c trim) trimmed {
		var fixes []TrackFix
		for _, at := range c.Fixes {
			fixes = append(fixes, TrackFix{At: leanSecond(at)})
		}
		kept, count := TrimFixesAfterEnd(fixes, leanSecondOf(c.End))
		answer := trimmed{Kept: []int64{}, Trimmed: count}
		for _, f := range kept {
			answer.Kept = append(answer.Kept, f.At.Unix()-leanEpoch)
		}
		return answer
	})
}

type leanPrice struct {
	Source, Product, Unit, Payment int
	Milli, Age                     int64
}

func (p *leanPrice) reference() *FuelPriceReference {
	if p == nil {
		return nil
	}
	return &FuelPriceReference{SourceKind: PriceSourceKind(fmt.Sprint("SOURCE", p.Source)),
		Product: leanProduct(p.Product), Unit: fmt.Sprint("UNIT", p.Unit),
		PaymentCondition: fmt.Sprint("PAYMENT", p.Payment), PriceMilliBRL: p.Milli, AgeSeconds: p.Age}
}

func leanProduct(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprint("PRODUCT", n)
}

type leanStation struct {
	ID              int
	Price           *leanPrice
	Metres, Seconds int64
	Paid, Agreement bool
}

type leanRequest struct {
	Product                 int
	Volume, Metres, Seconds int64
	Consumption             *[2]int64
	Fresh                   int64
	Reference               *leanPrice
}

func (r leanRequest) evaluate(s leanStation) (SuggestionEvaluation, error) {
	var consumption *AssetConsumptionRef
	if r.Consumption != nil {
		consumption = &AssetConsumptionRef{DistanceMetres: r.Consumption[0], VolumeMilli: r.Consumption[1]}
	}
	return EvaluateSuggestion(leanProduct(r.Product), r.Volume, r.Metres, r.Seconds, consumption, r.Fresh,
		r.Reference.reference(),
		StationCandidate{StationID: fmt.Sprint(s.ID), Price: s.Price.reference(), RouteTotalMetres: s.Metres,
			RouteTotalSeconds: s.Seconds,
			HasPaidPlan:       s.Paid, HasActiveAgreement: s.Agreement})
}

func TestLeanEmp5Suggestion(t *testing.T) {
	type in struct {
		Request leanRequest
		Station leanStation
	}
	type out struct {
		ID                                           int
		Metres, Seconds                              int64
		Fuel, Cost, Reference, Candidate, Gross, Net *int64
		Comparable                                   bool
		Reason                                       string
		Exceeds                                      bool
	}
	leancontract.Replay(t, "emp5/suggestion", func(c in) *out {
		got, err := c.Request.evaluate(c.Station)
		if err != nil {
			return nil
		}
		return &out{ID: c.Station.ID, Metres: got.DetourMetres, Seconds: got.DetourSeconds, Fuel: got.DetourFuelMilli,
			Cost:      got.DetourCostCentavos,
			Reference: got.ReferenceCentavos, Candidate: got.CandidateCentavos, Gross: got.GrossDiffCentavos,
			Net:        got.NetDiffCentavos,
			Comparable: got.Comparable, Reason: got.ComparisonReason, Exceeds: got.DetourExceedsDiff}
	})
}

func TestLeanEmp5SuggestionRank(t *testing.T) {
	type in struct {
		Request  leanRequest
		Stations []leanStation
	}
	leancontract.Replay(t, "emp5/suggestion-rank", func(c in) []int {
		var evaluations []SuggestionEvaluation
		for _, s := range c.Stations {
			e, err := c.Request.evaluate(s)
			if err != nil {
				t.Fatal(err)
			}
			evaluations = append(evaluations, e)
		}
		order := []int{}
		for _, e := range RankSuggestions(evaluations) {
			var id int
			if _, err := fmt.Sscan(e.StationID, &id); err != nil {
				t.Fatal(err)
			}
			order = append(order, id)
		}
		return order
	})
}

func TestLeanEmp5RoutePoints(t *testing.T) {
	type in struct{ Places []int32 }
	leancontract.Replay(t, "emp5/route-points", func(c in) string {
		var points []RouteWaypoint
		for _, p := range c.Places {
			points = append(points, RouteWaypoint{Label: "Stop", Source: WaypointCoordinates, Lat: p, Lon: -p})
		}
		plan, err := ValidateRoutePlanInput(RouteOwnerTrip, "9b000000-0000-4000-8000-000000000001", 1, points,
			RouteOptions{}, nil, nil, "")
		switch {
		case errors.Is(err, ErrRoutePointLimit):
			return "ROUTE_POINT_LIMIT"
		case errors.Is(err, ErrRouteValidation):
			return "VALIDATION_FAILED"
		case err != nil:
			return err.Error()
		}
		for i, w := range plan.Waypoints {
			if w.Sequence != i+1 || w.Lat != c.Places[i] {
				t.Errorf("%v: point %d is %+v", c.Places, i, w)
			}
		}
		return "OK"
	})
}
