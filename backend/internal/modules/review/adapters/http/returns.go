package http

import (
	"context"
	"fmt"
	"regexp"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type returnRequest struct {
	companyRequest
	orgapi.Page
	NoticeID string
}

var returnCursor = regexp.MustCompile("^[A-Za-z0-9_-]+$")

func (v *returnRequest) UnmarshalJSON(raw []byte) error {
	var in struct {
		Limit    *int    `json:"limit"`
		Cursor   *string `json:"cursor"`
		NoticeID *string `json:"notice_id"`
	}
	if decodePeriod(raw, &in) != nil ||
		in.Limit != nil && (*in.Limit < 1 || *in.Limit > 100) ||
		in.Cursor != nil && (len(*in.Cursor) > 2048 || !returnCursor.MatchString(*in.Cursor)) ||
		in.NoticeID != nil && (in.Cursor != nil || !validID(*in.NoticeID)) {
		return orgapi.Malformed
	}
	*v = returnRequest{}
	if in.Limit != nil {
		v.Limit = *in.Limit
	}
	if in.Cursor != nil {
		v.Cursor = *in.Cursor
	}
	if in.NoticeID != nil {
		v.NoticeID = *in.NoticeID
	}
	return nil
}

type returnRecords struct{ policy access.Policy }

func (r returnRecords) Resolve(_ context.Context, scope kernel.OrgScope, subject access.Subject) (permissions.ResourceFacts, error) {
	return permissions.ResourceFacts{OrgID: scope.OrgID(), ID: subject.MembershipID(), AssignedTo: subject.MembershipID()}, nil
}

func (r returnRecords) Check(_ context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	if scope.Validate() != nil || subject.Scope() != scope || policy != r.policy || facts.Validate(scope) != nil ||
		facts.OrgID != scope.OrgID() || facts.ID != subject.MembershipID() || facts.AssignedTo != subject.MembershipID() || len(rules) == 0 {
		return access.ErrUnavailable
	}
	return nil
}

// RegisterReturns keeps every source behind its existing company-only own
// policy. The path chooses the source, never the request or notice data.
func RegisterReturns(router chi.Router, reader app.ReturnReader, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if missing(reader) {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	for _, source := range []struct{ record, path string }{
		{app.FuelingApproval, "/v1/orgs/{org_id}/fuelings/mine/returns/list"},
		{app.ExpenseApproval, "/v1/orgs/{org_id}/expenses/mine/returns/list"},
		{app.TripRecord, "/v1/orgs/{org_id}/trips/mine/returns/list"},
	} {
		policy := app.ReturnPolicy(source.record)
		records := returnRecords{policy}
		authorization.Records = records
		rule := orgapi.Rule{Permission: string(policy.Permission), CompanyOnly: true, Success: 200}
		err := guarded.Register(owned, source.path, gateway, rule, authorization, policy, records, func(ctx context.Context, p orgapi.Principal, decision access.Decision, input returnRequest) (any, error) {
			actor, err := currentActor(ctx)
			if err != nil {
				return nil, err
			}
			page, err := input.Page.Normalize()
			if err != nil {
				return nil, orgapi.Malformed
			}
			binding := fmt.Sprintf("returns.v1:%d", page.Limit)
			after, err := gateway.OpenCursor(p, source.path, binding, page.Cursor)
			filter := app.ReturnFilter{Record: source.record, Limit: page.Limit, AfterID: after, NoticeID: input.NoticeID}
			if err != nil || !filter.Valid() {
				return nil, orgapi.Malformed
			}
			rows, err := reader.OwnReturns(ctx, p.Scope, actor, decision, filter)
			if err != nil {
				return nil, periodMapped(err)
			}
			next := ""
			if len(rows) > page.Limit {
				rows = rows[:page.Limit]
				next, err = gateway.SealCursor(p, source.path, binding, rows[len(rows)-1].RecordID)
				if err != nil {
					return nil, orgapi.Unavailable
				}
			}
			items := make([]map[string]string, 0, len(rows))
			for _, row := range rows {
				items = append(items, map[string]string{"record_id": row.RecordID, "reason": row.Reason, "returned_at": orgtime.FormatInstant(row.ReturnedAt)})
			}
			mode := "SYNTHETIC"
			if orgapi.InPilot(ctx) {
				mode = "PILOT"
			}
			return map[string]any{"items": items, "next_cursor": next, "data_mode": mode}, nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
