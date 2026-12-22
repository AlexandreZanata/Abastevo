package application

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
)

// ActStore is the owned persistence port for operator actions: case
// reads plus atomic audit/status/job writes.
type ActStore interface {
	Get(ctx context.Context, id string) (domain.Case, error)
	RecordAction(ctx context.Context, a domain.Action, toStatus, kind string, payload []byte, dedupe string, enqueue func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error) (string, error)
}

// ActPorts wires operator actions through server clock and IDs plus the
// atomic store and the recompute enqueue threaded into the same
// transaction. EnqueueJob runs only for decisions with a job consumer.
type ActPorts struct {
	ApplyQualityReport    func(context.Context, pgx.Tx, string, string, string, string, time.Time) error
	Clock                 func() time.Time
	NewID                 func() (string, error)
	Store                 ActStore
	InvalidateObservation func(ctx context.Context, tx pgx.Tx, observationID, caseID string, at time.Time) error
	BlockContributor      func(ctx context.Context, tx pgx.Tx, contributorRef, caseID, reason string, at time.Time) error
	InvalidateForumTarget func(ctx context.Context, tx pgx.Tx, targetType, targetID, caseID, reason string, at time.Time) error
	// RemoveDriverPhoto unpublishes exactly the reported photo
	// (B-BR-DRIVER-PHOTO-03). It fails when the owner already replaced or
	// removed it, so the action never reaches a newer photo.
	RemoveDriverPhoto func(ctx context.Context, tx pgx.Tx, photoID string) error
	// SettleComment hides an invalidated station comment, or returns a
	// flagged one to visible when the report was refused (B-BR-BO-22).
	SettleComment func(ctx context.Context, tx pgx.Tx, commentID string, hide bool) error
	// SettleChargingObservation applies a closing decision to a charging
	// observation (B-BR-EV-13): INVALIDATE hides it, DISMISS publishes its
	// note and RESOLVE keeps it without the note.
	SettleChargingObservation func(ctx context.Context, tx pgx.Tx, observationID, action string) error
	EnqueueJob                func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error
}

// Caller carries the accountable operator identity. It arrives from
// restricted operator access (CLI environment), never from a public
// request: empty operators are denied before any work.
type Caller struct {
	OperatorID string
}

// ActDTO carries one reviewed operator intent: the case, the action and
// the mandatory reason.
type ActDTO struct {
	CaseID string
	Action string
	Reason string
}

// ActResult is the safe acknowledgment: the audit identity plus the
// case's new status. JobKind is empty and Enqueued false when the decision
// has no downstream work.
type ActResult struct {
	ActionID string
	CaseID   string
	ToStatus string
	JobKind  string
	Enqueued bool
	Occurred time.Time
}

// Act records one audited operator action with its case status move and
// any downstream recomputation, atomically. It authenticates the operator
// only by presence of the restricted-access identity: anonymous callers
// are denied, and there is no public admin path (BUC-006).
func Act(ctx context.Context, p ActPorts, caller Caller, dto ActDTO) (ActResult, error) {
	if strings.TrimSpace(caller.OperatorID) == "" {
		return ActResult{}, domain.ErrUnauthorized
	}
	now := time.Now()
	if p.Clock != nil {
		now = p.Clock()
	}
	id, err := p.NewID()
	if err != nil {
		return ActResult{}, err
	}
	c, err := p.Store.Get(ctx, strings.TrimSpace(dto.CaseID))
	if err != nil {
		return ActResult{}, err
	}
	// Domain input validation precedes state reads: malformed actions
	// fail before any status derivation.
	probe, _, err := domain.NewAction(domain.ActionParams{
		ID: id, CaseID: c.ID, ActorID: caller.OperatorID,
		Action: strings.TrimSpace(dto.Action), Reason: dto.Reason,
		OccurredAt: now,
	})
	if err != nil {
		return ActResult{}, err
	}
	if !domain.AllowedForTarget(probe.Action, c.TargetType) {
		return ActResult{}, domain.ErrActionForbidden
	}
	toStatus, err := domain.NextStatus(probe.Action, c.Status)
	if err != nil {
		return ActResult{}, err
	}
	invalidates := probe.Action == domain.ActionInvalidate && (c.TargetType == domain.TargetObservation || c.TargetType == domain.TargetContribution)
	if invalidates && p.InvalidateObservation == nil {
		return ActResult{}, domain.ErrActionForbidden
	}
	blocks := probe.Action == domain.ActionBlock && c.TargetType == domain.TargetContributor
	if blocks && p.BlockContributor == nil {
		return ActResult{}, domain.ErrActionForbidden
	}
	qualityReport := c.TargetType == domain.TargetQualityReport
	if qualityReport && p.ApplyQualityReport == nil {
		return ActResult{}, domain.ErrActionForbidden
	}
	forumTarget := c.TargetType == domain.TargetForumPost || c.TargetType == domain.TargetForumComment
	if probe.Action == domain.ActionInvalidate && forumTarget && p.InvalidateForumTarget == nil {
		return ActResult{}, domain.ErrActionForbidden
	}
	removesPhoto := c.TargetType == domain.TargetDriverPhoto && probe.Action == domain.ActionInvalidate
	if removesPhoto && p.RemoveDriverPhoto == nil {
		return ActResult{}, domain.ErrActionForbidden
	}
	settlesComment := c.TargetType == domain.TargetComment && (probe.Action == domain.ActionInvalidate || probe.Action == domain.ActionDismiss)
	if settlesComment && p.SettleComment == nil {
		return ActResult{}, domain.ErrActionForbidden
	}
	settlesCharging := c.TargetType == domain.TargetChargingObservation && probe.Action != domain.ActionReview
	if settlesCharging && p.SettleChargingObservation == nil {
		return ActResult{}, domain.ErrActionForbidden
	}
	kind, payload := actionJob(c, probe)
	storedID, err := p.Store.RecordAction(ctx, probe, toStatus, kind, payload, "moderation:"+c.ID+":"+probe.ID,
		func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
			if qualityReport {
				if err := p.ApplyQualityReport(ctx, tx, c.TargetID, probe.ID, probe.Action, probe.Reason, now); err != nil {
					return err
				}
			}
			if invalidates {
				if err := p.InvalidateObservation(ctx, tx, c.TargetID, c.ID, now); err != nil {
					return err
				}
			}
			if blocks {
				if err := p.BlockContributor(ctx, tx, c.TargetID, c.ID, probe.Reason, now); err != nil {
					return err
				}
			}
			if probe.Action == domain.ActionInvalidate && forumTarget {
				if err := p.InvalidateForumTarget(ctx, tx, c.TargetType, c.TargetID, c.ID, probe.Reason, now); err != nil {
					return err
				}
			}
			if removesPhoto {
				if err := p.RemoveDriverPhoto(ctx, tx, c.TargetID); err != nil {
					return err
				}
			}
			if settlesComment {
				if err := p.SettleComment(ctx, tx, c.TargetID, probe.Action == domain.ActionInvalidate); err != nil {
					return err
				}
			}
			if settlesCharging {
				if err := p.SettleChargingObservation(ctx, tx, c.TargetID, probe.Action); err != nil {
					return err
				}
			}
			if kind == "" {
				return nil
			}
			return p.EnqueueJob(ctx, tx, kind, payload, dedupe)
		})
	if err != nil {
		return ActResult{}, err
	}
	return ActResult{
		ActionID: storedID, CaseID: c.ID, ToStatus: toStatus,
		JobKind: kind, Enqueued: kind != "", Occurred: now,
	}, nil
}

// actionJob maps an action onto its downstream job, and only onto kinds the
// worker handles. Observation invalidation replays through the community
// consensus consumer, contributor blocks through the trust consumer; quality
// and forum decisions settle their report receipts. Every other decision
// returns no kind: its moderation_actions row is the whole record, and a job
// without a handler would only end dead (B-BR-012).
func actionJob(c domain.Case, a domain.Action) (string, []byte) {
	switch {
	case c.TargetType == domain.TargetQualityReport:
		raw, _ := json.Marshal(map[string]any{"version": 1, "target_id": c.TargetID, "action_id": a.ID})
		return "quality-report-reviewed", raw
	case c.TargetType == domain.TargetForumPost || c.TargetType == domain.TargetForumComment:
		raw, _ := json.Marshal(map[string]any{
			"version":     1,
			"case_id":     c.ID,
			"target_type": c.TargetType,
			"target_id":   c.TargetID,
			"action_id":   a.ID,
			"action":      a.Action,
		})
		return "forum-moderation-applied", raw
	case a.Action == domain.ActionInvalidate && (c.TargetType == domain.TargetObservation || c.TargetType == domain.TargetContribution):
		raw, _ := json.Marshal(map[string]any{"version": 1, "observation_id": c.TargetID})
		return "community-consensus", raw
	case a.Action == domain.ActionBlock && c.TargetType == domain.TargetContributor:
		raw, _ := json.Marshal(map[string]any{"version": 1, "contributor_ref": c.TargetID})
		return "trust-affected-recompute", raw
	default:
		return "", nil
	}
}
