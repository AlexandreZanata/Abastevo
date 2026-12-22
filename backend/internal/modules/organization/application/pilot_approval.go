package application

import (
	"context"
	"encoding/json"
	"math"
	"time"

	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	adminrules "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/jackc/pgx/v5"
)

// ApprovePilotAction is the operator action recorded for an approved pilot.
const ApprovePilotAction = "admin.organization.approve"

// WaitingPilotLimit bounds one answer; the oldest requests come first.
const WaitingPilotLimit = 50

// WaitingPilot is what the operator needs to decide one request
// (B-BR-EMP-647): the reference the company sees, its name and the date.
type WaitingPilot struct {
	privateOnboarding
	OrganizationID string
	Name           string
	Revision       int64
	RequestedAt    time.Time
}

type PilotApprovalRepository interface {
	WaitingPilots(context.Context) (items []WaitingPilot, more bool, err error)
	ApprovePilotTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, sessionID, operationID string, revision int64) (int64, error)
}

type PilotApprovalService struct {
	Enabled    bool
	Runner     FreshOperatorRunner
	Repository PilotApprovalRepository
}

func (s PilotApprovalService) Waiting(ctx context.Context) ([]WaitingPilot, bool, error) {
	if !s.Enabled {
		return nil, false, ErrSurfaceDisabled
	}
	if s.Repository == nil {
		return nil, false, ErrUnavailable
	}
	return s.Repository.WaitingPilots(ctx)
}

// Approve opens the operational capability of one waiting pilot. The owner
// still concludes the setup; nothing else about the company changes.
func (s PilotApprovalService) Approve(ctx context.Context, scope kernel.OrgScope, m admin.Mutation, revision int64) (admin.MutationResult, error) {
	if !s.Enabled {
		return admin.MutationResult{}, ErrSurfaceDisabled
	}
	if scope.Validate() != nil {
		return admin.MutationResult{}, d.ErrScope
	}
	if revision < 1 || revision == math.MaxInt64 || m.Action != ApprovePilotAction || m.TargetType != "organization" ||
		m.TargetID != scope.OrgID().String() || !canonicalID(m.Key) || !canonicalID(m.SessionID) ||
		!adminrules.ValidHash(m.RequestHash) || !adminrules.ValidReason(m.Reason) {
		return admin.MutationResult{}, d.ErrInvalid
	}
	if s.Runner == nil || s.Repository == nil {
		return admin.MutationResult{}, ErrUnavailable
	}
	return s.Runner.MutateFresh(ctx, m, func(ctx context.Context, tx pgx.Tx) (admin.MutationResult, []admin.AuditEvent, error) {
		capability, err := s.Repository.ApprovePilotTx(ctx, tx, scope, m.SessionID, m.Key, revision)
		if err != nil {
			return admin.MutationResult{}, nil, err
		}
		before, _ := json.Marshal(map[string]any{"approved": false})
		after, _ := json.Marshal(map[string]any{"approved": true, "capability_revision": capability})
		body, err := json.Marshal(map[string]any{"organization_id": scope.OrgID().String(), "approved": true, "capability_revision": capability})
		if err != nil {
			return admin.MutationResult{}, nil, ErrUnavailable
		}
		return admin.MutationResult{Status: 200, Body: body}, []admin.AuditEvent{{Action: m.Action, TargetType: m.TargetType, TargetID: m.TargetID, Reason: m.Reason, Before: before, After: after}}, nil
	})
}
