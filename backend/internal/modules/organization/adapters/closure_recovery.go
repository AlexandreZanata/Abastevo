package adapters

import (
	"context"
	"errors"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
)

const closureReplayed = "org.lifecycle.closure_replayed"

// Refusals of an operator replay (B-BR-EMP-863). ErrClosureReplayMoot means
// the job has nothing left to do and is acknowledged instead.
var (
	ErrClosureReplayMoot      = errors.New("the closure request of this job is no longer pending: acknowledge the job")
	ErrClosureReplayNotDue    = errors.New("the closure date has not passed")
	ErrClosureReplayOpenItems = errors.New("the company still has an open trip or station agreement")
	ErrClosureReplayFiscal    = errors.New("the company still has a Fiscal subscription that may be charged")
	errClosureSettled         = errors.New("organization closure: request already settled")
)

func ClosureReplayAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: closureReplayed, TargetType: lifecycleTarget, Reasons: jobs.ReplayReasons, RequireReason: true}}
}

// RecheckClosureReplayTx says whether a dead closure job of this company may
// run again, and returns the record of that decision without its operator.
func RecheckClosureReplayTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, renewals FiscalRenewals, job jobs.Job) (audit.Event, error) {
	payload, owner, ok := decodeClosureJob(job)
	if !ok || owner != scope {
		return audit.Event{}, ErrClosureReplayMoot
	}
	if renewals == nil {
		return audit.Event{}, errors.New("organization closure: Fiscal evidence unavailable")
	}
	_, _, err := closureReadyTx(ctx, tx, scope, renewals, payload.OperationID, job.ID)
	if errors.Is(err, errClosureSettled) || errors.Is(err, errOrganizationClosureJob) {
		return audit.Event{}, ErrClosureReplayMoot
	}
	if err != nil {
		return audit.Event{}, err
	}
	return audit.Event{Action: closureReplayed, TargetType: lifecycleTarget, TargetID: payload.OrgID}, nil
}
