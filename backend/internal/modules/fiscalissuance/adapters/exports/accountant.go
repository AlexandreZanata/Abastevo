package exports

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	fiscalpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/accountant"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Kinds of the files for the accountant (B-BR-FIS-256 and 259).
const (
	EntryListKind   = "fiscal.entries.csv"
	IncomeKind      = "fiscal.income_statement.csv"
	OpenBalanceKind = "fiscal.open_balance.csv"
	CashListKind    = "fiscal.cash.csv"

	readLedger = permissions.Permission("fiscal.ledger.read")
	readCash   = permissions.Permission("fin.payment.record")

	listPage = 2000
	zeroUUID = "00000000-0000-0000-0000-000000000000"
)

// source reads one list at the cutoff of the job. day is the calendar day of
// the company at that cutoff.
type source struct {
	q      *db.Queries
	org    string
	period accountant.Period
	asOf   time.Time
	day    string
	limit  int64
	row    func(...domain.Cell) error
}

type accountantList struct {
	pool       *pgxpool.Pool
	requesters Requesters
	spec       domain.ListSpec
	// second guards the files that show cash (B-BR-FIS-256).
	second permissions.Permission
	// periodic lists take the months of a period. The open balance has none.
	periodic bool
	write    func(context.Context, source) error
}

var (
	_ app.Format                 = accountantList{}
	_ app.FormatSecondPermission = accountantList{}
)

// Accountant returns the four lists. Each holds the figures that the screen
// shows for the same cutoff.
func Accountant(pool *pgxpool.Pool, requesters Requesters) []app.Format {
	return []app.Format{
		accountantList{pool: pool, requesters: requesters, spec: entrySpec, periodic: true, write: writeEntries},
		accountantList{pool: pool, requesters: requesters, spec: incomeSpec, periodic: true, write: writeIncome},
		accountantList{pool: pool, requesters: requesters, spec: openSpec, second: readCash, write: writeOpen},
		accountantList{pool: pool, requesters: requesters, spec: cashSpec, second: readCash, periodic: true, write: writeCash},
	}
}

func (f accountantList) Kind() string { return f.spec.Kind }
func (f accountantList) ReadPermission() permissions.Permission {
	return permissions.Permission(f.spec.ReadPermission)
}
func (f accountantList) SecondPermission() permissions.Permission { return f.second }
func (accountantList) MediaType() string                          { return domain.ListMediaType }
func (accountantList) Limits() domain.Limits                      { return domain.DefaultLimits() }

// parse accepts exactly the months of the period, or exactly no parameter.
func (f accountantList) parse(raw []byte) (accountant.Period, error) {
	canonical, err := domain.CanonicalParameters(raw)
	if err != nil || !bytes.Equal(canonical, raw) {
		return accountant.Period{}, domain.ErrInvalid
	}
	var values map[string]string
	if json.Unmarshal(raw, &values) != nil {
		return accountant.Period{}, domain.ErrInvalid
	}
	from, first := values["from"]
	to, last := values["to"]
	if !f.periodic {
		if len(values) != 0 {
			return accountant.Period{}, domain.ErrInvalid
		}
		return accountant.Period{}, nil
	}
	if !first || !last || len(values) != 2 {
		return accountant.Period{}, domain.ErrInvalid
	}
	period, err := accountant.ParsePeriod(from, to)
	if err != nil {
		return accountant.Period{}, domain.ErrInvalid
	}
	return period, nil
}

func (f accountantList) Canonical(raw []byte) ([]byte, error) {
	if _, err := f.parse(raw); err != nil {
		return nil, err
	}
	return bytes.Clone(raw), nil
}

func (f accountantList) Produce(ctx context.Context, in app.ProduceInput, sink *domain.Sink) error {
	if f.pool == nil || missing(f.requesters) || sink == nil {
		return app.ErrUnavailable
	}
	if in.Scope.Validate() != nil || in.Requester.Validate() != nil || !domain.ValidID(in.ExportID) || in.AsOf.IsZero() {
		return domain.ErrInvalid
	}
	period, err := f.parse(in.Parameters)
	if err != nil {
		return err
	}
	org := in.Scope.OrgID().String()
	return scoped(ctx, f.pool, f.requesters, in, f, func(tx pgx.Tx) error {
		q := db.New(tx)
		basis, err := q.FiscalExportBasis(ctx, db.FiscalExportBasisParams{OrgID: org, AsOf: at(in.AsOf)})
		if err != nil {
			return err
		}
		writer, err := domain.NewListWriter(sink, f.spec, domain.ListBasis{ExportID: in.ExportID, OrganizationID: org, OrganizationName: basis.Name,
			OrganizationTimeZone: basis.TimeZone, RequesterMembershipID: in.Requester.MembershipID, AsOf: in.AsOf, GeneratedAt: basis.GeneratedAt.Time, Filters: in.Parameters})
		if err != nil {
			return err
		}
		if err := f.write(ctx, source{q: q, org: org, period: period, asOf: in.AsOf.UTC(), day: basis.Today, limit: f.Limits().Rows, row: writer.Row}); err != nil {
			return err
		}
		return writer.Close()
	})
}

func at(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t.UTC(), Valid: true} }

func column(name string, kind domain.ColumnType, unit, note string) domain.Column {
	return domain.Column{Name: name, Type: kind, Unit: unit, Note: note}
}

func text(name, note string) domain.Column { return column(name, domain.TextColumn, "", note) }
func cents(name, note string) domain.Column {
	return column(name, domain.IntegerColumn, "BRL centavos", note)
}

const (
	notTax      = "Management figures for all establishments of the company, before any tax. They are not a tax calculation, an accounting statement or a fiscal document."
	reviewLabel = "registro sem revisão contábil"
	declaredDay = "Day of the fact in the calendar of the company: the declared day, or the day of the record without one. The months follow it."
)

var actorOmitted = domain.Omission{Column: "actor_membership_id", Reason: "PURPOSE_LIMITED", Note: "Who recorded the fact stays in the change log of the company."}

var entrySpec = domain.ListSpec{
	Kind: EntryListKind, File: "fiscal_company_entries.csv", ReadPermission: string(readLedger),
	Columns: []domain.Column{
		text("entry_id", ""), text("kind", ""), text("reporting_day", declaredDay),
		column("recorded_at", domain.InstantColumn, "", ""), text("occurred_on", "Day declared by the person, when it is another one."),
		text("sku", ""), text("unit", ""), column("quantity_delta", domain.IntegerColumn, "thousandths of the unit", "Signed change of the stock."),
		cents("stock_value_delta", "Signed change of the stock value."), cents("revenue", "Negative in a return and in the reversal of a sale."),
		cents("cost", ""), cents("expense", ""), cents("adjustment", "Differences of a count, of a corrected purchase or of goods sent back to a supplier."), cents("opening", "Balance that existed before the first entry. It is no result."),
		text("expense_category", ""), text("original_id", "Entry that a return or a reversal undoes."), text("corrects_id", "Purchase that a correction changes, or the sale or purchase of the goods in a quantity return."),
		text("document_id", "Commercial sale that holds this line. Its payments and its open balance name this entry."),
	},
	Omitted: []domain.Omission{actorOmitted, {Column: "opening_cash", Reason: "FINANCE_ONLY",
		Note: "The opening cash balance and its reversal need the finance permission and are not in this list. They change no result."}},
	Review: domain.NotApplicable, ReviewLabel: reviewLabel,
	ContentBasis: "Entries of the period recorded at or before as_of. " + notTax,
	Ordering:     []string{"reporting_day", "recorded_at", "entry_id"},
}

func writeEntries(ctx context.Context, s source) error {
	next := db.FiscalEntryListParams{OrgID: s.org, AsOf: at(s.asOf), AfterDay: s.period.Since.Format(time.DateOnly), UntilAt: pgtype.Date{Time: s.period.Until, Valid: true},
		AfterAt: at(time.Unix(0, 0)), AfterID: zeroUUID, RowLimit: listPage}
	for {
		rows, err := s.q.FiscalEntryList(ctx, next)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := s.row(domain.Text(r.EntryID), domain.Text(r.Kind), domain.Text(r.Day), domain.Instant(r.RecordedAt.Time), optional(r.OccurredOn), optional(r.Sku), optional(r.Unit),
				domain.Integer(r.Quantity), domain.Integer(r.Value), domain.Integer(r.Revenue), domain.Integer(r.Cost), domain.Integer(r.Expense), domain.Integer(r.Adjustment),
				domain.Integer(r.Opening), optional(r.ExpenseCategory), optional(r.OriginalID), optional(r.CorrectsID), optional(r.DocumentID)); err != nil {
				return err
			}
		}
		if len(rows) < listPage {
			return nil
		}
		last := rows[len(rows)-1]
		next.AfterDay, next.AfterAt, next.AfterID = last.Day, last.RecordedAt, last.EntryID
	}
}

var incomeSpec = domain.ListSpec{
	Kind: IncomeKind, File: "fiscal_company_income_statement.csv", ReadPermission: string(readLedger),
	Columns: []domain.Column{
		text("month", ""), cents("gross_revenue", "Sales and services."), cents("returned", "Returns recorded in the month, also of earlier sales."),
		cents("reversed", "Sales and services undone by a reversal in the month."), cents("revenue", "gross_revenue - returned - reversed."),
		cents("cost", "Average cost of the goods that left, less the goods that came back."), cents("gross_profit", "revenue - cost."),
		cents("expense", "Expenses and goods withdrawn for own use."), cents("adjustment", "Differences of counts, of corrected purchases and of goods sent back to a supplier."),
		cents("result", "gross_profit - expense + adjustment."), column("entries", domain.IntegerColumn, "count", ""),
	},
	Omitted: []domain.Omission{{Column: "financial_result", Reason: "OTHER_FILE",
		Note: "Interest, discounts and fees of payments and debts written off are not in the result. They are in the cash file of the same months."}},
	Review: domain.NotApplicable, ReviewLabel: reviewLabel,
	ContentBasis: "One row for each month of the period, from entries recorded at or before as_of. " + notTax,
	Ordering:     []string{"month"},
}

func writeIncome(ctx context.Context, s source) error {
	months, _, err := fiscalpg.AccountantIncome(ctx, s.q, s.org, s.period, s.asOf)
	if err != nil {
		return err
	}
	for _, m := range months {
		cells := []domain.Cell{domain.Text(m.Month)}
		for _, raw := range []string{m.Gross, m.Returned, m.Reversed, m.Revenue, m.Cost, m.GrossProfit, m.Expense, m.Adjustment, m.Result.Result} {
			cell, err := exact(raw)
			if err != nil {
				return err
			}
			cells = append(cells, cell)
		}
		if err := s.row(append(cells, domain.Integer(m.Entries))...); err != nil {
			return err
		}
	}
	return nil
}

var openSpec = domain.ListSpec{
	Kind: OpenBalanceKind, File: "fiscal_company_open_balance.csv", ReadPermission: string(readLedger),
	Columns: []domain.Column{
		text("direction", "IN is money to receive. OUT is money to pay, or to give back."), text("bucket", "Age at as_of in the calendar of the company. UNDATED has no due date, so it has no age."),
		text("due_on", "Empty when no due date was recorded."), column("days_overdue", domain.IntegerColumn, "days", "Empty without a due date."),
		cents("open_amount", ""), text("entry_id", ""), text("entry_kind", ""), text("sku", "Product of the entry. A commercial sale shows its first line."), text("entry_day", ""),
		column("installment", domain.IntegerColumn, "ordinal", "Empty without a due date."),
	},
	Omitted: []domain.Omission{{Column: "counterparty", Reason: "NOT_RECORDED", Note: "The journal records no name or document of a customer or supplier."}},
	Review:  domain.NotApplicable, ReviewLabel: reviewLabel,
	ContentBasis: "Every open part of sales, services, purchases, expenses and opening balances at as_of, whatever its date. The rows of a direction add up to its open balance. " + notTax,
	Ordering:     []string{"direction", "due_on", "entry_id", "installment"},
}

func writeOpen(ctx context.Context, s source) error {
	rows, err := s.q.FiscalOpenBalance(ctx, db.FiscalOpenBalanceParams{OrgID: s.org, AsOf: at(s.asOf), Today: s.day, Detail: true, RowLimit: s.limit + 1})
	if err != nil {
		return err
	}
	if int64(len(rows)) > s.limit {
		return domain.ErrTooLarge
	}
	// The parts are the whole balance or there is no file.
	if _, _, err := fiscalpg.AccountantSides(rows); err != nil {
		return err
	}
	for _, r := range rows {
		if r.Direction == "" {
			return nil
		}
		days, err := accountant.DaysOverdue(r.Due, s.day)
		if err != nil {
			return app.ErrUnavailable
		}
		overdue, installment := domain.Empty(), domain.Empty()
		if r.Due != "" {
			overdue, installment = domain.Integer(int64(days)), domain.Integer(int64(r.Installment))
		}
		open, err := exact(r.Amount)
		if err != nil {
			return err
		}
		if err := s.row(domain.Text(r.Direction), domain.Text(r.Bucket), optional(r.Due), overdue, open, domain.Text(r.EntryID), domain.Text(r.Kind),
			optional(r.Sku), domain.Text(r.SourceDay), installment); err != nil {
			return err
		}
	}
	return nil
}

var cashSpec = domain.ListSpec{
	Kind: CashListKind, File: "fiscal_company_cash.csv", ReadPermission: string(readLedger),
	Columns: []domain.Column{
		text("movement_id", ""), text("entry_id", ""), text("entry_kind", ""), text("kind", "SETTLE, REFUND, WRITE_OFF or REVERSE, which undoes one of them."),
		text("direction", "IN or OUT of the cash of the company. A write-off keeps the direction of the debt."), text("method", ""), cents("amount", "Money on the bank side. Zero in a write-off."),
		cents("principal", "Part of the debt that this row clears. A row in the other direction gives it back."), cents("interest", ""), cents("discount", ""), cents("fee", ""),
		text("write_off_reason", "UNCOLLECTIBLE is an expense and FORGIVEN is income, for the principal. Empty in a payment."),
		text("reporting_day", declaredDay), column("recorded_at", domain.InstantColumn, "", ""),
		text("occurred_on", "Day declared by the person, when it is another one."), text("original_id", "Movement that a reversal undoes."),
	},
	Omitted: []domain.Omission{actorOmitted, {Column: "reference", Reason: "PURPOSE_LIMITED", Note: "The bank reference is stored only as a digest."}},
	Review:  domain.NotApplicable, ReviewLabel: reviewLabel,
	ContentBasis: "Payments, refunds, write-offs and reversals declared by people in the period and recorded at or before as_of. The system moves no money and confirms no payment. " + notTax,
	Ordering:     []string{"reporting_day", "recorded_at", "movement_id"},
}

func writeCash(ctx context.Context, s source) error {
	next := db.FiscalCashListParams{OrgID: s.org, AsOf: at(s.asOf), AfterDay: s.period.Since.Format(time.DateOnly), UntilAt: pgtype.Date{Time: s.period.Until, Valid: true},
		AfterAt: at(time.Unix(0, 0)), AfterID: zeroUUID, RowLimit: listPage}
	for {
		rows, err := s.q.FiscalCashList(ctx, next)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := s.row(domain.Text(r.MovementID), domain.Text(r.EntryID), domain.Text(r.EntryKind), domain.Text(r.Kind), domain.Text(r.Direction), domain.Text(r.Method),
				domain.Integer(r.AmountCentavos), domain.Integer(r.Principal), domain.Integer(r.Interest), domain.Integer(r.Discount), domain.Integer(r.Fee), optional(r.WriteOffReason), domain.Text(r.Day), domain.Instant(r.RecordedAt.Time), optional(r.OccurredOn), optional(r.OriginalID)); err != nil {
				return err
			}
		}
		if len(rows) < listPage {
			return nil
		}
		last := rows[len(rows)-1]
		next.AfterDay, next.AfterAt, next.AfterID = last.Day, last.RecordedAt, last.MovementID
	}
}

func optional(v string) domain.Cell {
	if v == "" {
		return domain.Empty()
	}
	return domain.Text(v)
}

// exact keeps a decimal sum as an integer cell. A sum beyond it has no file.
func exact(raw string) (domain.Cell, error) {
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return domain.Cell{}, app.ErrUnavailable
	}
	return domain.Integer(v), nil
}
