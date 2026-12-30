package adapters

import (
	"context"
	"errors"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// journalist appends rows of one command at one instant and reporting day.
type journalist struct {
	q      *db.Queries
	org    string
	member string
	at     pgtype.Timestamptz
	period review.PeriodFact
	in     app.Input
}

func (j journalist) head(ctx context.Context, place, sku string) (db.FiscalBalanceRow, error) {
	row, err := j.q.FiscalBalance(ctx, db.FiscalBalanceParams{OrgID: j.org, EstablishmentID: place, Sku: sku})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.FiscalBalanceRow{}, nil
	}
	return row, err
}

func balance(row db.FiscalBalanceRow) ledger.Balance {
	return ledger.Balance{QuantityMilli: row.QuantityAfter, ValueCentavos: row.ValueAfter}
}

// afterCount refuses a fact that an active count or opening of the item in this
// establishment already holds. Posted after it, the same units would enter the
// stock twice (B-BR-FIS-145). The source is the position of the record whose
// units a reversal or a correction changes, or zero.
func (j journalist) afterCount(ctx context.Context, place string, in app.Input, source int64) error {
	dated := in.OccurredOn != "" && (in.Kind == ledger.Purchase || in.Kind == ledger.Sale || in.Kind == ledger.Withdrawal || in.Kind == ledger.Return || in.Kind.QuantityReturn() || in.Kind == ledger.Transfer)
	if !dated && source == 0 {
		return nil
	}
	counted, err := j.q.FiscalCounted(ctx, db.FiscalCountedParams{OrgID: j.org, EstablishmentID: place, Sku: in.SKU})
	if err != nil {
		return err
	}
	if dated {
		return afterSource(in.OccurredOn, counted.Latest)
	}
	if counted.SequenceNo > source {
		return ledger.ErrStale
	}
	return nil
}

func (j journalist) write(ctx context.Context, id, place, transfer string, last db.FiscalBalanceRow, in app.Input, post ledger.Posting) error {
	return j.q.FiscalPost(ctx, db.FiscalPostParams{OrgID: j.org, RecordedAt: j.at, ReportingDay: j.period.Day, ReportingZone: j.period.Zone,
		EstablishmentID: place, TransferID: transfer,
		OperationID: id, Member: j.member, Sku: in.SKU, Unit: in.Unit, SequenceNo: last.SequenceNo + 1,
		CorrectsID: in.CorrectsID, AcquiredQuantity: post.AcquiredAfter.QuantityMilli, AcquiredValue: post.AcquiredAfter.ValueCentavos,
		ExpenseCategory: in.ExpenseCategory, Kind: string(in.Kind), OriginalID: in.OriginalID, QuantityBefore: post.Before.QuantityMilli, ValueBefore: post.Before.ValueCentavos,
		QuantityAfter: post.After.QuantityMilli, ValueAfter: post.After.ValueCentavos, Revenue: post.RevenueCentavos, Cost: post.CostCentavos,
		Expense: post.ExpenseCentavos, Adjustment: post.AdjustmentCentavos, Opening: post.OpeningCentavos, OccurredOn: in.OccurredOn})
}

func (s Store) Post(ctx context.Context, p app.Principal, id string, in app.Input) (bool, error) {
	if !in.Valid() {
		return false, app.ErrInvalid
	}
	return s.change(ctx, p, id, entryAction, in, func(q *db.Queries, tx pgx.Tx, dir site.Directory) error {
		at, period, err := s.writableDay(ctx, q, tx, p, in.OccurredOn)
		if err != nil {
			return err
		}
		j := journalist{q: q, org: p.Scope.OrgID().String(), member: p.Member, at: at, period: period, in: in}
		if in.Kind == app.Commercial {
			err = s.order(ctx, tx, p, dir, j, id)
		} else if in.Kind == ledger.Transfer {
			err = s.transfer(ctx, tx, p, dir, j, id)
		} else {
			err = s.post(ctx, tx, p, dir, j, id)
		}
		if err != nil {
			return err
		}
		if only := dir.Pin(); only != "" {
			return s.setDefault(ctx, q, p, id, only)
		}
		return nil
	})
}

func (s Store) post(ctx context.Context, tx pgx.Tx, p app.Principal, dir site.Directory, j journalist, id string) error {
	q, org, in := j.q, j.org, j.in
	cmd, held := ledger.Command{Kind: in.Kind}, int64(0)
	if in.Quantity != nil {
		cmd.QuantityMilli = *in.Quantity
	}
	if in.Amount != nil {
		cmd.AmountCentavos = *in.Amount
	}
	var sourceRow db.FiscalOriginalRow
	var place string
	var err error
	switch source := in.OriginalID + in.CorrectsID; {
	case source == "":
		if place, err = dir.Select(in.EstablishmentID); err != nil {
			return err
		}
		if in.Opens() {
			if err := dir.Open(place); err != nil {
				return err
			}
		}
	default:
		r, err := original(ctx, q, dir, org, source)
		if err != nil {
			return err
		}
		if err := dir.Record(r.EstablishmentID, in.EstablishmentID); err != nil {
			return err
		}
		if err := afterSource(in.OccurredOn, r.ReportingDay); err != nil {
			return err
		}
		// Noncash principal must never become a refundable bank payment.
		heldOff, err := q.FiscalHasWriteOff(ctx, db.FiscalHasWriteOffParams{OrgID: org, EntryID: source})
		if err != nil {
			return err
		}
		if heldOff {
			return app.ErrConflict
		}
		place = r.EstablishmentID
		in.SKU, in.Unit = r.Sku, r.Unit
		if in.Kind.QuantityReturn() {
			if in.Kind == ledger.CustomerReturn && ledger.Kind(r.Kind) != ledger.Sale || in.Kind == ledger.SupplierReturn && ledger.Kind(r.Kind) != ledger.Purchase {
				return app.ErrInvalid
			}
			sourceRow = r
			break
		}
		if r.Returned || r.InOrder {
			return app.ErrConflict
		}
		if in.Kind == ledger.Correction {
			if ledger.Kind(r.Kind) != ledger.Purchase {
				return app.ErrInvalid
			}
			if !in.Reviewed(r.CurrentQuantity, r.CurrentValue) {
				return ledger.ErrStale
			}
			cmd.QuantityMilli, cmd.AmountCentavos = *in.QuantityDelta, *in.ValueDelta
			if cmd.QuantityMilli != 0 {
				held = r.SequenceNo
			}
			cmd.Acquired = &ledger.Balance{QuantityMilli: r.CurrentQuantity, ValueCentavos: r.CurrentValue}
			break
		}
		if ledger.Kind(r.Kind) == ledger.OpeningCash {
			if err := s.panelCash(ctx, tx, p, place); err != nil {
				return err
			}
		}
		posted := originalPosting(r)
		cmd.Original = &posted
		if r.TransferID != "" && in.Kind == ledger.Reversal {
			return s.undoTransfer(ctx, tx, p, dir, j, id, r.TransferID)
		}
		if in.Kind == ledger.Reversal && posted.Kind == ledger.Purchase {
			// A later sale and return can restore the balance while both
			// remain active. Correct the purchase instead (B-BR-FIS-130).
			moved, err := q.FiscalItemInUse(ctx, db.FiscalItemInUseParams{OrgID: org, EstablishmentID: place, Sku: r.Sku, AfterSequence: r.SequenceNo})
			if err != nil {
				return err
			}
			if moved {
				return ledger.ErrStale
			}
		} else if in.Kind == ledger.Reversal && posted.QuantityDeltaMilli != 0 {
			held = r.SequenceNo
		}
		in.CorrectsID = r.CorrectsID
		if r.CorrectsID != "" || r.ActiveCorrections > 0 {
			cmd.Acquired = &ledger.Balance{QuantityMilli: r.CurrentQuantity, ValueCentavos: r.CurrentValue}
		}
	}
	if in.Kind == ledger.OpeningCash {
		if err := s.panelCash(ctx, tx, p, place); err != nil {
			return err
		}
		if used, err := q.FiscalCashOpened(ctx, db.FiscalCashOpenedParams{OrgID: org, EstablishmentID: place}); err != nil {
			return err
		} else if used {
			return app.ErrOpening
		}
	}
	last, err := j.head(ctx, place, in.SKU)
	if err != nil {
		return err
	}
	if in.ExpectedRevision != nil && last.SequenceNo != *in.ExpectedRevision {
		return ledger.ErrStale
	}
	if err := j.afterCount(ctx, place, in, held); err != nil {
		return err
	}
	if in.Kind == ledger.Count && in.OccurredOn != "" {
		// The quantity is absolute. Before a later movement it would undo it.
		latest, err := q.FiscalLatestDay(ctx, db.FiscalLatestDayParams{OrgID: org, EstablishmentID: place, Sku: in.SKU})
		if err != nil {
			return err
		}
		if err := afterSource(in.OccurredOn, latest); err != nil {
			return err
		}
	}
	if err := j.admitItem(ctx, place, last, in); err != nil {
		return err
	}
	var post ledger.Posting
	if in.Kind.QuantityReturn() {
		post, err = returnPortion(balance(last), sourceRow, cmd.QuantityMilli)
	} else {
		post, err = ledger.Apply(balance(last), cmd)
	}
	if err != nil {
		return err
	}
	return j.write(ctx, id, place, "", last, in, post)
}

// The first return freezes the basis. Later returns use the remaining
// quantity and face without repricing earlier units (B-BR-FIS-275..277).
func returnPortion(before ledger.Balance, r db.FiscalOriginalRow, quantity int64) (ledger.Posting, error) {
	source := originalPosting(r)
	base := ledger.Balance{QuantityMilli: r.BasisQuantity, ValueCentavos: r.BasisValue}
	if source.Kind == ledger.Sale {
		base = ledger.Balance{QuantityMilli: -source.QuantityDeltaMilli, ValueCentavos: source.RevenueCentavos}
	}
	remaining := base
	if r.Returned {
		remaining = ledger.Balance{QuantityMilli: r.CurrentQuantity, ValueCentavos: r.CurrentValue}
	}
	return ledger.ReturnByQuantity(before, source, base, remaining, quantity)
}

// admitItem keeps one unit per item in the company and an opening before any
// other movement of its establishment (B-BR-FIS-135, 141 and 203).
func (j journalist) admitItem(ctx context.Context, place string, last db.FiscalBalanceRow, in app.Input) error {
	if in.SKU == "" {
		return nil
	}
	other, err := j.q.FiscalUnitInUse(ctx, db.FiscalUnitInUseParams{OrgID: j.org, Sku: in.SKU, Unit: in.Unit})
	if err != nil {
		return err
	}
	if other {
		return app.ErrUnit
	}
	if in.Kind != ledger.Opening || last.SequenceNo == 0 {
		return nil
	}
	used, err := j.q.FiscalItemInUse(ctx, db.FiscalItemInUseParams{OrgID: j.org, EstablishmentID: place, Sku: in.SKU})
	if err != nil {
		return err
	}
	if used || balance(last) != (ledger.Balance{}) {
		return app.ErrOpening
	}
	return nil
}

// transfer moves stock between two establishments. The organization lock is
// held, so both pools are read and written as one step (B-BR-FIS-205).
func (s Store) transfer(ctx context.Context, tx pgx.Tx, p app.Principal, dir site.Directory, j journalist, id string) error {
	in := j.in
	from, err := dir.Select(in.EstablishmentID)
	if err != nil {
		return err
	}
	to, err := dir.Select(in.DestinationID)
	if err != nil {
		return err
	}
	if err := dir.Exchange(from, to); err != nil {
		return err
	}
	origin, err := j.head(ctx, from, in.SKU)
	if err != nil {
		return err
	}
	if origin.SequenceNo == 0 {
		return app.ErrMissing
	}
	if origin.SequenceNo != *in.ExpectedRevision {
		return ledger.ErrStale
	}
	in.Unit = origin.Unit
	target, err := j.head(ctx, to, in.SKU)
	if err != nil {
		return err
	}
	if err := j.admitItem(ctx, to, target, in); err != nil {
		return err
	}
	for _, place := range []string{from, to} {
		if err := j.afterCount(ctx, place, in, 0); err != nil {
			return err
		}
	}
	out, arrival, err := ledger.Move(balance(origin), balance(target), *in.Quantity)
	if err != nil {
		return err
	}
	if err := j.write(ctx, id, from, id, origin, in, out); err != nil {
		return err
	}
	return s.child(ctx, tx, p, id, entryAction, "fiscal.entry", []any{"fiscal.transfer.v1", j.org, p.Member, id, to},
		func(q *db.Queries, child string) error {
			j.q = q
			return j.write(ctx, child, to, id, target, in, arrival)
		})
}

// undoTransfer reverses both sides or none. The side the caller named keeps
// the identifier of the operation (B-BR-FIS-206).
func (s Store) undoTransfer(ctx context.Context, tx pgx.Tx, p app.Principal, dir site.Directory, j journalist, id, transfer string) error {
	sides, err := j.q.FiscalTransferSides(ctx, db.FiscalTransferSidesParams{OrgID: j.org, TransferID: transfer})
	if err != nil {
		return err
	}
	if len(sides) != 2 {
		return app.ErrUnavailable
	}
	// Both establishments must be visible before disclosing a later movement.
	for _, side := range sides {
		if dir.Record(side.EstablishmentID, "") != nil {
			return app.ErrMissing
		}
	}
	if sides[0].Moved || sides[1].Moved {
		return ledger.ErrStale
	}
	if sides[1].OperationID == j.in.OriginalID {
		sides[0], sides[1] = sides[1], sides[0]
	}
	for i, side := range sides {
		r, err := original(ctx, j.q, dir, j.org, side.OperationID)
		if err != nil {
			return err
		}
		last, err := j.head(ctx, side.EstablishmentID, r.Sku)
		if err != nil {
			return err
		}
		source := originalPosting(r)
		post, err := ledger.Apply(balance(last), ledger.Command{Kind: ledger.Reversal, Original: &source})
		if err != nil {
			return err
		}
		in := app.Input{Kind: ledger.Reversal, SKU: r.Sku, Unit: r.Unit, OriginalID: side.OperationID, OccurredOn: j.in.OccurredOn}
		if i == 0 {
			err = j.write(ctx, id, side.EstablishmentID, id, last, in, post)
		} else {
			err = s.child(ctx, tx, p, id, entryAction, "fiscal.entry", []any{"fiscal.transfer.undo.v1", j.org, p.Member, id, side.OperationID},
				func(q *db.Queries, child string) error {
					j.q = q
					return j.write(ctx, child, side.EstablishmentID, id, last, in, post)
				})
		}
		if err != nil {
			return err
		}
	}
	return nil
}
