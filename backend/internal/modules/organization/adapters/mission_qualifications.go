package adapters

import (
	"context"
	"encoding/json"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// AssessMissionTx only receives candidates eligible in the mission's scope.
// The extra organization-wide maintenance proof precedes all credential reads.
// A result is advisory and never grants the right to start a trip.
func (g *MissionAuthority) AssessMissionTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor trip.MissionActor, member string, v trip.MissionView, page *trip.MissionAssigneePage) error {
	org := scope.OrgID().String()
	guard := ManagementAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}
	if err := guard.CheckManagementTx(ctx, tx, scope, intel.Actor{AccountID: actor.AccountID, SessionID: actor.SessionID}, member, org, intel.PlanPolicy(false), false); err != nil {
		return trip.ErrNotFound
	}
	load := "NONE"
	if v.Plan != nil {
		load = v.Plan.Fields.Load
	}
	db := q.New(tx)
	facts, err := db.QualificationForLoad(ctx, q.QualificationForLoadParams{OrgID: org, Asset: v.AssetID, LoadKind: load, Starts: pgtype.Timestamptz{Time: v.StartsAt, Valid: true}, Ends: pgtype.Timestamptz{Time: v.EndsAt, Valid: true}})
	if err != nil {
		return err
	}
	policy := intel.Qualification{Load: load, Courses: []string{}}
	if facts.Enabled && facts.Policy != "" && (json.Unmarshal([]byte(facts.Policy), &policy) != nil || !policy.Valid() || policy.Load != load) {
		return trip.ErrUnavailable
	}
	page.Requirement = &trip.MissionRequirement{Asset: v.AssetID, Load: load, Revision: policy.Revision, Category: policy.License, Courses: policy.Courses, Enabled: facts.Enabled, MissionRevision: v.Revision}
	status := "NO_RULE"
	if !facts.Enabled {
		status = "DISABLED"
	} else if v.AssetID == "" {
		status = "NO_ASSET"
	}
	ids := make([]string, len(page.Assignees))
	for k, a := range page.Assignees {
		ids[k] = a.EmployeeID
		page.Assignees[k].Readiness = status
	}
	if !facts.Enabled || v.AssetID == "" || len(ids) == 0 || policy.License == "" && len(policy.Courses) == 0 {
		return nil
	}
	keys := make([]string, len(policy.Courses))
	for i, code := range policy.Courses {
		keys[i] = "TRAINING:" + code
	}
	rows, err := db.CandidateCredentials(ctx, q.CandidateCredentialsParams{OrgID: org, Candidates: ids, CourseKeys: keys})
	if err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return trip.ErrUnavailable
	}
	byID := make(map[string]string, len(ids))
	for _, r := range rows {
		var dates map[string]string
		if json.Unmarshal([]byte(r.Courses), &dates) != nil {
			return trip.ErrUnavailable
		}
		byID[r.Employee] = policy.Assess(facts.StartDay, facts.EndDay, r.Categories, r.Expiry, dates)
	}
	for k, a := range page.Assignees {
		if byID[a.EmployeeID] == "" {
			return trip.ErrUnavailable
		}
		page.Assignees[k].Readiness = byID[a.EmployeeID]
	}
	return nil
}
