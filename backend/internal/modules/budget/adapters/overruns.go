package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/budget"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var OverrunPolicyAudit = audit.Definition{Action: "budget.overrun_policy.changed", TargetType: "budget.overrun_policy"}

// Refused names what the posting guard of the budget lines refused. Any other
// error passes unchanged.
func Refused(err error) error {
	var refused *pgconn.PgError
	if !errors.As(err, &refused) || refused.Code != "23514" {
		return err
	}
	switch refused.ConstraintName {
	case "org_budget_exception_unneeded":
		return app.ErrExceptionUnneeded
	case "org_budget_limit":
		var lines []d.LineOverrun
		if json.Unmarshal([]byte(refused.Detail), &lines) != nil {
			return app.ErrExceeded
		}
		return &app.Refusal{Lines: lines}
	}
	return err
}

type ExceptionAuthority interface {
	// BudgetExceptionTx answers whether the member manages the budgets of the
	// whole company, as their own right or by a delegation from nobody with a
	// part in the record, which it names (B-BR-EMP-792).
	BudgetExceptionTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor org.CompanyActor, member, record string, people []string) (allowed bool, delegation string, err error)
}

// Exceptions keeps the approvals that pass a budget line. The database refuses
// one that does not match the rule, the lines or the amounts of the moment,
// whatever this code decides.
type Exceptions struct {
	Pool      *pgxpool.Pool
	Authority ExceptionAuthority
}

var _ app.Exceptions = Exceptions{}

func (s Exceptions) AllowTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor org.CompanyActor, member string, source app.Source) (app.Allowance, error) {
	if s.Authority == nil {
		return app.Allowance{}, app.ErrUnavailable
	}
	people, err := q.New(tx).BudgetExceptionPeople(ctx, q.BudgetExceptionPeopleParams{OrgID: scope.OrgID().String(), SourceKind: source.Kind, SourceID: source.ID})
	if err != nil {
		return app.Allowance{}, err
	}
	allowed, delegation, err := s.Authority.BudgetExceptionTx(ctx, tx, scope, actor, member, source.ID, people)
	return app.Allowance{Allowed: allowed, Delegation: delegation}, err
}

func (Exceptions) RecordTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, member, operation string, allowance app.Allowance, source app.Source, sequence int64, exception d.Exception) error {
	if !allowance.Allowed {
		return app.ErrExceptionDenied
	}
	if err := exception.Validate(); err != nil {
		return err
	}
	queries, organization := q.New(tx), scope.OrgID().String()
	if err := queries.RecordBudgetException(ctx, q.RecordBudgetExceptionParams{OrgID: organization, OperationID: operation, SourceKind: source.Kind, SourceID: source.ID, ReviewSequence: sequence,
		PolicyRevision: exception.PolicyRevision, Reason: exception.Reason, Member: member, DelegationID: allowance.Delegation}); err != nil {
		return err
	}
	for _, line := range exception.Lines {
		if err := queries.RecordBudgetExceptionLine(ctx, q.RecordBudgetExceptionLineParams{OrgID: organization, OperationID: operation, LineID: line.LineID, OverCentavos: line.Over}); err != nil {
			return err
		}
	}
	return nil
}

// Explain adds who can act to a refusal. While the company allows no
// exception, or when this read fails, the refusal stays the plain one.
func (s Exceptions) Explain(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member string, source app.Source, refused error) error {
	var refusal *app.Refusal
	if !errors.As(refused, &refusal) {
		return refused
	}
	if s.Pool == nil || len(refusal.Lines) == 0 || len(refusal.Lines) > d.ExceptionLines {
		return app.ErrExceeded
	}
	explained := app.Refusal{Lines: refusal.Lines}
	if err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		policy, err := readOverrunPolicy(ctx, tx, scope)
		if err != nil || !policy.Allowed {
			return err
		}
		allowance, err := s.AllowTx(ctx, tx, scope, actor, member, source)
		if err != nil {
			return err
		}
		if !allowance.Allowed {
			explained.State = app.ExceptionOtherPerson
			return nil
		}
		if explained.Named, err = namedLines(ctx, tx, scope, refusal.Lines); err != nil {
			return err
		}
		explained.State, explained.PolicyRevision, explained.Maximum = app.ExceptionAvailable, policy.Revision, policy.Maximum
		if !policy.Covers(refusal.Lines) {
			explained.State = app.ExceptionAboveMaximum
		}
		return nil
	}); err != nil {
		return app.ErrExceeded
	}
	return &explained
}

func namedLines(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, lines []d.LineOverrun) ([]app.PassedLine, error) {
	over := make(map[string]d.LineOverrun, len(lines))
	ids := make([]string, 0, len(lines))
	for _, line := range lines {
		over[line.LineID] = line
		ids = append(ids, line.LineID)
	}
	rows, err := q.New(tx).BudgetLinesNamed(ctx, q.BudgetLinesNamedParams{OrgID: scope.OrgID().String(), LineIds: ids})
	if err != nil {
		return nil, err
	}
	if len(rows) != len(over) {
		return nil, app.ErrUnavailable
	}
	named := make([]app.PassedLine, 0, len(rows))
	for _, row := range rows {
		named = append(named, app.PassedLine{LineOverrun: over[row.LineID], Input: app.Input{PeriodStart: row.PeriodStart, PeriodEnd: row.PeriodEnd,
			Dimension: d.DimensionKind(row.Dimension), TargetID: row.TargetID, Category: row.Category, Limit: row.LimitCentavos}})
	}
	return named, nil
}

func readOverrunPolicy(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope) (app.OverrunPolicy, error) {
	row, err := q.New(tx).OverrunPolicy(ctx, scope.OrgID().String())
	if err != nil {
		return app.OverrunPolicy{}, err
	}
	policy := app.OverrunPolicy{OverrunRule: d.OverrunRule{Allowed: row.Allowed, Maximum: row.MaximumCentavos}, Revision: row.Revision}
	if row.ChangedAt.Valid {
		policy.ChangedAt = &row.ChangedAt.Time
	}
	return policy, nil
}

var _ app.OverrunService = Store{}

func (s Store) ReadOverrunPolicy(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member string) (app.OverrunPolicy, error) {
	var policy app.OverrunPolicy
	err := s.transaction(ctx, scope, actor, member, false, func(tx pgx.Tx) error {
		var err error
		policy, err = readOverrunPolicy(ctx, tx, scope)
		return err
	})
	return policy, err
}

func (s Store) SaveOverrunPolicy(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member, operation string, expected int64, rule d.OverrunRule) (int64, bool, error) {
	if !audit.ValidID(operation) || expected < 0 {
		return 0, false, d.ErrInvalid
	}
	if err := rule.Validate(); err != nil {
		return 0, false, err
	}
	organization := scope.OrgID().String()
	request, err := json.Marshal([]any{1, organization, member, expected, rule.Allowed, rule.Maximum})
	if err != nil {
		return 0, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(request)
	event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: OverrunPolicyAudit.Action, TargetType: OverrunPolicyAudit.TargetType, TargetID: organization, RequestHash: hex.EncodeToString(hash[:])}
	var revision int64
	var replayed bool
	err = s.transaction(ctx, scope, actor, member, true, func(tx pgx.Tx) error {
		queries := q.New(tx)
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			current, err := readOverrunPolicy(ctx, tx, scope)
			if err != nil {
				return err
			}
			if current.Revision != expected {
				return app.ErrPolicyConflict
			}
			if current.OverrunRule == rule {
				return d.ErrInvalid
			}
			return queries.SaveOverrunPolicy(ctx, q.SaveOverrunPolicyParams{OrgID: organization, Revision: expected + 1, Allowed: rule.Allowed, MaximumCentavos: rule.Maximum, OperationID: operation, Member: member})
		})
		if err != nil {
			return err
		}
		revision, err = queries.OverrunPolicyByOperation(ctx, q.OverrunPolicyByOperationParams{OrgID: organization, OperationID: operation})
		return err
	})
	return revision, replayed && err == nil, err
}

func (s Store) ListLineExceptions(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member, line, after string, limit int) ([]app.LineException, string, error) {
	if limit < 1 || limit > 100 || after != "" && !audit.ValidID(after) {
		return nil, "", d.ErrInvalid
	}
	if !audit.ValidID(line) {
		return nil, "", org.ErrNotFound
	}
	organization, items, next := scope.OrgID().String(), make([]app.LineException, 0, limit), ""
	err := s.transaction(ctx, scope, actor, member, false, func(tx pgx.Tx) error {
		queries := q.New(tx)
		found, err := queries.BudgetLineExists(ctx, q.BudgetLineExistsParams{OrgID: organization, LineID: line})
		if err != nil {
			return err
		}
		if !found {
			return org.ErrNotFound
		}
		rows, err := queries.BudgetLineExceptions(ctx, q.BudgetLineExceptionsParams{OrgID: organization, LineID: line, AfterID: after, RowLimit: int32(limit + 1)})
		if err != nil {
			return err
		}
		for _, row := range rows {
			if len(items) == limit {
				next = items[limit-1].OperationID
				break
			}
			if !row.RecordedAt.Valid {
				return app.ErrUnavailable
			}
			items = append(items, app.LineException{OperationID: row.OperationID, Kind: row.SourceKind, RecordID: row.SourceID, Sequence: row.Sequence, Over: row.OverCentavos, Reason: row.Reason, RecordedAt: orgtime.FormatInstant(row.RecordedAt.Time)})
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return items, next, nil
}
