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
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

const (
	categoryTarget = "expense.category"
	categoryAction = "expense.category.changed"
	choiceTarget   = "expense.category_choice"
	choiceAction   = "expense.category_choice.changed"
)

func CategoryAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: categoryAction, TargetType: categoryTarget}, {Action: choiceAction, TargetType: choiceTarget}}
}

var _ app.CategoryService = ReviewStore{}

func categoryEvent(actor organization.CompanyActor, operation, action, target, id string, request ...any) (audit.Event, error) {
	data, err := json.Marshal(append([]any{1}, request...))
	if err != nil {
		return audit.Event{}, app.ErrUnavailable
	}
	hash := sha256.Sum256(data)
	return audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: action, TargetType: target, TargetID: id, RequestHash: hex.EncodeToString(hash[:])}, nil
}

// categories proves the right to the company settings (B-BR-EMP-810).
func (s ReviewStore) categories(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, write bool, run func(pgx.Tx, *q.Queries) error) error {
	if err := s.ready(scope, actor, member, scope.OrgID().String(), app.ReviewRead); err != nil {
		return err
	}
	return database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckExpenseCategoriesTx(ctx, tx, scope, actor, member, write); err != nil {
			return err
		}
		return run(tx, q.New(tx))
	})
}

// ListCategories answers the active categories and then the ones retired last.
func (s ReviewStore) ListCategories(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string) ([]app.CompanyCategory, error) {
	items := []app.CompanyCategory{}
	err := s.categories(ctx, scope, actor, member, false, func(_ pgx.Tx, queries *q.Queries) error {
		rows, err := queries.ExpenseCategories(ctx, q.ExpenseCategoriesParams{OrgID: scope.OrgID().String(), RowLimit: 2 * app.MaxCategories})
		for _, r := range rows {
			if !r.RecordedAt.Valid || r.RecordedAt.InfinityModifier != pgtype.Finite {
				return app.ErrUnavailable
			}
			items = append(items, app.CompanyCategory{ID: r.ID, Version: r.Version, Category: r.Category, Name: r.Name, State: r.State, ChangedAt: orgtime.FormatInstant(r.RecordedAt.Time)})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

// lastCategory is empty when the company has no such category.
func lastCategory(ctx context.Context, queries *q.Queries, org, id string) (app.CompanyCategory, error) {
	row, err := queries.ExpenseCategory(ctx, q.ExpenseCategoryParams{OrgID: org, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.CompanyCategory{}, nil
	}
	return app.CompanyCategory{ID: id, Version: row.Version, Category: row.Category, Name: row.Name, State: row.State}, err
}

// SaveCategory stores one version. The operation that creates a category also
// names it, so a repeated request answers the same one.
func (s ReviewStore) SaveCategory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, operation string, input app.CategoryInput) (string, int64, bool, error) {
	id, org := input.ID, scope.OrgID().String()
	if input.Command == app.CategoryCreate {
		id = operation
	}
	if !audit.ValidID(operation) || !audit.ValidID(id) {
		return "", 0, false, review.ErrInvalid
	}
	event, err := categoryEvent(actor, operation, categoryAction, categoryTarget, id, org, member, input)
	if err != nil {
		return "", 0, false, err
	}
	var version int64
	var replayed bool
	err = s.categories(ctx, scope, actor, member, true, func(tx pgx.Tx, queries *q.Queries) error {
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, _ pgx.Tx) error {
			last, err := lastCategory(ctx, queries, org, id)
			if err != nil {
				return err
			}
			if last.ID == "" && input.Command != app.CategoryCreate {
				return app.ErrNotFound
			}
			next, err := input.Next(last)
			if err != nil {
				return err
			}
			err = queries.InsertExpenseCategory(ctx, q.InsertExpenseCategoryParams{OrgID: org, ID: id, CategoryVersion: next.Version, Category: next.Category, Name: next.Name, State: next.State, OperationID: operation, Member: member})
			var refused *pgconn.PgError
			if errors.As(err, &refused) {
				switch refused.ConstraintName {
				case "org_expense_categories_name":
					return app.ErrCategoryName
				case "org_expense_categories_limit":
					return access.ErrLimitReached
				}
			}
			return err
		})
		if err != nil {
			return err
		}
		version, err = queries.ExpenseCategoryByOperation(ctx, q.ExpenseCategoryByOperationParams{OrgID: org, ID: id, OperationID: operation})
		return err
	})
	if err != nil {
		return "", 0, false, err
	}
	return id, version, replayed, nil
}

func readCategory(ctx context.Context, queries *q.Queries, org, id string, source q.ExpenseReviewSourceRow) (app.CategoryView, error) {
	history, err := reviewHistory(ctx, queries, org, id, source)
	if err != nil {
		return app.CategoryView{}, err
	}
	if _, err = app.ReplayReview(history); err != nil {
		return app.CategoryView{}, err
	}
	rows, err := queries.ExpenseCategoryChoices(ctx, q.ExpenseCategoryChoicesParams{OrgID: org, ExpenseID: id})
	if err != nil {
		return app.CategoryView{}, err
	}
	choices := make([]app.CategoryChoice, 0, len(rows))
	for i, r := range rows {
		if r.Revision != int64(i+1) || !r.RecordedAt.Valid || r.RecordedAt.InfinityModifier != pgtype.Finite {
			return app.CategoryView{}, app.ErrUnavailable
		}
		choices = append(choices, app.NewCategoryChoice(r.ReviewSequence, app.CategoryChoice{Revision: r.Revision, Category: r.Category, ID: r.CategoryID, Version: r.CategoryVersion,
			Name: r.Name, RecordedAt: orgtime.FormatInstant(r.RecordedAt.Time)}))
	}
	return app.ViewCategory(id, history, choices), nil
}

func (s ReviewStore) ReadCategory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id string) (app.CategoryView, error) {
	var view app.CategoryView
	org := scope.OrgID().String()
	err := s.transaction(ctx, scope, actor, member, id, app.ReviewRead, func(_ pgx.Tx, queries *q.Queries) error {
		source, err := reviewSource(ctx, queries, scope, actor, member, id, app.ReviewRead)
		if err != nil {
			return err
		}
		if view, err = readCategory(ctx, queries, org, id, source); err != nil {
			return err
		}
		rows, err := queries.ExpenseCategories(ctx, q.ExpenseCategoriesParams{OrgID: org, Category: view.Category, RowLimit: app.MaxCategories})
		for _, r := range rows {
			view.Options = append(view.Options, app.CategoryOption{ID: r.ID, Version: r.Version, Name: r.Name})
		}
		return err
	})
	if err != nil {
		return app.CategoryView{}, err
	}
	return view, nil
}

func (s ReviewStore) ChooseCategory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id, operation string, input app.ChoiceInput) (int64, bool, error) {
	if !audit.ValidID(operation) {
		return 0, false, review.ErrInvalid
	}
	org := scope.OrgID().String()
	event, err := categoryEvent(actor, operation, choiceAction, choiceTarget, id, org, id, member, input)
	if err != nil {
		return 0, false, err
	}
	var revision int64
	var replayed bool
	err = s.transaction(ctx, scope, actor, member, id, app.ReviewDecide, func(tx pgx.Tx, queries *q.Queries) error {
		source, err := reviewSource(ctx, queries, scope, actor, member, id, app.ReviewDecide)
		if err != nil {
			return err
		}
		if err := changeable(ctx, tx, scope, actor, member, id, source); err != nil {
			return err
		}
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			view, err := readCategory(ctx, queries, org, id, source)
			if err != nil {
				return err
			}
			var wanted app.CompanyCategory
			if audit.ValidID(input.CategoryID) {
				if wanted, err = lastCategory(ctx, queries, org, input.CategoryID); err != nil {
					return err
				}
			}
			next, err := view.Admit(input, wanted)
			if err != nil {
				return err
			}
			if err := s.open(ctx, tx, scope, source.ReportingDay); err != nil {
				return err
			}
			return queries.InsertExpenseCategoryChoice(ctx, q.InsertExpenseCategoryChoiceParams{OrgID: org, ExpenseID: id, ChoiceRevision: next.Revision, ReviewSequence: view.Sequence,
				Category: next.Category, CategoryID: next.ID, CategoryVersion: next.Version, OperationID: operation, Member: member})
		})
		if err != nil {
			return err
		}
		revision, err = queries.ExpenseCategoryChoiceByOperation(ctx, q.ExpenseCategoryChoiceByOperationParams{OrgID: org, ExpenseID: id, OperationID: operation})
		return err
	})
	if err != nil {
		return 0, false, err
	}
	return revision, replayed, nil
}
