package adapters

import (
	"context"
	"encoding/json"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const organizationClosureKind = "org.lifecycle.close"

var errOrganizationClosureJob = errors.New("organization closure: scheduled operation unavailable")

type organizationClosureJob struct {
	Version     int    `json:"version"`
	OrgID       string `json:"org_id"`
	OperationID string `json:"operation_id"`
}

type OrganizationClosureWorker struct {
	Pool     *pgxpool.Pool
	Renewals FiscalRenewals
}

func (OrganizationClosureWorker) Kind() string { return organizationClosureKind }
func (OrganizationClosureWorker) Version() int { return 1 }

func (w OrganizationClosureWorker) Handle(ctx context.Context, job jobs.Job) error {
	payload, scope, ok := decodeClosureJob(job)
	if w.Pool == nil || w.Renewals == nil || job.LeaseToken < 1 || !ok {
		return errOrganizationClosureJob
	}
	roots := NewStore(w.Pool)
	err := database.WithOrgTx(ctx, w.Pool, scope, func(tx pgx.Tx) error {
		current, next, err := closureReadyTx(ctx, tx, scope, w.Renewals, payload.OperationID, job.ID)
		if errors.Is(err, errClosureSettled) {
			return nil
		}
		if err != nil {
			return errOrganizationClosureJob
		}
		queries := q.New(tx)
		var holds int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM org_retention_and_holds h WHERE h.org_id=$1 AND h.record_kind='LEGAL_HOLD' AND h.hold_active
 AND NOT EXISTS(SELECT 1 FROM org_retention_and_holds r WHERE r.org_id=h.org_id AND r.record_kind='LEGAL_HOLD' AND r.category=h.category AND r.target_id IS NOT DISTINCT FROM h.target_id AND NOT r.hold_active AND (r.created_at,r.id)>(h.created_at,h.id))`,
			payload.OrgID).Scan(&holds); err != nil {
			return err
		}
		count, err := queries.CompleteOrganizationClosure(ctx, q.CompleteOrganizationClosureParams{OrgID: payload.OrgID,
			OperationID: payload.OperationID, JobID: job.ID, LeaseToken: job.LeaseToken, HoldCount: holds})
		if err != nil || count != 1 {
			return errOrganizationClosureJob
		}
		if changed, err := roots.SaveTx(ctx, tx, scope, current.Revision, next); err != nil || !changed {
			return errOrganizationClosureJob
		}
		if err := queries.EndOrganizationMemberships(ctx, payload.OrgID); err != nil {
			return err
		}
		return endOrganizationConnectorAccess(ctx, tx, payload.OrgID)
	})
	if err != nil {
		return errOrganizationClosureJob
	}
	return nil
}

// decodeClosureJob accepts only the payload scheduleOrganizationClosure writes.
func decodeClosureJob(job jobs.Job) (organizationClosureJob, kernel.OrgScope, bool) {
	var payload organizationClosureJob
	worker := OrganizationClosureWorker{}
	if job.Kind != worker.Kind() || !audit.ValidID(job.ID) || json.Unmarshal(job.Payload, &payload) != nil ||
		payload.Version != worker.Version() || !audit.ValidID(payload.OperationID) {
		return payload, kernel.OrgScope{}, false
	}
	org, err := kernel.ParseOrgID(payload.OrgID)
	if err != nil || org.String() != payload.OrgID {
		return payload, kernel.OrgScope{}, false
	}
	scope, err := kernel.NewOrgScope(org)
	return payload, scope, err == nil
}

// closureReadyTx locks the company and says whether this job may close it now.
// The handler and the operator replay ask the same question.
func closureReadyTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, renewals FiscalRenewals, operation, jobID string) (current d.Snapshot, next d.Organization, err error) {
	org := scope.OrgID().String()
	queries := q.New(tx)
	// Take account locks before the organization. Archived organizations
	// refuse new memberships while their closure request is pending.
	if _, err := queries.LockOrganizationClosureAccounts(ctx, org); err != nil {
		return current, next, err
	}
	if _, err := queries.LockLegalOrganization(ctx, q.LockLegalOrganizationParams{OrgID: org,
		TermsVersion: d.SyntheticTermsVersion, TermsDigest: d.SyntheticTermsDigest}); err != nil {
		return current, next, err
	}
	request, err := queries.FindScheduledOrganizationClosure(ctx, q.FindScheduledOrganizationClosureParams{OrgID: org,
		OperationID: operation, JobID: jobID})
	if errors.Is(err, pgx.ErrNoRows) {
		return current, next, errOrganizationClosureJob
	}
	if err != nil {
		return current, next, err
	}
	if request.State != "PENDING" {
		return current, next, errClosureSettled
	}
	now, err := queries.CurrentOnboardingTime(ctx)
	if err != nil || !now.Valid || !request.ClosesAt.Valid {
		return current, next, errOrganizationClosureJob
	}
	if !d.ClosureDue(now.Time, request.ClosesAt.Time) {
		return current, next, ErrClosureReplayNotDue
	}
	root, err := read(ctx, tx, scope)
	if err != nil {
		return current, next, err
	}
	if current, err = root.Snapshot(scope); err != nil {
		return current, next, err
	}
	if next, err = root.Transition(scope, current.Revision, d.Closed, d.Conditions{Closure: d.ClosureElapsed}); err != nil {
		return current, next, err
	}
	items, err := organizationOpenItems(ctx, tx, org)
	if err != nil {
		return current, next, err
	}
	if items.Trips > 0 || items.Agreements > 0 {
		return current, next, ErrClosureReplayOpenItems
	}
	// A cancellation withdrawn after the request would keep charging a
	// company that nobody can open any more (B-BR-FIS-114).
	renews, err := renewals.RenewsTx(ctx, tx, scope)
	if err != nil {
		return current, next, err
	}
	if renews {
		return current, next, ErrClosureReplayFiscal
	}
	return current, next, nil
}

func endOrganizationConnectorAccess(ctx context.Context, tx pgx.Tx, org string) error {
	// Membership reductions already end role assignments, revoke enrolled
	// devices and cancel pending invitations and ownership transfers.
	if _, err := tx.Exec(ctx, `UPDATE org_consolidation_grants SET state='ENDED',revision=revision+1,updated_at=clock_timestamp()
WHERE org_id=$1 AND state IN ('PROPOSED','ACTIVE')`, org); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE org_data_api_keys SET state='REVOKED',revision=revision+1,revoked_at=clock_timestamp()
WHERE org_id=$1 AND state IN ('ACTIVE','ROTATING')`, org); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE org_connections SET state='DISABLED',revision=revision+1,changed_at=clock_timestamp()
WHERE org_id=$1 AND state<>'DISABLED'`, org)
	return err
}
