package adapters

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

// ScheduledAction is the audit action of a job that a report schedule asked
// for. There is no session: the event carries the recorded requester and an
// action that only the schedule uses (EDR-193, EDR-453).
const ScheduledAction = "rpt.export.scheduled"

// QueueTx requests an export for a recorded requester inside the caller's
// scoped transaction. The requester's current rights, the open-job limit, the
// audit event and the build job are those of an interactive request. It returns
// ErrRightsLost or ErrQueueFull before writing anything.
func (s *Store) QueueTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, requester app.Requester, exportID string, c app.Command) error {
	if !s.ready(true) || database.ValidateOrgTx(ctx, tx, scope) != nil {
		return app.ErrUnavailable
	}
	if requester.Validate() != nil || !domain.ValidID(exportID) || !c.Valid() {
		return domain.ErrInvalid
	}
	org := scope.OrgID().String()
	if err := s.checkRequester(ctx, tx, scope, requester, c.Kind(), c.DataPermissions()); err != nil {
		return storeError(ctx, err)
	}
	queries := q.New(tx)
	if err := queries.ExportRequesterLock(ctx, q.ExportRequesterLockParams{OrgID: org, MembershipID: requester.MembershipID}); err != nil {
		return storeError(ctx, err)
	}
	open, err := queries.CountOpenExports(ctx, q.CountOpenExportsParams{OrgID: org, MembershipID: requester.MembershipID})
	if err != nil {
		return storeError(ctx, err)
	}
	if open >= domain.OpenJobLimit {
		return app.ErrQueueFull
	}
	digest := c.Digest(scope, requester)
	event := audit.Event{OperationID: c.OperationID(), ActorID: requester.AccountID, Action: ScheduledAction, TargetType: TargetType, TargetID: exportID, RequestHash: digest}
	repeated, err := s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
		limits := c.Limits()
		if err := q.New(tx).InsertExport(ctx, q.InsertExportParams{OrgID: org, ID: exportID, OperationID: c.OperationID(), RequesterAccountID: requester.AccountID, RequesterMembershipID: requester.MembershipID,
			Kind: c.Kind(), Parameters: string(c.Parameters()), ParametersDigest: c.ParametersDigest(), RequestHash: digest, MediaType: c.MediaType(),
			RowLimit: limits.Rows, ByteLimit: limits.Bytes, TimeLimitMs: int32(limits.Duration / time.Millisecond), RetentionSeconds: int32(c.Retention() / time.Second), MaxAttempts: domain.MaxAttempts}); err != nil {
			return err
		}
		return enqueue(ctx, tx, BuildKind, scope, exportID, BuildAttempts, time.Time{})
	})
	if err == nil && repeated {
		err = app.ErrOperationReused
	}
	if err == nil {
		err = s.announce(ctx, tx, scope, exportID, c)
	}
	return storeError(ctx, err)
}

// FileState is where one requested export stands. Live is a READY file that has
// not reached its expiry.
type FileState struct {
	State   domain.State
	Failure domain.FailureCode
	Live    bool
}

// StateTx reads the state of one export of a recorded requester.
func (s *Store) StateTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, member, exportID string) (FileState, error) {
	if s == nil || database.ValidateOrgTx(ctx, tx, scope) != nil {
		return FileState{}, app.ErrUnavailable
	}
	if !domain.ValidID(member) || !domain.ValidID(exportID) {
		return FileState{}, domain.ErrInvalid
	}
	row, err := q.New(tx).ExportForRequester(ctx, q.ExportForRequesterParams{OrgID: scope.OrgID().String(), ID: exportID, MembershipID: member})
	if err != nil {
		return FileState{}, storeError(ctx, err)
	}
	return FileState{State: domain.State(row.State), Failure: domain.FailureCode(row.FailureCode), Live: row.Live}, nil
}
