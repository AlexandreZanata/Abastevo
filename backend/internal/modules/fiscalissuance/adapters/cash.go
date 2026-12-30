package adapters

import (
	"context"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/cash"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	cashPageSize      = 50
	afterLastRevision = int64(1 << 53)
	zeroUUID          = "00000000-0000-0000-0000-000000000000"
)

func cashSnapshot(ctx context.Context, q *db.Queries, org string, pos app.CashPosition) (app.CashPosition, error) {
	if !pos.AsOf.IsZero() {
		return pos, nil
	}
	mark, err := q.FiscalWatermark(ctx, org)
	if err != nil || !mark.LastPost.Valid {
		return pos, app.ErrUnavailable
	}
	pos.AsOf = mark.LastPost.Time.UTC()
	pos.Before = pos.AsOf.Add(time.Microsecond)
	pos.ID = zeroUUID
	pos.Revision = afterLastRevision
	return pos, nil
}

func cashAt(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func cashAccount(row db.FiscalCashAccountsRow) cash.Account {
	return cash.Account{ActiveWriteOffs: row.ActiveWriteOffs, Kind: row.Kind, Face: row.Face, Paid: row.Paid, Revision: row.Revision, Unmatched: row.Unmatched, Corrected: row.Corrected,
		Adjustments: row.Adjustments, Current: row.CurrentFace, CustomerReturns: row.CustomerReturns}
}

func cashItem(row db.FiscalCashAccountsRow) (app.CashItem, error) {
	state, err := cashAccount(row).Position()
	if err != nil {
		return app.CashItem{}, err
	}
	return app.CashItem{OccurredOn: row.OccurredOn, EntryID: row.EntryID, Kind: row.Kind, SKU: row.Sku, At: row.RecordedAt.Time.UTC(),
		Face: row.Face, Due: state.Due, Paid: row.Paid, Balance: state.Balance, Direction: state.Direction,
		State: state.State, Revision: row.Revision, Unmatched: row.Unmatched, Returned: row.CustomerReturns}, nil
}

func (s Store) CashRead(ctx context.Context, p app.Principal, in app.CashQuery, pos app.CashPosition) (app.CashOverview, error) {
	start, err := time.Parse("2006-01", in.Month)
	if err != nil || !app.ValidEstablishment(in.EstablishmentID, true) || start.Year() < 2000 || start.Year() > 2099 {
		return app.CashOverview{}, app.ErrInvalid
	}
	out := app.CashOverview{Month: in.Month, Items: []app.CashItem{}}
	org := p.Scope.OrgID().String()
	err = s.journal(ctx, p, app.CashPolicy(false), func(tx pgx.Tx, dir site.Directory) error {
		q := db.New(tx)
		of, e := choose(dir, in.EstablishmentID)
		if e != nil {
			return e
		}
		snapshot, e := cashSnapshot(ctx, q, org, pos)
		if e != nil {
			return e
		}
		at := cashAt(snapshot.AsOf)
		day := pgtype.Date{Time: start, Valid: true}
		rows, e := q.FiscalCashAccounts(ctx, db.FiscalCashAccountsParams{OrgID: org, Every: of.every, EstablishmentID: of.key, AsOf: at, MonthStart: day, BeforeAt: cashAt(snapshot.Before), BeforeID: snapshot.ID, Continuation: !pos.AsOf.IsZero()})
		if e != nil {
			return e
		}
		if pos.AsOf.IsZero() {
			flow, e := q.FiscalCashFlows(ctx, db.FiscalCashFlowsParams{OrgID: org, Every: of.every, EstablishmentID: of.key, AsOf: at, MonthStart: day})
			if e != nil {
				return e
			}
			snapshot.Totals = app.CashTotals{Inflow: flow.Inflow, Outflow: flow.Outflow, Net: flow.Net, Receivable: "0", Payable: "0"}
			if flow.HasComponents {
				snapshot.Totals.FinancialIncome = flow.FinancialIncome
				snapshot.Totals.FinancialExpense = flow.FinancialExpense
			}
			opened, e := q.FiscalCashBalances(ctx, db.FiscalCashBalancesParams{OrgID: org, Every: of.every, EstablishmentID: of.key, AsOf: at, MonthStart: day})
			if e != nil {
				return e
			}
			if of.every {
				out.Balances = &app.CashBalances{Items: []app.EstablishmentBalance{}, Total: "0"}
			}
			for _, row := range opened {
				one := app.CashBalance{EntryID: row.EntryID, Day: row.OpeningDay, Opening: row.Opening, Closing: row.Closing}
				if of.every {
					out.Balances.Total = row.Total
					out.Balances.Items = append(out.Balances.Items, app.EstablishmentBalance{EstablishmentID: dir.Identity(row.EstablishmentID), CashBalance: one})
				} else {
					snapshot.Totals.Balance = &one
				}
			}
			if len(rows) > 0 {
				snapshot.Totals.Receivable, snapshot.Totals.Payable, snapshot.Totals.Unmatched = rows[0].Receivable, rows[0].Payable, rows[0].AllUnmatched
			}
		}
		out.CashTotals = snapshot.Totals
		for _, row := range rows[:min(len(rows), cashPageSize)] {
			item, err := cashItem(row)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, item)
		}
		if len(rows) > cashPageSize {
			last := rows[cashPageSize-1]
			snapshot.Before, snapshot.ID = last.RecordedAt.Time.UTC(), last.EntryID
			out.More, out.Next = true, snapshot
		}
		return nil
	})
	if err != nil {
		return app.CashOverview{}, err
	}
	return out, nil
}

// The same query resolves single entries for commit and history. A
// correction can reduce an obligation to zero without removing the source.
// An account of an establishment outside the reach of the caller is missing.
func cashSource(ctx context.Context, q *db.Queries, dir site.Directory, org, entryID string, asOf time.Time) (db.FiscalCashAccountsRow, error) {
	rows, err := q.FiscalCashAccounts(ctx, db.FiscalCashAccountsParams{OrgID: org, EntryIds: []string{entryID}, EstablishmentID: site.Default,
		AsOf: cashAt(asOf), BeforeAt: cashAt(asOf.Add(time.Microsecond)), BeforeID: zeroUUID})
	if err != nil {
		return db.FiscalCashAccountsRow{}, err
	}
	if len(rows) != 1 || dir.Record(rows[0].EstablishmentID, "") != nil {
		return db.FiscalCashAccountsRow{}, app.ErrMissing
	}
	return rows[0], nil
}

func (s Store) CashHistory(ctx context.Context, p app.Principal, entryID string, pos app.CashPosition) (app.CashHistory, error) {
	if !audit.ValidID(entryID) {
		return app.CashHistory{}, app.ErrInvalid
	}
	out := app.CashHistory{Events: []app.CashEvent{}}
	org := p.Scope.OrgID().String()
	err := s.journal(ctx, p, app.CashPolicy(false), func(tx pgx.Tx, dir site.Directory) error {
		q := db.New(tx)
		snapshot, e := cashSnapshot(ctx, q, org, pos)
		if e != nil {
			return e
		}
		source, e := cashSource(ctx, q, dir, org, entryID, snapshot.AsOf)
		if e != nil {
			return e
		}
		out.Item, e = cashItem(source)
		if e != nil {
			return e
		}
		rows, e := q.FiscalCashEvents(ctx, db.FiscalCashEventsParams{OrgID: org, EntryID: entryID, AsOf: cashAt(snapshot.AsOf), BeforeRevision: snapshot.Revision})
		if e != nil {
			return e
		}
		for _, r := range rows[:min(len(rows), cashPageSize)] {
			out.Events = append(out.Events, app.CashEvent{Components: componentView(r.PrincipalCentavos, r.InterestCentavos, r.DiscountCentavos, r.FeeCentavos, r.WriteOffReason), ID: r.OperationID, Kind: r.Kind, OriginalID: r.OriginalID, Method: r.Method,
				Direction: r.Direction, Amount: r.AmountCentavos, At: r.RecordedAt.Time.UTC(), Matched: r.Matched, Reversed: r.Reversed,
				OccurredOn: r.OccurredOn, Transaction: partOf(r.StatementCentavos, r.AmountCentavos)})
		}
		if len(rows) > cashPageSize {
			snapshot.Revision = rows[cashPageSize-1].SourceRevision
			out.More, out.Next = true, snapshot
		}
		return nil
	})
	if err != nil {
		return app.CashHistory{}, err
	}
	return out, nil
}

func (s Store) RecordCash(ctx context.Context, p app.Principal, id string, revision int64, in app.CashInput) (bool, error) {
	if !in.Valid() || revision < 1 || revision >= afterLastRevision {
		return false, app.ErrInvalid
	}
	if in.Kind == "ALLOCATE" || in.Kind == "WRITE_OFF" {
		return s.recordSettlement(ctx, p, id, revision, in)
	}
	org := p.Scope.OrgID().String()
	cmd := cash.Command{Kind: in.Kind, Method: in.Method, Direction: in.Direction, Revision: revision}
	if in.Amount != nil {
		cmd.Amount = *in.Amount
	}
	if in.Transaction != nil {
		cmd.Total = *in.Transaction
	}
	var ref statementReference
	if in.Reference != "" {
		var err error
		ref, err = s.statementDigests(org, in.Reference)
		if err != nil {
			return false, err
		}
		cmd.Digest = ref.current
	}
	// Bind every caller-controlled field to the receipt without passing the
	// raw reference to the audit or database layer.
	binding := []any{in.EntryID, in.OriginalID, cmd.Kind, cmd.Method, cmd.Direction, cmd.Amount, cmd.Revision, cmd.Digest}
	if in.Transaction != nil { // Absent from the first receipts.
		binding = append(binding, cmd.Total)
	}
	if in.OccurredOn != "" {
		binding = append(binding, in.OccurredOn)
	}
	var receipt any = binding
	if in.Reference != "" {
		legacy := append([]any(nil), binding...)
		legacy[7] = ref.legacy
		receipt = statementBinding{current: binding, legacy: legacy}
	}
	return s.changeWithEntries(ctx, p, id, cashAction, receipt, []string{in.EntryID}, func(q *db.Queries, tx pgx.Tx, dir site.Directory) error {
		at, period, err := s.writableDay(ctx, q, tx, p, in.OccurredOn)
		if err != nil {
			return err
		}
		source, err := cashSource(ctx, q, dir, org, in.EntryID, at.Time)
		if err != nil {
			return err
		}
		if err := afterSource(in.OccurredOn, source.SourceDay); err != nil {
			return err
		}
		if in.OriginalID != "" {
			rows, err := q.FiscalCashEvents(ctx, db.FiscalCashEventsParams{OrgID: org, EntryID: in.EntryID, AsOf: at, BeforeRevision: afterLastRevision, EventID: in.OriginalID})
			if err != nil {
				return err
			}
			if len(rows) != 1 {
				return app.ErrMissing
			}
			r := rows[0]
			if err := afterSource(in.OccurredOn, r.MovementDay); err != nil {
				return err
			}
			if cmd.Kind == "MATCH" && ref.legacy == r.ReferenceDigest {
				// MATCH only points to the existing payment, with no digest
				// on the new row. Its own receipt still uses the new binding.
				cmd.Digest = ref.legacy
			}
			cmd.Original = &cash.Event{Components: cash.Components{Principal: r.PrincipalCentavos, Interest: r.InterestCentavos, Discount: r.DiscountCentavos, Fee: r.FeeCentavos, Reason: r.WriteOffReason}, Kind: r.Kind, Method: r.Method, Amount: r.AmountCentavos, Total: r.StatementCentavos, Direction: r.Direction, Digest: r.ReferenceDigest, Matched: r.Matched, Reversed: r.Reversed}
		}
		event, err := cash.Apply(cashAccount(source), cmd)
		if err != nil {
			return err
		}
		whole := event.Whole()
		if event.Digest == "" {
			whole = 0 // A follow-up points to its payment instead.
		}
		use, allocated, err := allocate(ctx, q, org, event, ref)
		if err != nil {
			return err
		}
		return q.FiscalCashRecord(ctx, db.FiscalCashRecordParams{OrgID: org, EntryID: in.EntryID, OperationID: id, Member: p.Member,
			OccurredOn: in.OccurredOn, StatementCentavos: whole, AllocatedCentavos: allocated, ReferenceUse: use,
			PrincipalCentavos: event.Components.Principal, InterestCentavos: event.Components.Interest, DiscountCentavos: event.Components.Discount, FeeCentavos: event.Components.Fee, WriteOffReason: event.Components.Reason,
			SourceRevision: revision, Kind: event.Kind, OriginalID: in.OriginalID, AmountCentavos: event.Amount,
			Direction: event.Direction, Method: event.Method, ReferenceDigest: event.Digest, RecordedAt: at, ReportingDay: period.Day, ReportingZone: period.Zone})
	})
}

// allocate numbers each use of a bank reference. The unique number and the
// stored running sum also stop a writer that skipped the organization lock.
func allocate(ctx context.Context, q *db.Queries, org string, e cash.Event, ref statementReference) (use, allocated int64, err error) {
	if e.Digest == "" {
		return 1, 0, nil
	}
	if e.Digest != ref.current || ref.legacy == "" {
		return 0, 0, app.ErrUnavailable
	}
	r, err := q.FiscalCashTransfer(ctx, db.FiscalCashTransferParams{OrgID: org, ReferenceDigests: []string{ref.current, ref.legacy}})
	if err != nil {
		return 0, 0, err
	}
	if r.Variants > 1 {
		return 0, 0, app.ErrUnavailable
	}
	allocated, err = cash.Transfer{Total: r.Total, Allocated: r.Allocated, Direction: r.Direction, Method: r.Method}.Allocate(e)
	return r.Uses + 1, allocated, err
}

func partOf(total, amount int64) int64 {
	if total > amount {
		return total
	}
	return 0
}

// OpenPayablesTx provides only an aggregate for the existing authorized
// organization lifecycle report. It shares the caller's scoped transaction.
func (Store) OpenPayablesTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope) (int64, error) {
	if err := database.ValidateOrgTx(ctx, tx, scope); err != nil {
		return 0, err
	}
	return db.New(tx).FiscalOpenPayables(ctx, scope.OrgID().String())
}
