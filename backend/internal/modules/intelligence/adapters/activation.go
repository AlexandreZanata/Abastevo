package adapters

import (
	"context"
	"strconv"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
)

// Keep the allowlist explicit. New types (especially location data) must
// never become observable merely because they use the same sync transport.
func activationTypes(p app.ActivationPermissions) []string {
	var types []string
	if p.Trips {
		types = append(types, "trip.start", "trip.finish", "trip.event.record", "trip.submit", "trip.pause", "trip.resume", "trip.cancel")
	}
	if p.Meters {
		types = append(types, "meter.reading.record")
	}
	if p.Missions {
		types = append(types, "trip.mission.respond")
	}
	if p.Fuelings {
		types = append(types, "fueling.submit")
	}
	if p.Expenses {
		types = append(types, "expense.submit")
	}
	return types
}

func readActivation(ctx context.Context, q *intelligence.Queries, org string, p app.ActivationPermissions) (*app.ActivationView, error) {
	if p == (app.ActivationPermissions{}) {
		return nil, nil
	}
	out := &app.ActivationView{}
	if p.Invitations {
		counts, err := q.ActivationInvitations(ctx, org)
		if err != nil {
			return nil, err
		}
		out.InvitationsAccepted, out.InvitationsIssued = &counts.Accepted, &counts.Issued
	}
	if p.Missions {
		counts, err := q.ActivationMissions(ctx, org)
		if err != nil {
			return nil, err
		}
		out.MissionsCompleted, out.MissionsCreated = &counts.Completed, &counts.Created
		if counts.Completed > 0 && counts.ElapsedSeconds >= 0 {
			out.SecondsToFirstCompletedMission = &counts.ElapsedSeconds
		}
	}
	if types := activationTypes(p); len(types) > 0 {
		counts, err := q.ActivationSync(ctx, intelligence.ActivationSyncParams{OrgID: org, VisibleTypes: types})
		if err != nil {
			return nil, err
		}
		out.SyncAccepted, out.SyncRejected, out.SyncSentToReview = &counts.Accepted, &counts.Rejected, &counts.SentToReview
		if p.Trips || p.Meters {
			out.SyncPendingReview = &counts.PendingReview
		}
	}
	return out, nil
}

func syncReviewValue(activation *app.ActivationView) app.KPIValueView {
	value := app.KPIValueView{IndicatorID: "IND-015", NamePT: "Envios offline aguardando decisão", Unit: "count", MethodVersion: intel.KPIVersion}
	if activation == nil || activation.SyncPendingReview == nil {
		value.Status, value.InsufficiencyReason = "INSUFFICIENT_DATA", string(intel.ReasonMethodUnsupported)
		return value
	}
	value.Status, value.Numerator = "COMPUTED", *activation.SyncPendingReview
	value.DisplayValue = strconv.FormatInt(value.Numerator, 10)
	return value
}
