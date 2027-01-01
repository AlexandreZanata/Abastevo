package http

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strconv"
	"time"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

// EMP-TRIP-006 company reads of every trip (B-BR-EMP-703..706, EDR-419).
const (
	ListPath = TripPrefix + "/list"
	ReadPath = TripPrefix + "/{trip_id}/read"
)

// TripRecords accepts only the trip.trip.read policy.
type TripRecords struct{}

func (TripRecords) Check(_ context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	if scope.Validate() != nil || subject.Scope() != scope || facts.Validate(scope) != nil || facts.OrgID != scope.OrgID() || len(rules) == 0 || policy != app.ReadPolicy() {
		return access.ErrUnavailable
	}
	return nil
}

type tripListRequest struct {
	companyRequest
	orgapi.Page
	OperationalState string `json:"operational_state"`
	ReviewState      string `json:"review_state"`
	FromDay          string `json:"from_day"`
	ToDay            string `json:"to_day"`
	Search           string `json:"search"`
}

func (v *tripListRequest) UnmarshalJSON(raw []byte) error {
	type plain tripListRequest
	var in plain
	if err := decodeStrict(raw, &in); err != nil {
		return err
	}
	*v = tripListRequest(in)
	return nil
}

func optionalInstant(at *time.Time) any {
	if at == nil {
		return nil
	}
	return orgtime.FormatInstant(*at)
}

func optionalWord[T ~string](v T) any {
	if v == "" {
		return nil
	}
	return v
}

func projectTripItem(v app.TripItem) map[string]any {
	return map[string]any{"trip_id": v.TripID, "asset_id": v.AssetID, "asset_label": v.AssetLabel, "responsible_membership_id": v.ResponsibleMembershipID, "responsible_name": v.ResponsibleName,
		"started_at": orgtime.FormatInstant(v.StartedAt), "ended_at": optionalInstant(v.EndedAt), "ended_by": optionalWord(v.EndedBy), "reporting_day": v.ReportingDay,
		"operational_state": v.Operational, "review_state": v.Review, "held_records": v.HeldRecords}
}

func projectReading(r app.TripReading) map[string]any {
	out := map[string]any{"kind": optionalWord(r.Kind), "value": nil, "missing_reason": optionalWord(r.MissingReason), "corrected": r.Corrected}
	if r.Value != nil {
		out["value"] = strconv.FormatInt(*r.Value, 10)
	}
	return out
}

func projectTrip(v app.TripView) map[string]any {
	out := projectTripItem(v.TripItem)
	history := make([]map[string]any, 0, len(v.History))
	for _, e := range v.History {
		history = append(history, projectEntry(e))
	}
	timeline := make([]map[string]any, 0, len(v.Timeline))
	for _, f := range v.Timeline {
		timeline = append(timeline, map[string]any{"fact_type": f.Type, "at": orgtime.FormatInstant(f.At), "received_at": orgtime.FormatInstant(f.ReceivedAt), "reason": optionalWord(f.Reason)})
	}
	handovers := make([]map[string]any, 0, len(v.Handovers))
	for _, h := range v.Handovers {
		handovers = append(handovers, map[string]any{"handed_over_at": orgtime.FormatInstant(h.HandedOverAt), "from_name": h.FromName, "to_name": h.ToName, "reason": h.Reason})
	}
	var final, closure any
	if v.Final != nil {
		final = projectReading(*v.Final)
	}
	if v.Closure != nil {
		closure = projectClosure(*v.Closure)
	}
	for key, value := range map[string]any{"revision": v.ReviewRevision, "effective_revision": v.EffectiveRevision, "operational_revision": v.Revision, "received_at": orgtime.FormatInstant(v.ReceivedAt),
		"start_reading": projectReading(v.Start), "final_reading": final, "usage": projectUsage(v.Usage), "history": history, "closure": closure, "handovers": handovers,
		"timeline": timeline, "timeline_truncated": v.TimelineTruncated, "implement_ids": append([]string{}, v.ImplementIDs...), "data_mode": "SYNTHETIC"} {
		out[key] = value
	}
	return out
}

// RegisterRecords mounts the trip list and the read of one trip.
func RegisterRecords(router chi.Router, service app.RecordsService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if !service.Enabled {
		return nil
	}
	if router == nil || missing(service.Repository) || missing(authorization.Source) || missing(authorization.Capabilities) || missing(authorization.Records) || authorization.Now == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	rule := orgapi.Rule{Permission: string(app.ReadPolicy().Permission), CompanyOnly: true, Success: 200}
	if err := guarded.Register(owned, ListPath, gateway, rule, authorization, app.ReadPolicy(), access.CollectionResource{}, func(ctx context.Context, p orgapi.Principal, decision access.Decision, input tripListRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		page, err := input.Page.Normalize()
		if err != nil {
			return nil, orgapi.Malformed
		}
		filter := app.TripFilter{Limit: page.Limit, Operational: trip.State(input.OperationalState), Review: trip.ReviewState(input.ReviewState), FromDay: input.FromDay, ToDay: input.ToDay, Search: input.Search}
		if filter.Validate() != nil {
			return nil, orgapi.Malformed
		}
		// The cursor belongs to every filter; the typed text never enters it.
		binding := fmt.Sprintf("trip.list.v1:%d:%s:%s:%s:%s:%x", page.Limit, input.OperationalState, input.ReviewState, input.FromDay, input.ToDay, sha256.Sum256([]byte(input.Search)))
		if filter.AfterID, err = gateway.OpenCursor(p, ListPath, binding, page.Cursor); err != nil || filter.Validate() != nil {
			return nil, orgapi.Malformed
		}
		result, err := service.List(ctx, p.Scope, actor, decision, filter)
		if err != nil {
			return nil, reviewMapped(err)
		}
		items := make([]map[string]any, 0, len(result.Items))
		for _, v := range result.Items {
			items = append(items, projectTripItem(v))
		}
		next := ""
		if result.NextID != "" {
			if next, err = gateway.SealCursor(p, ListPath, binding, result.NextID); err != nil {
				return nil, orgapi.Unavailable
			}
		}
		return map[string]any{"items": items, "next_cursor": next, "data_mode": "SYNTHETIC"}, nil
	}); err != nil {
		return err
	}
	return guarded.Register(owned, ReadPath, gateway, rule, authorization, app.ReadPolicy(), tripResource{}, func(ctx context.Context, p orgapi.Principal, decision access.Decision, _ reviewReadRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		tripID, err := tripPathID(ctx)
		if err != nil {
			return nil, err
		}
		view, err := service.Read(ctx, p.Scope, actor, decision, tripID)
		if err != nil {
			return nil, reviewMapped(err)
		}
		return projectTrip(view), nil
	})
}
