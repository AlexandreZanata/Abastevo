package adapters

import (
	"testing"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestStockWindowIntegrity(t *testing.T) {
	type row = db.FiscalStockWindowRow
	q := app.StockQuery{SKU: "A", Revision: 51}
	data := make([]row, 51)
	for i := range data {
		n := q.Revision - int64(i)
		data[i] = row{Unit: "KG", CardUnit: "KG", Kind: "PURCHASE", SequenceNo: n, QuantityBefore: n - 1, ValueBefore: n - 1, QuantityAfter: n, ValueAfter: n,
			RecordedAt: pgtype.Timestamptz{Time: time.Unix(n, 0), Valid: true}}
	}
	page, err := stockWindow(q, 51, data)
	if err != nil || page.OpeningQuantity != 1 || page.ClosingValue != 51 || page.Next != 1 || !page.More || len(page.Movements) != 50 {
		t.Fatal("valid window rejected")
	}
	for name, mutate := range map[string]func([]row){
		"unit":     func(r []row) { r[4].Unit = "L" },
		"card":     func(r []row) { r[0].CardUnit = "" },
		"head":     func(r []row) { r[0].CardUnit = "L" },
		"sequence": func(r []row) { r[1].SequenceNo = 49 },
		"anchor":   func(r []row) { r[50].ValueAfter = 2 },
		"value":    func(r []row) { r[49].ValueBefore = 0 },
		"source":   func(r []row) { r[1].OriginalID = "missing" },
		"kind":     func(r []row) { r[0].Kind = "SERVICE" },
		"clock":    func(r []row) { r[9].RecordedAt.Valid = false },
		"opening":  func(r []row) { r[50].ValueBefore = 10; r[50].QuantityBefore = 5 },
	} {
		altered := append([]row(nil), data...)
		mutate(altered)
		if got, err := stockWindow(q, 51, altered); err != app.ErrUnavailable || len(got.Movements) != 0 {
			t.Error(name)
		}
	}
	if _, err := stockWindow(q, 51, data[:50]); err != app.ErrUnavailable {
		t.Error("missing anchor")
	}
}

// B-BR-FIS-135. An undone purchase in another unit stays on the card.
func TestStockWindowUnitChange(t *testing.T) {
	type row = db.FiscalStockWindowRow
	at := func(n int64) pgtype.Timestamptz { return pgtype.Timestamptz{Time: time.Unix(n, 0), Valid: true} }
	data := []row{
		{CardUnit: "KG", Unit: "KG", Kind: "PURCHASE", SequenceNo: 3, QuantityAfter: 5, ValueAfter: 7, RecordedAt: at(3)},
		{CardUnit: "KG", Unit: "UN", Kind: "REVERSAL", SequenceNo: 2, QuantityBefore: 5, ValueBefore: 7, OriginalID: "first",
			SourceKind: "PURCHASE", SourceQuantityAfter: 5, SourceValueAfter: 7, RecordedAt: at(2)},
		{CardUnit: "KG", Unit: "UN", Kind: "PURCHASE", SequenceNo: 1, QuantityAfter: 5, ValueAfter: 7, RecordedAt: at(1)},
	}
	page, err := stockWindow(app.StockQuery{SKU: "A", Revision: 3}, 3, data)
	if err != nil || page.Unit != "KG" || page.Movements[0].Unit != "" || page.Movements[1].Unit != "UN" || page.Movements[2].Unit != "UN" {
		t.Fatal("unit change rejected", page, err)
	}
	for name, mutate := range map[string]func([]row){
		"after a balance": func(r []row) {
			r[0].QuantityBefore, r[0].ValueBefore, r[0].QuantityAfter, r[0].ValueAfter = 5, 7, 10, 14
			r[1] = row{CardUnit: "KG", Unit: "UN", Kind: "COUNT", SequenceNo: 2, QuantityBefore: 5, ValueBefore: 7, QuantityAfter: 5, ValueAfter: 7, RecordedAt: at(2)}
		},
		"on a reversal": func(r []row) { r[1].Unit = "L"; r[2].Unit = "UN" },
		"unknown":       func(r []row) { r[2].Unit = "" },
	} {
		altered := append([]row(nil), data...)
		mutate(altered)
		if _, err := stockWindow(app.StockQuery{SKU: "A", Revision: 3}, 3, altered); err != app.ErrUnavailable {
			t.Error(name)
		}
	}
}

// B-BR-FIS-275. A quantity return names a sale via corrects_id. Revenue,
// cost and the remaining face must all match the secured journal row.
func TestStockWindowCustomerReturn(t *testing.T) {
	type row = db.FiscalStockWindowRow
	at := func(n int64) pgtype.Timestamptz { return pgtype.Timestamptz{Time: time.Unix(n, 0), Valid: true} }
	data := []row{
		{CardUnit: "UN", Unit: "UN", Kind: "CUSTOMER_RETURN", SequenceNo: 3, CorrectsID: "sale", RecordedAt: at(3),
			QuantityAfter: 1, ValueAfter: 14, Revenue: -33, Cost: -14, AcquiredQuantity: 2, AcquiredValue: 67,
			SourceKind: "SALE", SourceQuantityBefore: 3, SourceValueBefore: 41, SourceRevenue: 100, SourceCost: 41},
		{CardUnit: "UN", Unit: "UN", Kind: "SALE", OperationID: "sale", SequenceNo: 2, QuantityBefore: 3, ValueBefore: 41, Revenue: 100, Cost: 41, RecordedAt: at(2)},
		{CardUnit: "UN", Unit: "UN", Kind: "PURCHASE", SequenceNo: 1, QuantityAfter: 3, ValueAfter: 41, RecordedAt: at(1)},
	}
	q := app.StockQuery{SKU: "A", Revision: 3}
	page, err := stockWindow(q, 3, data)
	if err != nil || page.Movements[0].CorrectsID != "sale" || page.Movements[0].OriginalID != "" {
		t.Fatal("customer return rejected", page, err)
	}
	for name, mutate := range map[string]func(*row){
		"cost":       func(r *row) { r.Cost-- },
		"face":       func(r *row) { r.Revenue++ },
		"source":     func(r *row) { r.SourceKind = "" },
		"remaining":  func(r *row) { r.AcquiredValue-- },
		"wrong link": func(r *row) { r.OriginalID, r.CorrectsID = r.CorrectsID, "" },
		"both links": func(r *row) { r.OriginalID = r.CorrectsID },
	} {
		altered := append([]row(nil), data...)
		mutate(&altered[0])
		if got, err := stockWindow(q, 3, altered); err != app.ErrUnavailable || len(got.Movements) != 0 {
			t.Error(name)
		}
	}
}

// B-BR-FIS-276 and 277. A purchase of three for 137 was corrected to two
// for 100. Two more units at 140 bring the average cost to 60 per unit.
func TestStockWindowSupplierReturn(t *testing.T) {
	type row = db.FiscalStockWindowRow
	data := []row{
		{Kind: "SUPPLIER_RETURN", CorrectsID: "buy", QuantityBefore: 3, ValueBefore: 180, QuantityAfter: 2, ValueAfter: 120, Adjustment: -10,
			SourceKind: "PURCHASE", SourceQuantityAfter: 3, SourceValueAfter: 137, HasBasis: true, BasisQuantity: 2, BasisValue: 100,
			HasPrior: true, PriorQuantity: 1, PriorValue: 50},
		{Kind: "SUPPLIER_RETURN", CorrectsID: "buy", QuantityBefore: 4, ValueBefore: 240, QuantityAfter: 3, ValueAfter: 180, Adjustment: -10,
			SourceKind: "PURCHASE", SourceQuantityAfter: 3, SourceValueAfter: 137, HasBasis: true, BasisQuantity: 2, BasisValue: 100,
			AcquiredQuantity: 1, AcquiredValue: 50},
		{Kind: "PURCHASE", QuantityBefore: 2, ValueBefore: 100, QuantityAfter: 4, ValueAfter: 240},
		{Kind: "CORRECTION", CorrectsID: "buy", QuantityBefore: 3, ValueBefore: 137, QuantityAfter: 2, ValueAfter: 100, AcquiredQuantity: 2, AcquiredValue: 100},
		{Kind: "PURCHASE", OperationID: "buy", QuantityAfter: 3, ValueAfter: 137},
	}
	for i := range data {
		r := &data[i]
		r.CardUnit, r.Unit, r.SequenceNo = "UN", "UN", int64(len(data)-i)
		r.RecordedAt = pgtype.Timestamptz{Time: time.Unix(r.SequenceNo, 0), Valid: true}
	}
	q := app.StockQuery{SKU: "A", Revision: 5}
	page, err := stockWindow(q, 5, data)
	if err != nil || page.ClosingQuantity != 2 || page.ClosingValue != 120 || page.Movements[0].Adjustment != -10 {
		t.Fatal("corrected supplier return rejected", page, err)
	}
	for name, mutate := range map[string]func(*row){
		"missing correction":     func(r *row) { r.HasBasis = false },
		"wrong basis":            func(r *row) { r.BasisValue += 2 },
		"missing earlier return": func(r *row) { r.HasPrior = false },
		"earlier return changed": func(r *row) { r.PriorValue-- },
		"wrong variance":         func(r *row) { r.Adjustment++ },
		"wrong direction":        func(r *row) { r.Kind = "CUSTOMER_RETURN" },
		"double counting":        func(r *row) { r.Cost = 60 },
	} {
		altered := append([]row(nil), data...)
		mutate(&altered[0])
		if got, err := stockWindow(q, 5, altered); err != app.ErrUnavailable || len(got.Movements) != 0 {
			t.Error(name)
		}
	}
}
