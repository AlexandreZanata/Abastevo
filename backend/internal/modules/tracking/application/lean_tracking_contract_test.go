package application_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are contracts/lean/Abastevo/Rules/TrackingLive.lean and TrackingRoute.lean: a place, an identifier and a
// text are a number, a mark and a length, and an instant is a number of seconds.

func leanTrackingSecond(s int64) time.Time { return base.Add(time.Duration(s) * time.Second) }

func TestLeanTrackingLiveView(t *testing.T) {
	type fix struct{ Place, Collected, Received int64 }
	type in struct {
		Fix               *fix
		Accuracy          *int32
		Contact, Expires  *int64
		Suspended, Paused bool
		Now, Fresh, Old   int64
	}
	type out struct {
		Place, Collected, Received *int64
		Accuracy                   *int32
		Contact                    *int64
		Freshness                  domain.Freshness
		Paused                     bool
	}
	at := func(s *int64) *time.Time {
		if s == nil {
			return nil
		}
		v := leanTrackingSecond(*s)
		return &v
	}
	back := func(at *time.Time) *int64 {
		if at == nil {
			return nil
		}
		v := int64(at.Sub(base) / time.Second)
		return &v
	}
	leancontract.Replay(t, "tracking/live-view", func(c in) *out {
		record := app.LiveRecord{TripID: "trip", SessionID: "session", SessionState: "RECORDING", TripState: "IN_PROGRESS",
			LastCommunicationAt: at(c.Contact), ExpiresAt: at(c.Expires), Revision: 4}
		if c.Suspended {
			record.SessionState = "SUSPENDED"
		}
		if c.Paused {
			record.TripState = "PAUSED"
		}
		if c.Fix != nil {
			record.Fix = &domain.LiveFix{Lat: int32(c.Fix.Place), Lon: int32(-c.Fix.Place),
				Accuracy: *c.Accuracy, Source: "PHONE",
				CollectedAt: leanTrackingSecond(c.Fix.Collected), ReceivedAt: leanTrackingSecond(c.Fix.Received)}
		}
		view, seen := app.ProjectLiveView(record,
			domain.FreshnessLimits{CurrentSeconds: c.Fresh, StaleSeconds: c.Old}, leanTrackingSecond(c.Now))
		if !seen {
			if view != (app.LiveTripView{}) {
				t.Errorf("%+v: an expired place left something behind", c)
			}
			return nil
		}
		answer := &out{Collected: back(view.CollectedAt), Received: back(view.ReceivedAt), Accuracy: view.Accuracy,
			Contact: back(view.LastCommunicationAt), Freshness: view.Freshness, Paused: view.StatusNote == "viagem pausada"}
		if view.StatusNote != "" && !answer.Paused {
			t.Errorf("%+v: the note is %q", c, view.StatusNote)
		}
		if view.Lat != nil {
			place := int64(*view.Lat)
			if answer.Place = &place; view.Lon == nil || int64(*view.Lon) != -place || view.Source != "PHONE" {
				t.Errorf("%+v: the longitude or the source is of something else", c)
			}
		}
		return answer
	})
}

func TestLeanTrackingRoutePlan(t *testing.T) {
	type point struct {
		Place        int32
		Valid        bool
		Label, Note  int
		Source       domain.WaypointSource
		Own, Station string
	}
	type computation struct {
		Engine, Data    int
		Profile         domain.RouteProfile
		Kind            domain.RouteComputationKind
		Metres, Seconds int64
		Dated           bool
		Line            int
	}
	type in struct {
		Expected    *int64
		Owner       domain.RouteOwnerKind
		OwnerID     string
		Points      []point
		Metres      *int64
		Source      *domain.PlannedDistanceSource
		Computation *computation
	}
	identifiers := map[string]string{"": "", "GOOD": id(7), "BAD": strings.ToUpper("a" + id(7)[1:])}
	leancontract.Replay(t, "tracking/route-plan", func(c in) string {
		command := app.RoutePlanSaveCommand{OperationID: id(9), ExpectedRevision: c.Expected,
			OwnerKind: c.Owner, OwnerID: identifiers[c.OwnerID],
			PlannedDistanceMetres: c.Metres, PlannedDistanceSource: c.Source}
		for _, p := range c.Points {
			w := domain.RouteWaypoint{Label: strings.Repeat("a", p.Label), Note: strings.Repeat("a", p.Note), Source: p.Source,
				PlaceID: identifiers[p.Own], StationID: identifiers[p.Station], Lat: p.Place, Lon: -p.Place}
			if !p.Valid {
				w.Lat = 900_000_001
			}
			command.Waypoints = append(command.Waypoints, w)
		}
		if made := c.Computation; made != nil {
			command.Computation = &app.RouteComputationInput{EngineID: strings.Repeat("e", made.Engine),
				MapDataVersion: strings.Repeat("m", made.Data),
				Profile:        made.Profile, Kind: made.Kind, DistanceMetres: made.Metres, DurationSeconds: made.Seconds,
				Line: make([]domain.Point, made.Line)}
			if made.Dated {
				command.Computation.ComputedAt = base
			}
		}
		sent := slices.Clone(command.Waypoints)
		switch err := command.Validate(); {
		case errors.Is(err, app.ErrMalformed):
			return "MALFORMED"
		case errors.Is(err, domain.ErrRoutePointLimit):
			return "ROUTE_POINT_LIMIT"
		case errors.Is(err, domain.ErrRouteProfileUnsupported):
			return "ROUTE_PROFILE_UNSUPPORTED"
		case errors.Is(err, domain.ErrRouteValidation):
			return "VALIDATION_FAILED"
		case err != nil:
			return err.Error()
		}
		// What is stored keeps the points in the order in which they came, and the planned distance as it was given.
		plan, err := domain.ValidateRoutePlanInput(command.OwnerKind, command.OwnerID, 1, command.Waypoints,
			command.Options, c.Metres, c.Source, id(8))
		if err != nil || len(plan.Waypoints) != len(sent) || (plan.PlannedDistanceMetres == nil) != (c.Metres == nil) ||
			c.Metres != nil && (*plan.PlannedDistanceMetres != *c.Metres || *plan.PlannedDistanceSource != *c.Source) {
			t.Fatalf("%+v: %+v, %v", c, plan, err)
		}
		for i, w := range plan.Waypoints {
			if w.Sequence != i+1 || w.Lat != sent[i].Lat || w.Lon != sent[i].Lon || w.Source != sent[i].Source {
				t.Errorf("point %d of the plan is not the one that was sent", i)
			}
		}
		return "OK"
	})
}
