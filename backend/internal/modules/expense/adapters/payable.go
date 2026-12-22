package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/expense"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

const payableTarget = "expense.payable"

func payableAction(kind app.PayableKind) string {
	return payableTarget + "." + strings.ToLower(string(kind))
}

func PayableAuditDefinitions() []audit.Definition {
	return []audit.Definition{
		{Action: payableAction(app.PayableRecorded), TargetType: payableTarget},
		{Action: payableAction(app.PayablePayment), TargetType: payableTarget},
		{Action: payableAction(app.PayableReversal), TargetType: payableTarget},
		{Action: payableAction(app.PayableCancellation), TargetType: payableTarget},
	}
}

func supplierPayable(r q.ListPayablesRow) app.SupplierPayable {
	text := func(n int64) string { return strconv.FormatInt(n, 10) }
	return app.SupplierPayable{ID: r.PayableID, SupplierID: r.SupplierID, SupplierName: r.SupplierName, Document: r.DocumentNumber, DueOn: r.DueOn, Overdue: r.Overdue,
		State: app.StateOfPayable(r.OwedCentavos, r.PaidCentavos, r.Cancelled), Revision: r.Revision, Expenses: r.Expenses,
		Owed: text(r.OwedCentavos), Paid: text(r.PaidCentavos), Remaining: text(max(0, r.OwedCentavos-r.PaidCentavos)), SupplierOpen: r.SupplierOpenCentavos}
}

func payableFilterValid(filter app.PayableFilter) bool {
	return filter.Limit >= 1 && filter.Limit <= 100 && (filter.AfterID == "" || audit.ValidID(filter.AfterID)) && (filter.SupplierID == "" || audit.ValidID(filter.SupplierID))
}

func (s ReimbursementStore) ListPayables(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, filter app.PayableFilter) (app.PayablePage, error) {
	if !payableFilterValid(filter) {
		return app.PayablePage{}, review.ErrInvalid
	}
	org := scope.OrgID().String()
	var page app.PayablePage
	err := s.transaction(ctx, scope, actor, member, app.ReimbursementRead, func(_ pgx.Tx, queries *q.Queries) error {
		rows, err := queries.ListPayables(ctx, q.ListPayablesParams{OrgID: org, History: filter.History, SupplierID: filter.SupplierID, AfterID: filter.AfterID, RowLimit: int32(filter.Limit + 1)})
		if err != nil {
			return err
		}
		open, err := queries.OpenPayables(ctx, q.OpenPayablesParams{OrgID: org, SupplierID: filter.SupplierID})
		if err != nil {
			return err
		}
		page = app.PayablePage{Items: make([]app.SupplierPayable, 0, min(len(rows), filter.Limit)), OpenRecords: open.Records, OpenCentavos: open.Centavos,
			OverdueRecords: open.OverdueRecords, OverdueCentavos: open.OverdueCentavos}
		for i, r := range rows {
			if i == filter.Limit {
				page.NextID = page.Items[i-1].ID
				break
			}
			page.Items = append(page.Items, supplierPayable(r))
		}
		return nil
	})
	if err != nil {
		return app.PayablePage{}, err
	}
	return page, nil
}

func (s ReimbursementStore) ListPayableExpenses(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, filter app.PayableFilter) (app.PayableExpensePage, error) {
	if !payableFilterValid(filter) {
		return app.PayableExpensePage{}, review.ErrInvalid
	}
	var page app.PayableExpensePage
	err := s.transaction(ctx, scope, actor, member, app.ReimbursementRead, func(_ pgx.Tx, queries *q.Queries) error {
		rows, err := queries.ListPayableExpenses(ctx, q.ListPayableExpensesParams{OrgID: scope.OrgID().String(), OnAccount: filter.OnAccount, SupplierID: filter.SupplierID, AfterID: filter.AfterID, RowLimit: int32(filter.Limit + 1)})
		if err != nil {
			return err
		}
		page.Items = make([]app.PayableExpense, 0, min(len(rows), filter.Limit))
		for i, r := range rows {
			if i == filter.Limit {
				page.NextID = page.Items[i-1].ExpenseID
				break
			}
			page.Items = append(page.Items, app.PayableExpense{ExpenseID: r.ExpenseID, Source: r.OriginKind, Category: r.Category, AssetID: r.AssetID, ReportingDay: r.ReportingDay,
				Amount: strconv.FormatInt(r.CostCentavos, 10), PaymentMethod: r.PaymentMethod, SupplierID: r.SupplierID, SupplierName: r.SupplierName})
		}
		return nil
	})
	if err != nil {
		return app.PayableExpensePage{}, err
	}
	return page, nil
}

func payableEntries(ctx context.Context, queries *q.Queries, org, id string) ([]app.PayableEntry, error) {
	stored, err := queries.PayableEntries(ctx, q.PayableEntriesParams{OrgID: org, PayableID: id})
	if err != nil {
		return nil, err
	}
	entries := make([]app.PayableEntry, 0, len(stored))
	for _, e := range stored {
		if !e.RecordedAt.Valid || e.RecordedAt.InfinityModifier != pgtype.Finite {
			return nil, app.ErrUnavailable
		}
		entry := app.PayableEntry{ID: e.ID, Kind: app.PayableKind(e.Kind), PaidOn: e.PaidOn, Method: e.Method, Note: e.Note, ReversedID: e.ReversedID, RecordedAt: orgtime.FormatInstant(e.RecordedAt.Time)}
		if e.AmountCentavos != 0 {
			entry.Amount = strconv.FormatInt(e.AmountCentavos, 10)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func readPayable(ctx context.Context, queries *q.Queries, org, id string) (q.ReadPayableRow, []app.PayableEntry, error) {
	row, err := queries.ReadPayable(ctx, q.ReadPayableParams{OrgID: org, PayableID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, nil, app.ErrNotFound
	}
	if err != nil {
		return row, nil, err
	}
	entries, err := payableEntries(ctx, queries, org, id)
	return row, entries, err
}

func (s ReimbursementStore) ReadPayable(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id string) (app.PayableView, error) {
	if !audit.ValidID(id) {
		return app.PayableView{}, app.ErrNotFound
	}
	var view app.PayableView
	err := s.transaction(ctx, scope, actor, member, app.ReimbursementRead, func(_ pgx.Tx, queries *q.Queries) error {
		org := scope.OrgID().String()
		row, entries, err := readPayable(ctx, queries, org, id)
		if err != nil {
			return err
		}
		lines, err := queries.PayableLines(ctx, q.PayableLinesParams{OrgID: org, PayableID: id})
		if err != nil {
			return err
		}
		view = app.PayableView{Entries: entries, Lines: make([]app.PayableExpense, 0, len(lines)), SupplierPayable: supplierPayable(q.ListPayablesRow{PayableID: row.PayableID, SupplierID: row.SupplierID,
			SupplierName: row.SupplierName, DocumentNumber: row.DocumentNumber, DueOn: row.DueOn, Overdue: row.Overdue, Expenses: row.Expenses, OwedCentavos: row.OwedCentavos, PaidCentavos: row.PaidCentavos,
			Cancelled: row.Cancelled, SupplierOpenCentavos: row.SupplierOpenCentavos, Revision: row.Revision})}
		for _, l := range lines {
			view.Lines = append(view.Lines, app.PayableExpense{ExpenseID: l.ExpenseID, Source: l.OriginKind, Category: l.Category, AssetID: l.AssetID, ReportingDay: l.ReportingDay,
				Amount: strconv.FormatInt(l.CostCentavos, 10), PaymentMethod: l.PaymentMethod, LinkedSupplier: l.LinkedSupplier})
		}
		return nil
	})
	if err != nil {
		return app.PayableView{}, err
	}
	return view, nil
}

func payableIDs(id, operation string, in app.PayableInput) error {
	switch {
	case !audit.ValidID(id):
		return app.ErrNotFound
	case !audit.ValidID(operation), len(in.ExpenseIDs) > app.MaxPayableExpenses, in.Kind == app.PayableReversal && !audit.ValidID(in.ReversedID),
		in.Kind == app.PayableRecorded && (!audit.ValidID(in.SupplierID) || slices.ContainsFunc(in.ExpenseIDs, func(expense string) bool { return !audit.ValidID(expense) })):
		return review.ErrInvalid
	}
	return nil
}

// payableFacts reads what a command is judged by. The authority check holds the
// organization, so nothing in it can change until the commit.
func payableFacts(ctx context.Context, queries *q.Queries, org, id string, in app.PayableInput) (app.PayableFacts, error) {
	if in.Kind == app.PayableRecorded {
		found, err := queries.PayableSources(ctx, q.PayableSourcesParams{OrgID: org, SupplierID: in.SupplierID, Expenses: in.ExpenseIDs})
		return app.PayableFacts{Supplier: found.Supplier, Found: found.Found, Taken: found.Taken, Sum: found.Centavos}, err
	}
	row, entries, err := readPayable(ctx, queries, org, id)
	return app.PayableFacts{Owed: row.OwedCentavos, Paid: row.PaidCentavos, Revision: row.Revision, Cancelled: row.Cancelled, FirstDay: row.FirstDay, Today: row.Today, Entries: entries}, err
}

func payableEntry(org, id, operation, member string, in app.PayableInput, revision, amount int64) q.InsertPayableEntryParams {
	entry := q.InsertPayableEntryParams{OrgID: org, PayableID: id, EntrySequence: revision + 1, ID: operation, Kind: string(in.Kind), Note: in.Note, Member: member}
	switch in.Kind {
	case app.PayableRecorded:
		entry.SupplierID, entry.DueOn = in.SupplierID, in.DueOn
		entry.DocumentNumber = pgtype.Text{String: in.Document, Valid: true}
		entry.LineCount = pgtype.Int2{Int16: int16(len(in.ExpenseIDs)), Valid: true}
	case app.PayablePayment:
		entry.AmountCentavos, entry.PaidOn, entry.Method = pgtype.Int8{Int64: amount, Valid: true}, in.PaidOn, in.Method
	case app.PayableReversal:
		// The store copies the amount, the day and the means from the payment.
		entry.ReversedID = in.ReversedID
	}
	return entry
}

// RecordPayable appends one entry once per operation and returns the revision it
// produced. A new payable is stored with all of its expenses.
func (s ReimbursementStore) RecordPayable(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id, operation string, in app.PayableInput) (int64, bool, error) {
	if in.Kind == app.PayableRecorded {
		id = operation
	}
	if err := payableIDs(id, operation, in); err != nil {
		return 0, false, err
	}
	org := scope.OrgID().String()
	data, err := json.Marshal([]any{1, org, id, member, in})
	if err != nil {
		return 0, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(data)
	record := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: payableAction(in.Kind), TargetType: payableTarget, TargetID: id, RequestHash: hex.EncodeToString(hash[:])}
	var revision int64
	var replayed bool
	err = s.transaction(ctx, scope, actor, member, app.ReimbursementWrite, func(tx pgx.Tx, queries *q.Queries) error {
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, record, func(ctx context.Context, _ pgx.Tx) error {
			facts, err := payableFacts(ctx, queries, org, id, in)
			if err != nil {
				return err
			}
			amount, err := facts.Admit(in)
			if err != nil {
				return err
			}
			if err := queries.InsertPayableEntry(ctx, payableEntry(org, id, operation, member, in, facts.Revision, amount)); err != nil || in.Kind != app.PayableRecorded {
				return err
			}
			return queries.InsertPayableLines(ctx, q.InsertPayableLinesParams{OrgID: org, PayableID: id, Expenses: in.ExpenseIDs})
		})
		if err != nil {
			return err
		}
		revision, err = queries.PayableEntryRevision(ctx, q.PayableEntryRevisionParams{OrgID: org, PayableID: id, ID: operation})
		return err
	})
	if err != nil {
		return 0, false, err
	}
	return revision, replayed, nil
}
