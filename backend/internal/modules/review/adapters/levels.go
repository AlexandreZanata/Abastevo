package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/review"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	permission "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Levels keeps the approvals of a cost that needs more than one person
// (B-BR-EMP-746..748). The database refuses a last approval without the
// earlier ones, whatever this code decides.
type Levels struct{}

var _ app.ApprovalLevels = Levels{}

func (Levels) standing(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, source app.ApprovalSource, member string) (q.ApprovalStandingRow, error) {
	return q.New(tx).ApprovalStanding(ctx, q.ApprovalStandingParams{OrgID: scope.OrgID().String(), SourceKind: source.Kind, SourceID: source.ID, Revision: source.Revision, Amount: source.Amount, Member: member})
}

// AllowedTx is true for the first approval of a version, which the review
// right over the record is enough for.
func (Levels) AllowedTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, source app.ApprovalSource, later app.LaterApproval) (bool, error) {
	people, err := q.New(tx).EarlierApprovers(ctx, q.EarlierApproversParams{OrgID: scope.OrgID().String(), SourceKind: source.Kind, SourceID: source.ID, ReviewSequence: source.Sequence})
	if err != nil || len(people) == 0 {
		return err == nil, err
	}
	return later(people)
}

func (l Levels) ApproveTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, source app.ApprovalSource, member, operation, reason string, notes []byte, allowed bool) (bool, error) {
	standing, err := l.standing(ctx, tx, scope, source, member)
	if err != nil {
		return false, err
	}
	if standing.Mine {
		return false, review.ErrSelfApproval
	}
	if !allowed {
		return false, permission.ErrPermissionDenied
	}
	if !source.KeepsLowest(standing.Lowest) {
		return false, review.ErrConflict
	}
	if standing.Given+1 >= standing.Required {
		return true, nil
	}
	return false, q.New(tx).RecordApprovalStep(ctx, q.RecordApprovalStepParams{OrgID: scope.OrgID().String(), SourceKind: source.Kind, SourceID: source.ID, Revision: source.Revision,
		ReviewSequence: source.Sequence, Step: standing.Given + 1, Reason: reason, WarningNotes: notes, ApprovedCentavos: source.Approved, Member: member, OperationID: operation})
}

func (Levels) StepTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, source app.ApprovalSource, operation string) (app.StepResult, error) {
	row, err := q.New(tx).ApprovalStepByOperation(ctx, q.ApprovalStepByOperationParams{OrgID: scope.OrgID().String(), SourceKind: source.Kind, SourceID: source.ID, OperationID: operation})
	return app.StepResult{Sequence: row.Sequence, Revision: row.Revision, Step: int(row.Step)}, err
}

// ReadTx returns nothing for a cost that one person decides, which is every
// cost of a company without limits.
func (l Levels) ReadTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, source app.ApprovalSource, member string, pending bool, later app.LaterApproval) (*app.Approvals, error) {
	standing, err := l.standing(ctx, tx, scope, source, member)
	if err != nil || standing.Given == 0 && (!pending || standing.Required < 2) {
		return nil, err
	}
	rows, err := q.New(tx).ApprovalSteps(ctx, q.ApprovalStepsParams{OrgID: scope.OrgID().String(), SourceKind: source.Kind, SourceID: source.ID, Revision: source.Revision})
	if err != nil {
		return nil, err
	}
	result := &app.Approvals{Given: make([]app.ApprovalStep, 0, len(rows))}
	for _, row := range rows {
		step := app.ApprovalStep{Reason: row.Reason, WarningNotes: map[string]string{}, Approved: row.ApprovedCentavos}
		if !row.RecordedAt.Valid || json.Unmarshal(row.WarningNotes, &step.WarningNotes) != nil {
			return nil, app.ErrUnavailable
		}
		step.RecordedAt = orgtime.FormatInstant(row.RecordedAt.Time)
		result.Given = append(result.Given, step)
	}
	if !pending {
		return result, nil
	}
	// A limit raised or removed after an approval still needs one more person
	// to close the review.
	result.Required = max(int(standing.Required), len(result.Given)+1)
	result.OpenToYou = !standing.Mine
	if result.OpenToYou && standing.Given > 0 {
		result.OpenToYou, err = l.AllowedTx(ctx, tx, scope, source, later)
	}
	return result, err
}

const (
	approvalPolicyAction = "review.approval_policy.changed"
	approvalPolicyTarget = "approval_policy"
)

func ApprovalPolicyAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: approvalPolicyAction, TargetType: approvalPolicyTarget}}
}

// PolicyStore owns the limits of one company.
type PolicyStore struct {
	Pool      *pgxpool.Pool
	Authority app.ApprovalPolicyAuthority
	Audit     auditing.TransactionRunner
}

var _ app.ApprovalPolicyService = PolicyStore{}

func (s PolicyStore) transaction(ctx context.Context, scope kernel.OrgScope, actor app.PeriodActor, member string, write bool, work func(pgx.Tx, *q.Queries) error) error {
	if s.Pool == nil || missing(s.Authority) || missing(s.Audit) {
		return app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !validID(member) {
		return app.ErrNotFound
	}
	return storeError(ctx, database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckApprovalPolicyTx(ctx, tx, scope, actor, member, write); err != nil {
			return err
		}
		return work(tx, q.New(tx))
	}))
}

func readApprovalPolicy(ctx context.Context, queries *q.Queries, scope kernel.OrgScope) (app.ApprovalPolicy, error) {
	row, err := queries.ApprovalPolicy(ctx, scope.OrgID().String())
	if err != nil {
		return app.ApprovalPolicy{}, err
	}
	policy := app.ApprovalPolicy{ApprovalLimits: app.ApprovalLimits{Second: row.SecondCentavos, Third: row.ThirdCentavos}, Revision: row.Revision, Default: int(row.DefaultLevels)}
	if row.ChangedAt.Valid {
		policy.ChangedAt = &row.ChangedAt.Time
	}
	return policy, nil
}

func (s PolicyStore) ReadApprovalPolicy(ctx context.Context, scope kernel.OrgScope, actor app.PeriodActor, member string) (app.ApprovalPolicy, error) {
	var policy app.ApprovalPolicy
	err := s.transaction(ctx, scope, actor, member, false, func(_ pgx.Tx, queries *q.Queries) error {
		var err error
		policy, err = readApprovalPolicy(ctx, queries, scope)
		return err
	})
	return policy, err
}

func (s PolicyStore) SaveApprovalPolicy(ctx context.Context, scope kernel.OrgScope, actor app.PeriodActor, member, operation string, expected int64, limits app.ApprovalLimits) (int64, bool, error) {
	if !validID(operation) || expected < 0 {
		return 0, false, app.ErrPolicyInvalid
	}
	if err := limits.Validate(); err != nil {
		return 0, false, err
	}
	org := scope.OrgID().String()
	request, err := json.Marshal([]any{1, org, expected, limits.Second, limits.Third})
	if err != nil {
		return 0, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(request)
	event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: approvalPolicyAction, TargetType: approvalPolicyTarget, TargetID: org, RequestHash: hex.EncodeToString(hash[:])}
	var revision int64
	var replayed bool
	err = s.transaction(ctx, scope, actor, member, true, func(tx pgx.Tx, queries *q.Queries) error {
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, _ pgx.Tx) error {
			current, err := readApprovalPolicy(ctx, queries, scope)
			if err != nil {
				return err
			}
			if current.Revision != expected {
				return app.ErrPolicyConflict
			}
			if current.ApprovalLimits == limits {
				return app.ErrPolicyInvalid
			}
			err = queries.SaveApprovalPolicy(ctx, q.SaveApprovalPolicyParams{OrgID: org, Revision: expected + 1, SecondCentavos: limits.Second, ThirdCentavos: limits.Third, OperationID: operation, Member: member})
			var refused *pgconn.PgError
			if errors.As(err, &refused) && (refused.Code == "23505" || refused.Code == "23514") {
				return app.ErrPolicyConflict
			}
			return err
		})
		if err != nil {
			return err
		}
		revision, err = queries.ApprovalPolicyByOperation(ctx, q.ApprovalPolicyByOperationParams{OrgID: org, OperationID: operation})
		return err
	})
	return revision, replayed && err == nil, err
}
