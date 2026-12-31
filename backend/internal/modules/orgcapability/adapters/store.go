// Package adapters persists organization switches through scoped transactions.
package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	qcap "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgcapability"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	auditapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

// AuditDefinitions is copied by the audit catalog at composition.
func AuditDefinitions() []audit.Definition {
	return []audit.Definition{
		{Action: "capability.enabled", TargetType: "organization", Reasons: []string{"operator.request"}, RequireReason: true},
		{Action: "capability.disabled", TargetType: "organization", Reasons: []string{"operator.request"}, RequireReason: true},
	}
}

type subscriptionWrites interface {
	PlanCapabilityDBTX(context.Context, database.OrgDBTX, kernel.OrgScope, string) (governed, allowed bool, err error)
}

type Store struct {
	PlanWrites subscriptionWrites
	pool       *pgxpool.Pool
	catalog    domain.Catalog
	audit      auditapp.Runner
}

var _ application.Repository = (*Store)(nil)
var _ application.TransactionStateReader = (*Store)(nil)

func NewStore(pool *pgxpool.Pool, catalog domain.Catalog, runner auditapp.Runner) *Store {
	return &Store{pool: pool, catalog: catalog, audit: runner}
}

func (store *Store) validate(scope kernel.OrgScope, code string) error {
	if store == nil {
		return domain.ErrUnavailable
	}
	if err := scope.Validate(); err != nil {
		return err
	}
	return store.catalog.Validate(code)
}

func (store *Store) Set(ctx context.Context, scope kernel.OrgScope, actor domain.Actor, change domain.Change) (bool, error) {
	if err := store.validate(scope, change.Capability); err != nil {
		return false, err
	}
	if err := actor.Validate(); err != nil {
		return false, err
	}
	if err := change.Validate(store.catalog); err != nil {
		return false, err
	}
	if store.audit == nil {
		return false, domain.ErrUnavailable
	}
	digest, err := change.Digest(scope)
	if err != nil {
		return false, err
	}
	action := "capability.disabled"
	if change.Enabled {
		action = "capability.enabled"
	}
	event := audit.Event{
		OperationID: change.OperationID, ActorID: actor.AccountID, DelegationID: actor.DelegationID,
		Action: action, TargetType: "organization", TargetID: scope.OrgID().String(),
		ReasonCode: "operator.request", RequestHash: digest,
	}
	replay, err := store.audit.RecordChange(ctx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
		return applyChange(ctx, tx, scope, change)
	})
	if errors.Is(err, audit.ErrReused) {
		return false, domain.ErrReused
	}
	if err != nil && !errors.Is(err, domain.ErrConflict) {
		return false, domain.ErrUnavailable
	}
	return replay, err
}

func applyChange(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, change domain.Change) error {
	queries := qcap.New(tx)
	if err := queries.LockEntitlementWrite(ctx, scope.OrgID().String()); err != nil {
		return domain.ErrUnavailable
	}
	var rows int64
	var err error
	if change.ExpectedRevision == 0 {
		rows, err = queries.CreateState(ctx, qcap.CreateStateParams{OrgID: scope.OrgID().String(), Capability: change.Capability, Enabled: change.Enabled})
	} else {
		rows, err = queries.AdvanceState(ctx, qcap.AdvanceStateParams{OrgID: scope.OrgID().String(), Capability: change.Capability, Enabled: change.Enabled, ExpectedRevision: change.ExpectedRevision})
	}
	if err != nil {
		return domain.ErrUnavailable
	}
	if rows != 1 {
		return domain.ErrConflict
	}
	return nil
}

// EnableTx turns one capability on inside an operator's scoped transaction.
// The caller proves the operator and records the platform side; the company
// audit event commits with the switch. The entitlement lock comes before the
// organization root, as in every other path, so admit runs between them.
func (store *Store) EnableTx(ctx context.Context, tx pgx.Tx, runner auditapp.TransactionRunner, scope kernel.OrgScope, actor domain.Actor, operationID, code string, admit func(context.Context) error) (int64, error) {
	if err := store.validate(scope, code); err != nil {
		return 0, err
	}
	if tx == nil || runner == nil || admit == nil {
		return 0, domain.ErrUnavailable
	}
	if err := qcap.New(tx).LockEntitlementWrite(ctx, scope.OrgID().String()); err != nil {
		return 0, domain.ErrUnavailable
	}
	if err := admit(ctx); err != nil {
		return 0, err
	}
	current, err := store.StateTx(ctx, tx, scope, code)
	if err != nil {
		return 0, err
	}
	if current.Enabled {
		return 0, domain.ErrConflict
	}
	change := domain.Change{OperationID: operationID, Capability: code, Enabled: true, ExpectedRevision: current.Revision}
	if err := errors.Join(actor.Validate(), change.Validate(store.catalog)); err != nil {
		return 0, domain.ErrInvalid
	}
	digest, err := change.Digest(scope)
	if err != nil {
		return 0, err
	}
	replay, err := runner.RecordChangeTx(ctx, tx, scope, audit.Event{
		OperationID: operationID, ActorID: actor.AccountID, Action: "capability.enabled", TargetType: "organization",
		TargetID: scope.OrgID().String(), ReasonCode: "operator.request", RequestHash: digest,
	}, func(ctx context.Context, tx pgx.Tx) error { return applyChange(ctx, tx, scope, change) })
	if errors.Is(err, domain.ErrConflict) || errors.Is(err, audit.ErrReused) || replay {
		return 0, domain.ErrConflict
	}
	if err != nil {
		return 0, domain.ErrUnavailable
	}
	return current.Revision + 1, nil
}

func (store *Store) State(ctx context.Context, scope kernel.OrgScope, code string) (domain.State, error) {
	if err := store.validate(scope, code); err != nil {
		return domain.State{}, err
	}
	if store.pool == nil {
		return domain.State{}, domain.ErrUnavailable
	}
	var state domain.State
	err := database.WithOrgTx(ctx, store.pool, scope, func(tx pgx.Tx) error {
		row, err := qcap.New(tx).GetState(ctx, qcap.GetStateParams{OrgID: scope.OrgID().String(), Capability: code})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		state = domain.State{Enabled: row.Enabled, Revision: row.Revision}
		return nil
	})
	if err != nil {
		return domain.State{}, domain.ErrUnavailable
	}
	return state, nil
}

// StateTx reads an advisory current state in the owning caller's already scoped
// transaction. It takes no write lock and cannot grant an independent command.
func (store *Store) StateTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, code string) (domain.State, error) {
	if err := store.validate(scope, code); err != nil {
		return domain.State{}, err
	}
	if tx == nil {
		return domain.State{}, domain.ErrInvalid
	}
	if err := database.ValidateOrgTx(ctx, tx, scope); err != nil {
		return domain.State{}, domain.ErrUnavailable
	}
	row, err := qcap.New(tx).GetState(ctx, qcap.GetStateParams{OrgID: scope.OrgID().String(), Capability: code})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.State{}, nil
	}
	if err != nil {
		return domain.State{}, domain.ErrUnavailable
	}
	return domain.State{Enabled: row.Enabled, Revision: row.Revision}, nil
}

// GuardWrite composes inside an existing scoped audit/business transaction.
// The caller checks current authority before entering its audit runner. It must
// not open a nested transaction or use another connection for the business write.
func (store *Store) GuardWrite(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, code string) error {
	return store.GuardWriteDBTX(ctx, tx, scope, code)
}

func (store *Store) GuardWriteDBTX(ctx context.Context, tx database.OrgDBTX, scope kernel.OrgScope, code string) error {
	return store.guardWriteDBTX(ctx, tx, scope, code, false)
}

// GuardRetainedExport keeps an authorized history export open when the
// capability is off or absent, or the paid term has ended (B-BR-EMP-13). It
// takes the same locks as GuardWrite, before the organization root.
func (store *Store) GuardRetainedExport(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, code string) error {
	err := store.GuardScheduledExport(ctx, tx, scope, code)
	if errors.Is(err, domain.ErrEntitlementRequired) {
		return nil
	}
	return err
}

// GuardScheduledExport is for a file that nobody asks for at this moment: an
// ended paid term keeps it, a capability that is off or absent stops it
// (B-BR-EMP-859).
func (store *Store) GuardScheduledExport(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, code string) error {
	return store.guardWriteDBTX(ctx, tx, scope, code, true)
}

// LockEntitlementRead serializes a scoped read with subscription and switch
// changes. The caller owns the transaction and takes this lock before the
// organization root.
func LockEntitlementRead(ctx context.Context, tx database.OrgDBTX, scope kernel.OrgScope) error {
	if err := qcap.New(tx).LockEntitlementRead(ctx, scope.OrgID().String()); err != nil {
		return domain.ErrUnavailable
	}
	return nil
}

func (store *Store) guardWriteDBTX(ctx context.Context, tx database.OrgDBTX, scope kernel.OrgScope, code string, retainedExport bool) error {
	if err := store.validate(scope, code); err != nil {
		return err
	}
	if tx == nil {
		return domain.ErrInvalid
	}
	queries := qcap.New(tx)
	if store.PlanWrites != nil {
		if err := LockEntitlementRead(ctx, tx, scope); err != nil {
			return err
		}
	}
	row, err := queries.LockStateForWrite(ctx, qcap.LockStateForWriteParams{OrgID: scope.OrgID().String(), Capability: code})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrUnavailable
	}
	if row.Revision > 0 && !row.Enabled {
		return domain.ErrEntitlementRequired
	}
	if store.PlanWrites != nil {
		governed, allowed, err := store.PlanWrites.PlanCapabilityDBTX(ctx, tx, scope, code)
		if err != nil {
			return domain.ErrUnavailable
		}
		if governed {
			if !allowed && !retainedExport {
				return domain.ErrEntitlementRequired
			}
			return nil
		}
	}
	return (domain.State{Enabled: row.Enabled, Revision: row.Revision}).CheckWrite()
}

// LockSnapshotDBTX is the normal intake source's capability-before-root lock.
// A snapshot never grants a business write; each owning handler checks it.
func (store *Store) LockSnapshotDBTX(ctx context.Context, queries database.OrgDBTX, scope kernel.OrgScope, code string) (domain.State, error) {
	if err := store.validate(scope, code); err != nil {
		return domain.State{}, err
	}
	if err := database.ValidateOrgDBTX(ctx, queries, scope); err != nil {
		return domain.State{}, domain.ErrUnavailable
	}
	locked := qcap.New(queries)
	if store.PlanWrites != nil {
		if err := LockEntitlementRead(ctx, queries, scope); err != nil {
			return domain.State{}, err
		}
	}
	row, err := locked.LockStateForWrite(ctx, qcap.LockStateForWriteParams{OrgID: scope.OrgID().String(), Capability: code})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.State{}, nil
	}
	if err != nil || row.Revision < 1 {
		return domain.State{}, domain.ErrUnavailable
	}
	return domain.State{Enabled: row.Enabled, Revision: row.Revision}, nil
}

// PlanStateDBTX reads the capability row's state, revision and the instant
// that state was set, for the EMP-OFFL-012 plan rule (EDR-201). An absent row
// reports present=false. It grants nothing; owners still check the state.
func (store *Store) PlanStateDBTX(ctx context.Context, queries database.OrgDBTX, scope kernel.OrgScope, code string) (present, enabled bool, revision int64, changedAt time.Time, err error) {
	if err := store.validate(scope, code); err != nil {
		return false, false, 0, time.Time{}, err
	}
	if err := database.ValidateOrgDBTX(ctx, queries, scope); err != nil {
		return false, false, 0, time.Time{}, domain.ErrUnavailable
	}
	var at pgtype.Timestamptz
	err = queries.QueryRow(ctx, `SELECT enabled,revision,updated_at FROM org_capabilities WHERE org_id=$1 AND capability=$2`, scope.OrgID().String(), code).Scan(&enabled, &revision, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, 0, time.Time{}, nil
	}
	if err != nil || revision < 1 || !at.Valid || at.InfinityModifier != pgtype.Finite {
		return false, false, 0, time.Time{}, domain.ErrUnavailable
	}
	return true, enabled, revision, at.Time.UTC(), nil
}

func (store *Store) Run(ctx context.Context, scope kernel.OrgScope, code string, intent domain.Intent, work func(context.Context, pgx.Tx) error) error {
	if err := store.validate(scope, code); err != nil {
		return err
	}
	if work == nil || (intent != domain.Read && intent != domain.Export && intent != domain.Write) {
		return domain.ErrInvalid
	}
	if store.pool == nil {
		return domain.ErrUnavailable
	}
	var callbackErr error
	err := database.WithOrgTx(ctx, store.pool, scope, func(tx pgx.Tx) error {
		if intent == domain.Write {
			if err := store.GuardWrite(ctx, tx, scope, code); err != nil {
				callbackErr = err
				return err
			}
		}
		callbackErr = work(ctx, tx)
		return callbackErr
	})
	if callbackErr != nil {
		return callbackErr
	}
	if err != nil {
		return domain.ErrUnavailable
	}
	return nil
}
