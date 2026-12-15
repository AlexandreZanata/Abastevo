package http

import (
	"context"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type ownTripReadRequest struct{ companyRequest }

func (v *ownTripReadRequest) UnmarshalJSON(raw []byte) error {
	type plain ownTripReadRequest
	var in plain
	if err := decodeStrict(raw, &in); err != nil {
		return err
	}
	*v = ownTripReadRequest(in)
	return nil
}

const OwnReviewPath = TripPrefix + "/mine/{trip_id}/review/read"

func registerOwnRead(router chi.Router, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization, path string,
	read func(context.Context, orgapi.Principal, access.Decision, app.ReviewActor, string) (any, error)) error {
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	return guarded.Register(owned, path, gateway, handoverRule(app.OwnTripsAction), authorization, app.HandoverPolicy(app.OwnTripsAction), ownMissions{}, func(ctx context.Context, p orgapi.Principal, decision access.Decision, _ ownTripReadRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		tripID, err := tripPathID(ctx)
		if err != nil {
			return nil, err
		}
		return read(ctx, p, decision, actor, tripID)
	})
}

// RegisterOwnReview mounts the field submitter's decision under the own-trips policy.
func RegisterOwnReview(router chi.Router, service app.OwnReviewService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if !service.Enabled {
		return nil
	}
	if router == nil || missing(service.Repository) || missing(authorization.Source) || missing(authorization.Capabilities) || missing(authorization.Records) || authorization.Now == nil {
		return app.ErrUnavailable
	}
	return registerOwnRead(router, cookies, gateway, authorization, OwnReviewPath, func(ctx context.Context, p orgapi.Principal, decision access.Decision, actor app.ReviewActor, tripID string) (any, error) {
		v, err := service.Read(ctx, p.Scope, actor, decision, tripID)
		if err != nil {
			return nil, reviewMapped(err)
		}
		return map[string]any{"trip_id": v.TripID, "review_state": v.State, "sequence": v.Sequence, "revision": v.Revision,
			"reason": v.Reason, "recorded_at": orgtime.FormatInstant(v.RecordedAt), "data_mode": "SYNTHETIC"}, nil
	})
}
