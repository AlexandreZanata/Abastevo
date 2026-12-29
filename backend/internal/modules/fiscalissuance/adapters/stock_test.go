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
