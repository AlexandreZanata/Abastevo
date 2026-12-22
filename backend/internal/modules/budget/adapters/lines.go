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
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var LineAudit = audit.Definition{Action: "budget.line.create", TargetType: "budget.line"}

type Authority interface {
	CheckBudgetTx(context.Context, pgx.Tx, kernel.OrgScope, org.CompanyActor, string, bool) error
}
type Store struct {
	Pool      *pgxpool.Pool
	Authority Authority
	Audit     auditing.TransactionRunner
}

func (s Store) transaction(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member string, create bool, work func(pgx.Tx) error) error {
	if s.Pool == nil || s.Authority == nil || s.Audit == nil {
		return app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !audit.ValidID(member) {
		return org.ErrNotFound
	}
	return database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		check := func() error { return s.Authority.CheckBudgetTx(ctx, tx, scope, actor, member, create) }
		if err := check(); err != nil {
			return err
		}
		if err := work(tx); err != nil {
			return err
		}
		if !create {
			return check()
		}
		return nil
	})
}

func (s Store) Create(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member, id string, input app.Input) (bool, error) {
	var replayed bool
	err := s.transaction(ctx, scope, actor, member, true, func(tx pgx.Tx) error {
		line, err := input.Validate(scope, id)
		if err != nil {
			return err
		}
		raw, err := json.Marshal([]any{1, scope.OrgID().String(), member, input})
		if err != nil {
			return app.ErrUnavailable
		}
		hash := sha256.Sum256(raw)
		event := audit.Event{OperationID: id, ActorID: actor.AccountID, Action: LineAudit.Action, TargetType: LineAudit.TargetType, TargetID: id, RequestHash: hex.EncodeToString(hash[:])}
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			err := q.New(tx).CreateBudgetLine(ctx, q.CreateBudgetLineParams{
				OrgID: scope.OrgID().String(), LineID: id, Member: member, PeriodStart: line.Period().Start(), PeriodEnd: line.Period().End(),
				Dimension: string(line.Dimension().Kind()), TargetID: input.TargetID, Category: input.Category, LimitCentavos: line.LimitCentavos(),
			})
			var dbErr *pgconn.PgError
			if errors.As(err, &dbErr) && dbErr.Code == "23503" {
				return org.ErrNotFound
			}
			return err
		})
		return err
	})
	return replayed && err == nil, err
}

func (s Store) List(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member, after string, limit int) ([]app.Line, string, error) {
	if limit < 1 || limit > 100 || after != "" && !audit.ValidID(after) {
		return nil, "", d.ErrInvalid
	}
	lines := make([]app.Line, 0, limit)
	var next string
	err := s.transaction(ctx, scope, actor, member, false, func(tx pgx.Tx) error {
		rows, err := q.New(tx).ListBudgetLines(ctx, q.ListBudgetLinesParams{OrgID: scope.OrgID().String(), AfterID: after, RowLimit: int32(limit + 1)})
		if err != nil {
			return err
		}
		for _, row := range rows {
			if len(lines) == limit {
				next = lines[limit-1].ID
				break
			}
			v := app.Input{PeriodStart: row.PeriodStart, PeriodEnd: row.PeriodEnd, Dimension: d.DimensionKind(row.Dimension), TargetID: row.TargetID, Category: row.Category, Limit: row.LimitCentavos}
			if _, err := v.Validate(scope, row.LineID); err != nil {
				return app.ErrUnavailable
			}
			lines = append(lines, app.Line{Input: v, ID: row.LineID, Consumed: row.ConsumedCentavos, Pending: row.PendingCentavos, Held: "0", Available: row.AvailableCentavos, OverCommitted: row.OverCommitted, Exceptions: row.Exceptions})
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return lines, next, nil
}
