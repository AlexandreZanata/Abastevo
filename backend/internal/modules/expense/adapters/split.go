package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/expense"
	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

const (
	splitTarget = "expense.split"
	splitAction = "expense.split.changed"
)

func SplitAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: splitAction, TargetType: splitTarget}}
}

var _ app.SplitService = ReviewStore{}

// wholeCompany proves the review of every expense of the company, which a split
// needs because it moves a cost between places (B-BR-EMP-800).
func (s ReviewStore) wholeCompany(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id string, action app.ReviewAction, run func(pgx.Tx, *q.Queries) error) error {
	if err := s.ready(scope, actor, member, id, action); err != nil {
		return err
	}
	return database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		check := func() error { return s.Authority.CheckWholeExpenseReviewTx(ctx, tx, scope, actor, member, action) }
		if err := check(); err != nil {
			return err
		}
		if err := run(tx, q.New(tx)); err != nil || action.Write() {
			return err
		}
		return check()
	})
}

// changeable refuses a change by the person who recorded the expense, alone or
// through a delegation from them (B-BR-EMP-725). It runs before the audit event,
// which names the delegation.
func changeable(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor organization.CompanyActor, member, id string, source q.ExpenseReviewSourceRow) error {
	if source.AuthorAccount == actor.AccountID || source.AuthorMembership == member || source.AuthorEmployee == source.ActorEmployee {
		return review.ErrSelfApproval
	}
	noted, err := accesspg.NotedDelegationTx(ctx, tx)
	if err != nil || noted == "" {
		return err
	}
	free, err := accesspg.SettleDelegationsTx(ctx, tx, scope, id)
	if err == nil && !free {
		return review.ErrSelfApproval
	}
	return err
}

// open refuses a change while the month of the expense is locked.
func (s ReviewStore) open(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, day string) error {
	period, err := s.Periods.StateForDayTx(ctx, tx, scope, day)
	if err != nil || period.Day != day || period.Validate() != nil {
		return app.ErrUnavailable
	}
	if !period.Writable() {
		return app.ErrPeriodLocked
	}
	return nil
}

func readSplit(ctx context.Context, queries *q.Queries, org, id string, source q.ExpenseReviewSourceRow) (app.SplitView, error) {
	history, err := reviewHistory(ctx, queries, org, id, source)
	if err != nil {
		return app.SplitView{}, err
	}
	if _, err = app.ReplayReview(history); err != nil {
		return app.SplitView{}, err
	}
	rows, err := queries.ExpenseSplits(ctx, q.ExpenseSplitsParams{OrgID: org, ExpenseID: id})
	if err != nil {
		return app.SplitView{}, err
	}
	versions := make([]app.SplitVersion, 0, len(rows))
	for i, r := range rows {
		if r.Version != int64(i+1) || !r.RecordedAt.Valid || r.RecordedAt.InfinityModifier != pgtype.Finite {
			return app.SplitView{}, app.ErrUnavailable
		}
		versions = append(versions, app.NewSplitVersion(r.ReviewSequence, app.SplitVersion{Version: r.Version, Dimension: r.Dimension, Amount: r.CompanyCentavos,
			Reason: r.Reason, RecordedAt: orgtime.FormatInstant(r.RecordedAt.Time)}))
	}
	return app.ViewSplit(id, history[len(history)-1], versions), nil
}

func (s ReviewStore) ReadSplit(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id string) (app.SplitView, error) {
	var view app.SplitView
	org := scope.OrgID().String()
	err := s.wholeCompany(ctx, scope, actor, member, id, app.ReviewRead, func(_ pgx.Tx, queries *q.Queries) error {
		source, err := reviewSource(ctx, queries, scope, actor, member, id, app.ReviewRead)
		if err != nil {
			return err
		}
		if view, err = readSplit(ctx, queries, org, id, source); err != nil {
			return err
		}
		places, err := queries.ExpensePlaces(ctx, q.ExpensePlacesParams{OrgID: org, ExpenseID: id})
		if err != nil {
			return err
		}
		view.Asset = app.Place{ID: places.AssetID, Name: places.AssetName, Code: places.AssetCode}
		if places.CostCentreID != "" {
			view.CostCentre = &app.Place{ID: places.CostCentreID, Name: places.CostCentreName, Code: places.CostCentreCode}
		}
		parts, err := queries.ExpenseSplitParts(ctx, q.ExpenseSplitPartsParams{OrgID: org, ExpenseID: id})
		if err != nil {
			return err
		}
		for _, p := range parts {
			v := &view.Versions[p.Version-1]
			v.Parts = append(v.Parts, app.SplitPartView{SplitPart: app.SplitPart{TargetID: p.TargetID, Amount: p.CompanyCentavos}, Name: p.Name, Code: p.Code})
		}
		return nil
	})
	if err != nil {
		return app.SplitView{}, err
	}
	return view, nil
}

func (s ReviewStore) SaveSplit(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id, operation string, input app.SplitInput) (int64, bool, error) {
	if !audit.ValidID(operation) {
		return 0, false, review.ErrInvalid
	}
	org := scope.OrgID().String()
	data, err := json.Marshal([]any{1, org, id, member, input})
	if err != nil {
		return 0, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(data)
	event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: splitAction, TargetType: splitTarget, TargetID: id, RequestHash: hex.EncodeToString(hash[:])}
	var version int64
	var replayed bool
	err = s.wholeCompany(ctx, scope, actor, member, id, app.ReviewDecide, func(tx pgx.Tx, queries *q.Queries) error {
		source, err := reviewSource(ctx, queries, scope, actor, member, id, app.ReviewDecide)
		if err != nil {
			return err
		}
		if err := changeable(ctx, tx, scope, actor, member, id, source); err != nil {
			return err
		}
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			view, err := readSplit(ctx, queries, org, id, source)
			if err != nil {
				return err
			}
			total, amounts, err := view.Admit(input)
			if err != nil {
				return err
			}
			if err := s.open(ctx, tx, scope, source.ReportingDay); err != nil {
				return err
			}
			if err := queries.InsertExpenseSplit(ctx, q.InsertExpenseSplitParams{OrgID: org, ExpenseID: id, SplitVersion: view.Version + 1, ReviewSequence: view.Sequence, Dimension: input.Dimension,
				CompanyCentavos: total, Reason: input.Reason, OperationID: operation, Member: member}); err != nil || len(amounts) == 0 {
				return err
			}
			targets := make([]string, 0, len(amounts))
			for _, part := range input.Parts {
				targets = append(targets, part.TargetID)
			}
			err = queries.InsertExpenseSplitParts(ctx, q.InsertExpenseSplitPartsParams{OrgID: org, ExpenseID: id, SplitVersion: view.Version + 1, Dimension: input.Dimension, Targets: targets, Amounts: amounts})
			var refused *pgconn.PgError
			if errors.As(err, &refused) && refused.Code == "23503" {
				return review.ErrInvalid
			}
			return err
		})
		if err != nil {
			return err
		}
		version, err = queries.ExpenseSplitByOperation(ctx, q.ExpenseSplitByOperationParams{OrgID: org, ExpenseID: id, OperationID: operation})
		return err
	})
	// The database checks the budget lines at the commit, with every part there.
	var refused *pgconn.PgError
	if errors.As(err, &refused) && refused.Code == "23514" && refused.ConstraintName == "org_budget_limit" {
		return 0, false, budget.ErrExceeded
	}
	if err != nil {
		return 0, false, err
	}
	return version, replayed, nil
}
