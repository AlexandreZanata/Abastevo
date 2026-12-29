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
		data[i] = row{Unit: "KG", Kind: "PURCHASE", SequenceNo: n, QuantityBefore: n - 1, ValueBefore: n - 1, QuantityAfter: n, ValueAfter: n,
			RecordedAt: pgtype.Timestamptz{Time: time.Unix(n, 0), Valid: true}}
	}
	page, err := stockWindow(q, 51, data)
	if err != nil || page.OpeningQuantity != 1 || page.ClosingValue != 51 || page.Next != 1 || !page.More || len(page.Movements) != 50 {
		t.Fatal("valid window rejected")
	}
	for name, mutate := range map[string]func([]row){
		"unit":     func(r []row) { r[4].Unit = "L" },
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
