package adapters

import (
	"context"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/accountant"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var _ app.Accountant = Store{}

// AccountantIncome reads the statement of one period at one cutoff. The screen
// and the file share it, so that both show the same figures.
func AccountantIncome(ctx context.Context, q *db.Queries, org string, period accountant.Period, asOf time.Time) ([]app.IncomeMonth, accountant.Result, error) {
	rows, err := q.FiscalIncomeStatement(ctx, db.FiscalIncomeStatementParams{OrgID: org, AsOf: cashAt(asOf),
		Since: pgtype.Date{Time: period.Since, Valid: true}, UntilAt: pgtype.Date{Time: period.Until, Valid: true}})
	if err != nil {
		return nil, accountant.Result{}, err
	}
	if len(rows) != period.Months() {
		return nil, accountant.Result{}, app.ErrUnavailable
	}
	months, facts := make([]app.IncomeMonth, 0, len(rows)), make([]accountant.Facts, 0, len(rows))
	for i, row := range rows {
		fact := accountant.Facts{Gross: row.Gross, Returned: row.Returned, Reversed: row.Reversed, Revenue: row.Revenue, Cost: row.Cost,
			Expense: row.Expense, Adjustment: row.Adjustment, Entries: row.Entries}
		result, err := fact.Resolve()
		if err != nil || row.Month != period.Since.AddDate(0, i, 0).Format("2006-01") {
			return nil, accountant.Result{}, app.ErrUnavailable
		}
		months, facts = append(months, app.IncomeMonth{Month: row.Month, Result: result}), append(facts, fact)
	}
	total, err := accountant.Total(facts)
	if err != nil {
		return nil, accountant.Result{}, app.ErrUnavailable
	}
	return months, total, nil
}

func (s Store) IncomeStatement(ctx context.Context, p app.Principal, in app.IncomeQuery) (app.IncomeStatement, error) {
	period, err := accountant.ParsePeriod(in.From, in.To)
	if err != nil {
		return app.IncomeStatement{}, app.ErrInvalid
	}
	out := app.IncomeStatement{From: in.From, To: in.To}
	org := p.Scope.OrgID().String()
	err = s.journal(ctx, p, app.LedgerReadPolicy(), func(tx pgx.Tx, dir site.Directory) error {
		if err := dir.Whole(); err != nil {
			return err
		}
		q := db.New(tx)
		snap, e := cashSnapshot(ctx, q, org, app.CashPosition{})
		if e != nil {
			return e
		}
		out.AsOf = snap.AsOf
		out.Months, out.Total, e = AccountantIncome(ctx, q, org, period, snap.AsOf)
		return e
	})
	if err != nil {
		return app.IncomeStatement{}, err
	}
	return out, nil
}

// AccountantSides ages the rows of FiscalOpenBalance. It accepts one row for
// each bucket or one row for each open part, and refuses them unless they add
// up to the balance of the accounts.
func AccountantSides(rows []db.FiscalOpenBalanceRow) (receivable, payable accountant.Side, err error) {
	if len(rows) == 0 {
		return accountant.Side{}, accountant.Side{}, app.ErrUnavailable
	}
	in, out := accountant.NewParts(), accountant.NewParts()
	for _, row := range rows {
		var parts *accountant.Parts
		switch {
		// One row without a part carries the balance of a company that owes and
		// expects nothing.
		case row.Direction == "" && len(rows) == 1:
			continue
		case row.Direction == "IN":
			parts = in
		case row.Direction == "OUT":
			parts = out
		default:
			return accountant.Side{}, accountant.Side{}, app.ErrUnavailable
		}
		if parts.Add(accountant.Bucket(row.Bucket), row.Amount, row.Parts) != nil {
			return accountant.Side{}, accountant.Side{}, app.ErrUnavailable
		}
	}
	if receivable, err = in.Side(rows[0].Receivable); err != nil {
		return accountant.Side{}, accountant.Side{}, app.ErrUnavailable
	}
	if payable, err = out.Side(rows[0].Payable); err != nil {
		return accountant.Side{}, accountant.Side{}, app.ErrUnavailable
	}
	return receivable, payable, nil
}

// Ageing shows cash, so it needs the finance right too, granted directly.
func (s Store) Ageing(ctx context.Context, p app.Principal) (app.Ageing, error) {
	var out app.Ageing
	org := p.Scope.OrgID().String()
	err := s.journal(ctx, p, app.CashPolicy(false), func(tx pgx.Tx, dir site.Directory) error {
		if err := dir.Whole(); err != nil {
			return err
		}
		q := db.New(tx)
		snap, e := cashSnapshot(ctx, q, org, app.CashPosition{})
		if e != nil {
			return e
		}
		today, e := q.FiscalToday(ctx, org)
		if e != nil {
			return e
		}
		rows, e := q.FiscalOpenBalance(ctx, db.FiscalOpenBalanceParams{OrgID: org, AsOf: cashAt(snap.AsOf), Today: today, RowLimit: int64(2 * len(accountant.Buckets))})
		if e != nil {
			return e
		}
		out.AsOf, out.Today = snap.AsOf, today
		out.Receivable, out.Payable, e = AccountantSides(rows)
		return e
	})
	if err != nil {
		return app.Ageing{}, err
	}
	return out, nil
}
