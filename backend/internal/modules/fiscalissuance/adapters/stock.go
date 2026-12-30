package adapters

import (
	"context"
	"errors"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/jackc/pgx/v5"
)

// StockRead reuses the indexed journal head used to price the next write.
// A depleted SKU keeps its unit and revision, including after corrections.
func (s Store) StockRead(ctx context.Context, p app.Principal, q app.StockLookup) (app.Item, error) {
	if !q.Valid() {
		return app.Item{}, app.ErrInvalid
	}
	var item app.Item
	err := s.located(ctx, p, app.Policy(false), func(tx pgx.Tx, dir site.Directory) error {
		place, err := dir.Select(q.EstablishmentID)
		if err != nil {
			return err
		}
		row, err := db.New(tx).FiscalBalance(ctx, db.FiscalBalanceParams{EstablishmentID: place, OrgID: p.Scope.OrgID().String(), Sku: q.SKU})
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrMissing
		}
		if err != nil {
			return err
		}
		item = app.Item{SKU: q.SKU, Unit: row.Unit, Quantity: row.QuantityAfter, Value: row.ValueAfter, Revision: row.SequenceNo}
		return nil
	})
	if err != nil {
		return app.Item{}, err
	}
	return item, nil
}

// StockHistory reads one immutable window of a single merchandise stream.
// The signed machine path reuses the caller's authorization and transaction.
func (s Store) StockHistory(ctx context.Context, p app.Principal, q app.StockQuery) (app.StockHistory, error) {
	var out app.StockHistory
	if !q.Valid() {
		return out, app.ErrInvalid
	}
	newest := q.From
	if newest == 0 {
		newest = q.Revision
	}
	err := s.journal(ctx, p, app.Policy(false), func(tx pgx.Tx, dir site.Directory) error {
		place, err := dir.Select(q.EstablishmentID)
		if err != nil {
			return err
		}
		rows, err := db.New(tx).FiscalStockWindow(ctx, db.FiscalStockWindowParams{
			OrgID: p.Scope.OrgID().String(), EstablishmentID: place, Sku: q.SKU, Revision: q.Revision, Newest: newest, Oldest: max(1, newest-app.StockPageSize),
		})
		if err != nil {
			return err
		}
		if len(rows) == 0 || rows[0].SequenceNo != newest {
			return app.ErrMissing
		}
		out, err = stockWindow(q, newest, rows)
		return err
	})
	if err != nil {
		return app.StockHistory{}, err
	}
	return out, nil
}

func stockWindow(q app.StockQuery, newest int64, rows []db.FiscalStockWindowRow) (app.StockHistory, error) {
	if newest <= 0 || int64(len(rows)) != min(newest, app.StockPageSize+1) {
		return app.StockHistory{}, app.ErrUnavailable
	}
	head, card := rows[0], rows[0].CardUnit
	if !stockUnit(card) || newest == q.Revision && head.Unit != card {
		return app.StockHistory{}, app.ErrUnavailable
	}
	n := min(newest, app.StockPageSize)
	out := app.StockHistory{SKU: q.SKU, Unit: card, Revision: q.Revision, ClosingQuantity: head.QuantityAfter,
		ClosingValue: head.ValueAfter, Movements: make([]app.StockMovement, 0, n), More: newest > n, Next: newest - n}
	for i, r := range rows {
		p := stockPosting(r)
		if r.SequenceNo != newest-int64(i) || !stockUnit(r.Unit) || !r.RecordedAt.Valid || !validStockPosting(r, p) ||
			r.SequenceNo == 1 && p.Before != (ledger.Balance{}) ||
			i > 0 && (rows[i-1].QuantityBefore != r.QuantityAfter || rows[i-1].ValueBefore != r.ValueAfter ||
				rows[i-1].Unit != r.Unit && !unitChange(rows[i-1])) {
			return app.StockHistory{}, app.ErrUnavailable
		}
		if int64(i) == n {
			break
		} // The extra row anchors the next page.
		out.OpeningQuantity, out.OpeningValue = r.QuantityBefore, r.ValueBefore
		unit := ""
		if r.Unit != card {
			unit = r.Unit
		}
		out.Movements = append(out.Movements, app.StockMovement{
			Unit:     unit,
			Revision: r.SequenceNo, ID: r.OperationID, OriginalID: r.OriginalID, CorrectsID: r.CorrectsID, Kind: p.Kind,
			At: r.RecordedAt.Time.UTC(), Day: r.ReportingDay, QuantityAfter: r.QuantityAfter, ValueAfter: r.ValueAfter,
			QuantityDelta: p.QuantityDeltaMilli, ValueDelta: p.ValueDeltaCentavos,
			Revenue: r.Revenue, Cost: r.Cost, Expense: r.Expense, Adjustment: r.Adjustment,
		})
	}
	return out, nil
}

func stockUnit(unit string) bool { return unit == "KG" || unit == "L" || unit == "UN" || unit == "M" }

// The first movement in a new unit is an original one on an empty item.
func unitChange(r db.FiscalStockWindowRow) bool {
	return r.QuantityBefore == 0 && r.ValueBefore == 0 && r.OriginalID == "" && r.CorrectsID == ""
}

func stockPosting(r db.FiscalStockWindowRow) ledger.Posting {
	return withAcquired(ledger.Posting{Kind: ledger.Kind(r.Kind), Before: ledger.Balance{QuantityMilli: r.QuantityBefore, ValueCentavos: r.ValueBefore},
		After: ledger.Balance{QuantityMilli: r.QuantityAfter, ValueCentavos: r.ValueAfter}, QuantityDeltaMilli: r.QuantityAfter - r.QuantityBefore,
		ValueDeltaCentavos: r.ValueAfter - r.ValueBefore, RevenueCentavos: r.Revenue, CostCentavos: r.Cost, ExpenseCentavos: r.Expense, AdjustmentCentavos: r.Adjustment},
		r.CorrectsID, r.AcquiredQuantity, r.AcquiredValue)
}

// For a quantity return, validate the immutable source, the basis in force
// and the previous remainder independently of the recorded stock effects.
func validStockPosting(r db.FiscalStockWindowRow, p ledger.Posting) bool {
	if !p.Kind.QuantityReturn() {
		return (r.OriginalID != "") == (r.SourceKind != "") && p.ValidStockMovement(correctionSource(r))
	}
	if r.CorrectsID == "" || r.OriginalID != "" || r.SourceKind == "" || r.HasBasis && p.Kind != ledger.SupplierReturn {
		return false
	}
	// The source is the unmodified sale or purchase. Only the return
	// itself carries the link and the resulting remainder.
	r.CorrectsID = ""
	source := correctionSource(r)
	base := ledger.Balance{QuantityMilli: source.QuantityDeltaMilli, ValueCentavos: source.ValueDeltaCentavos}
	quantity := -p.QuantityDeltaMilli
	if p.Kind == ledger.CustomerReturn {
		base = ledger.Balance{QuantityMilli: -source.QuantityDeltaMilli, ValueCentavos: source.RevenueCentavos}
		quantity = p.QuantityDeltaMilli
	} else if r.HasBasis {
		base = ledger.Balance{QuantityMilli: r.BasisQuantity, ValueCentavos: r.BasisValue}
	}
	remaining := base
	if r.HasPrior {
		remaining = ledger.Balance{QuantityMilli: r.PriorQuantity, ValueCentavos: r.PriorValue}
	}
	expected, err := ledger.ReturnByQuantity(p.Before, *source, base, remaining, quantity)
	return err == nil && expected == p
}

func correctionSource(r db.FiscalStockWindowRow) *ledger.Posting {
	if r.SourceKind == "" {
		return nil
	}
	p := stockPosting(db.FiscalStockWindowRow{Kind: r.SourceKind, CorrectsID: r.CorrectsID, AcquiredQuantity: r.SourceAcquiredQuantity, AcquiredValue: r.SourceAcquiredValue, QuantityBefore: r.SourceQuantityBefore, QuantityAfter: r.SourceQuantityAfter,
		ValueBefore: r.SourceValueBefore, ValueAfter: r.SourceValueAfter, Revenue: r.SourceRevenue, Cost: r.SourceCost, Expense: r.SourceExpense, Adjustment: r.SourceAdjustment})
	return &p
}
