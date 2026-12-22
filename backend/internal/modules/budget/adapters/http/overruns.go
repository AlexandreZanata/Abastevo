package http

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	OverrunReadPath    = "/v1/orgs/{org_id}/budgets/overrun/read"
	OverrunSavePath    = "/v1/orgs/{org_id}/budgets/overrun/save"
	LineExceptionsPath = "/v1/orgs/{org_id}/budgets/lines/{line_id}/exceptions/list"
)

// ExceptionRequest is the exception of an approval. Null is refused: it would
// otherwise read as an approval without one.
type ExceptionRequest struct{ exception *d.Exception }

func (r *ExceptionRequest) UnmarshalJSON(raw []byte) error {
	var wire struct {
		PolicyRevision int64  `json:"policy_revision"`
		Reason         string `json:"reason"`
		Lines          []struct {
			LineID string `json:"line_id"`
			Over   string `json:"over_centavos"`
		} `json:"lines"`
	}
	if err := httpapi.DecodeJSON(raw, &wire); err != nil {
		return err
	}
	r.exception = &d.Exception{PolicyRevision: wire.PolicyRevision, Reason: wire.Reason}
	for _, line := range wire.Lines {
		r.exception.Lines = append(r.exception.Lines, d.LineOverrun{LineID: line.LineID, Over: centavos(line.Over)})
	}
	return nil
}

// centavos reads a canonical decimal amount. Any other text is -1, which no
// rule accepts.
func centavos(raw string) int64 {
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || strconv.FormatInt(value, 10) != raw {
		return -1
	}
	return value
}

// Value is nil when the approval has no exception.
func (r ExceptionRequest) Value() *d.Exception { return r.exception }

// Refusal answers an approval that a budget refused, for each review that
// consumes one. It is nil for any other error.
func Refusal(err error) error {
	switch {
	case errors.Is(err, app.ErrExceptionDenied):
		return orgapi.MissingPermission(string(app.Policy(true).Permission))
	case errors.Is(err, app.ErrExceptionUnneeded):
		return orgapi.Conflict
	case !errors.Is(err, app.ErrExceeded):
		return nil
	}
	var refusal *app.Refusal
	if !errors.As(err, &refusal) {
		return orgapi.BudgetExceeded
	}
	facts := httpapi.BudgetOverrun{PolicyRevision: refusal.PolicyRevision, Maximum: strconv.FormatInt(refusal.Maximum, 10)}
	for _, line := range refusal.Named {
		facts.Lines = append(facts.Lines, httpapi.BudgetOverrunLine{LineID: line.LineID, PeriodStart: line.PeriodStart, PeriodEnd: line.PeriodEnd, Dimension: string(line.Dimension),
			TargetID: line.TargetID, Category: line.Category, Limit: line.Limit, Over: strconv.FormatInt(line.Over, 10)})
	}
	return orgapi.BudgetOverrun(string(refusal.State), &facts)
}

type overrunRead struct{}

func (overrunRead) Credentials() orgapi.Session { return orgapi.Session{} }
func (r *overrunRead) UnmarshalJSON(raw []byte) error {
	type plain overrunRead
	return httpapi.DecodeJSON(raw, (*plain)(r))
}

// overrunSave sends the whole rule, so an old page cannot drop a maximum that
// it does not know. A maximum of 0 is none.
type overrunSave struct {
	orgapi.Command
	PolicyRevision *int64  `json:"policy_revision"`
	Allowed        *bool   `json:"allowed"`
	Maximum        *string `json:"maximum_centavos"`
}

// RegisterOverruns mounts the overrun rule and the approvals that passed a line.
func RegisterOverruns(router chi.Router, service app.OverrunService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if service == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	authorization.Records = records{}
	read, write := app.Policy(false), app.Policy(true)
	reading := orgapi.Rule{Permission: string(read.Permission), CompanyOnly: true, Success: 200}
	if err := guarded.Register(owned, OverrunReadPath, gateway, reading, authorization, read, records{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, _ overrunRead) (any, error) {
		actor, err := organization.CurrentCompanyActor(ctx)
		if err != nil {
			return nil, orgapi.Unauthenticated
		}
		policy, err := service.ReadOverrunPolicy(ctx, p.Scope, actor, p.MembershipID)
		if err != nil {
			return nil, mapped(err)
		}
		view := map[string]any{"policy_revision": policy.Revision, "allowed": policy.Allowed, "maximum_centavos": strconv.FormatInt(policy.Maximum, 10)}
		if policy.ChangedAt != nil {
			view["changed_at"] = orgtime.FormatInstant(*policy.ChangedAt)
		}
		return view, nil
	}); err != nil {
		return err
	}
	if err := guarded.Register(owned, OverrunSavePath, gateway, orgapi.Rule{Permission: string(write.Permission), CompanyOnly: true, Fresh: true, Write: true, Success: 200}, authorization, write, records{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, in overrunSave) (any, error) {
		actor, err := organization.CurrentCompanyActor(ctx)
		if err != nil {
			return nil, orgapi.Unauthenticated
		}
		if in.Revision != nil || in.PolicyRevision == nil || in.Allowed == nil || in.Maximum == nil {
			return nil, orgapi.ValidationFailed
		}
		revision, replayed, err := service.SaveOverrunPolicy(ctx, p.Scope, actor, p.MembershipID, in.OperationID, *in.PolicyRevision, d.OverrunRule{Allowed: *in.Allowed, Maximum: centavos(*in.Maximum)})
		if err != nil {
			return nil, mapped(err)
		}
		return map[string]any{"policy_revision": revision, "replayed": replayed}, nil
	}); err != nil {
		return err
	}
	return guarded.Register(owned, LineExceptionsPath, gateway, reading, authorization, read, records{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, in list) (any, error) {
		actor, err := organization.CurrentCompanyActor(ctx)
		if err != nil {
			return nil, orgapi.Unauthenticated
		}
		page, err := in.Normalize()
		if err != nil {
			return nil, orgapi.Malformed
		}
		line := chi.URLParamFromCtx(ctx, "line_id")
		binding := fmt.Sprintf("budget.exceptions.v1:%s:%d", line, page.Limit)
		after, err := gateway.OpenCursor(p, LineExceptionsPath, binding, page.Cursor)
		if err != nil || after != "" && !audit.ValidID(after) {
			return nil, orgapi.Malformed
		}
		items, next, err := service.ListLineExceptions(ctx, p.Scope, actor, p.MembershipID, line, after, page.Limit)
		if err != nil {
			return nil, mapped(err)
		}
		if next != "" {
			if next, err = gateway.SealCursor(p, LineExceptionsPath, binding, next); err != nil {
				return nil, orgapi.Unavailable
			}
		}
		return map[string]any{"items": items, "next_cursor": next, "data_mode": "SYNTHETIC"}, nil
	})
}
