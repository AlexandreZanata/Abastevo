package adapters

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
)

func (s *Store) Insurance(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, claims bool) (app.InsuranceDesk, error) {
	org := scope.OrgID().String()
	return withOrgReadTx(ctx, s, scope, actor, member, org, app.PlanPolicy(false), false, func(tx pgx.Tx) (app.InsuranceDesk, error) {
		db := q.New(tx)
		var out app.InsuranceDesk
		if claims {
			if err := s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, org, app.ClaimPolicy(false), false); err != nil {
				return out, err
			}
		}
		choice, err := workshopControl(ctx, db, org, "insurance")
		if err != nil {
			return out, err
		}
		out.Enabled = choice == "true"
		out.Policies = []app.InsurancePolicy{}
		if !out.Enabled {
			return out, nil
		}
		rows, err := db.MaintenancePolicies(ctx, org)
		if err != nil {
			return out, err
		}
		indices := make(map[string]int, len(rows))
		for _, p := range rows {
			view := app.InsurancePolicy{ID: p.PolicyID, Number: p.PolicyNumber, Insurer: p.InsurerName, ValidFrom: p.ValidFrom, ExpiryDay: p.ExpiryDay}
			if json.Unmarshal([]byte(p.Assets), &view.Assets) != nil {
				return out, app.ErrUnavailable
			}
			view.State, err = expiryState(q.VisibleComplianceRow{ExpiryDay: p.ExpiryDay, Today: p.Today, LeadDays: 30})
			if err != nil {
				return out, err
			}
			if p.State == "CANCELLED" {
				view.State = "SKIPPED"
			}
			indices[p.PolicyID] = len(out.Policies)
			out.Policies = append(out.Policies, view)
		}
		if !claims {
			return out, nil
		}
		events, err := db.CoveredIncidents(ctx, q.CoveredIncidentsParams{OrgID: org})
		if err != nil {
			return out, err
		}
		for _, e := range events {
			i, ok := indices[e.PolicyID]
			if !ok {
				return out, app.ErrUnavailable
			}
			incident := app.CoveredIncident{ID: e.IncidentID, AssetID: e.AssetID, Day: e.Day, State: e.ClaimState}
			if e.Claim != "" && json.Unmarshal([]byte(e.Claim), &incident.Claim) != nil {
				return out, app.ErrUnavailable
			}
			out.Policies[i].Incidents = append(out.Policies[i].Incidents, incident)
		}
		return out, nil
	})
}

func insuranceLabel(s string, n int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= n && !strings.ContainsFunc(s, unicode.IsControl)
}

// The organization write lock serializes opening and settling, even when
// two overlapping policies cover the same incident.
func coveredClaim(ctx context.Context, tx pgx.Tx, org string, in app.SavePlanInput, out map[string]any) error {
	choice, err := workshopControl(ctx, q.New(tx), org, "insurance")
	if err != nil {
		return err
	}
	if choice == "false" {
		return ErrControlDisabled
	}
	if choice == "" {
		if in.Claim != nil {
			return ErrControlDisabled
		}
		return nil // Historical clients did not send claim dates or a number.
	}
	c := in.Claim
	if c == nil || !insuranceLabel(c.Number, 80) || !validUUID(in.IncidentReportID) {
		return app.ErrInvalid
	}
	opened, err := parseDay(c.OpenedOn)
	if err != nil {
		return app.ErrInvalid
	}
	switch in.ClaimState {
	case "OPEN":
		if c.SettledOn != "" {
			return app.ErrInvalid
		}
	case "SETTLED", "DENIED":
		closed, err := parseDay(c.SettledOn)
		if err != nil || closed.Before(opened) {
			return app.ErrInvalid
		}
	default:
		return app.ErrInvalid
	}
	rows, err := q.New(tx).CoveredIncidents(ctx, q.CoveredIncidentsParams{OrgID: org, Incident: in.IncidentReportID})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.PolicyID != in.PolicyID {
			continue
		}
		day, err := parseDay(r.Day)
		if err != nil || opened.Before(day) {
			return app.ErrInvalid
		}
		if in.ClaimState == "OPEN" {
			if r.ClaimState != "NONE" {
				return app.ErrConflict
			}
		} else {
			if r.ClaimState != "OPEN" {
				return app.ErrConflict
			}
			var before app.InsuranceClaim
			if json.Unmarshal([]byte(r.Claim), &before) != nil {
				return app.ErrUnavailable
			}
			if before.Number != c.Number || before.OpenedOn != c.OpenedOn {
				return app.ErrConflict
			}
		}
		out["insurance_claim"] = c
		out["incident_report_id"] = in.IncidentReportID
		return nil
	}
	return app.ErrInvalid
}
