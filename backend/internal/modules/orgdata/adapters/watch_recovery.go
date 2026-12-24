package adapters

import (
	"context"
	"errors"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgdata"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	orgdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
)

const watchReplayed = "data.watch.replayed"

// Refusals of an operator replay (B-BR-EMP-863). ErrWatchReplayMoot means the
// job has nothing left to do and is acknowledged instead.
var (
	ErrWatchReplayMoot   = errors.New("the watch ended or no longer expects this run: acknowledge the job")
	ErrWatchReplayRights = errors.New("the company or the watch owner may not use this Data watch now")
)

func WatchReplayAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: watchReplayed, TargetType: watchTarget, Reasons: jobs.ReplayReasons, RequireReason: true}}
}

type watchEligibility interface {
	EligibleTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, member, permission string) (bool, error)
}

// RecheckReplayTx says whether a dead watch job of this company may run again,
// and returns the record of that decision without its operator. Unlike Handle,
// it refuses instead of retiring the watch.
func (w WatchWorker) RecheckReplayTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, job jobs.Job,
	people watchEligibility,
) (audit.Event, error) {
	none := audit.Event{}
	input, owner, ok := decodeWatchJob(job)
	if !ok || owner != scope {
		return none, ErrWatchReplayMoot
	}
	flag := w.Flags.GuardWriteDBTX(ctx, tx, scope, "data")
	if errors.Is(flag, capability.ErrEntitlementRequired) || errors.Is(flag, capability.ErrSurfaceDisabled) {
		return none, ErrWatchReplayRights
	}
	if flag != nil {
		return none, flag
	}
	q := db.New(tx)
	state, err := q.LockDataOrganization(ctx, input.Org)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && state != string(orgdomain.Active) {
		return none, ErrWatchReplayRights
	}
	if err != nil {
		return none, err
	}
	row, err := q.ReadWatch(ctx, db.ReadWatchParams{OrgID: input.Org, WatchID: input.Watch})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (!row.Active || row.NextCheck != input.Due) {
		return none, ErrWatchReplayMoot
	}
	if err != nil {
		return none, err
	}
	current, err := q.WatchOwnerCurrent(ctx, db.WatchOwnerCurrentParams{OrgID: input.Org, Member: row.MemberID, Account: row.AccountID})
	if err != nil {
		return none, err
	}
	if current {
		current, err = people.EligibleTx(ctx, tx, scope, row.MemberID, WatchNoticeKind().Permission)
		if err != nil {
			return none, err
		}
	}
	if !current {
		return none, ErrWatchReplayRights
	}
	if _, err := w.Store.Plans.DataPlanAt(ctx, tx, scope, w.Store.Now().UTC()); errors.Is(err, access.ErrEntitlementRequired) {
		return none, ErrWatchReplayRights
	} else if err != nil {
		return none, err
	}
	return audit.Event{Action: watchReplayed, TargetType: watchTarget, TargetID: row.ID}, nil
}
