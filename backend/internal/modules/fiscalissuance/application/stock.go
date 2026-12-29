package application

import (
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
)

const StockPageSize int64 = 50

// StockLookup identifies one exact current position across inventory pages.
type StockLookup struct {
	SKU             string `json:"sku"`
	EstablishmentID string `json:"establishment_id,omitempty"`
}

func (q StockLookup) Valid() bool {
	return code.MatchString(q.SKU) && ValidEstablishment(q.EstablishmentID, false)
}

// StockQuery anchors every page to a revision from an overview or lookup.
// From is server-only, opened from a cursor bound to both inputs.
type StockQuery struct {
	SKU             string
	EstablishmentID string
	Revision, From  int64
}

func (q StockQuery) Valid() bool {
	return code.MatchString(q.SKU) && ValidEstablishment(q.EstablishmentID, false) && q.Revision > 0 && q.Revision < 1<<53 && q.From >= 0 && q.From < q.Revision &&
		(q.From == 0 || (q.Revision-q.From)%StockPageSize == 0)
}

type StockHistory struct {
	SKU             string          `json:"sku"`
	Unit            string          `json:"unit"`
	Revision        int64           `json:"revision"`
	OpeningQuantity int64           `json:"opening_quantity_milli"`
	OpeningValue    int64           `json:"opening_value_centavos"`
	ClosingQuantity int64           `json:"closing_quantity_milli"`
	ClosingValue    int64           `json:"closing_value_centavos"`
	Movements       []StockMovement `json:"movements"`
	More            bool            `json:"more"`
	Cursor          string          `json:"next_cursor"`
	Next            int64           `json:"-"`
}

type StockMovement struct {
	Revision      int64       `json:"revision"`
	Unit          string      `json:"unit,omitempty"` // Only when it differs from the card.
	ID            string      `json:"operation_id"`
	OriginalID    string      `json:"original_id"`
	CorrectsID    string      `json:"corrects_id,omitempty"`
	Kind          ledger.Kind `json:"kind"`
	At            time.Time   `json:"recorded_at"`
	Day           string      `json:"reporting_day"`
	QuantityDelta int64       `json:"quantity_delta_milli"`
	ValueDelta    int64       `json:"value_delta_centavos"`
	QuantityAfter int64       `json:"quantity_after_milli"`
	ValueAfter    int64       `json:"value_after_centavos"`
	Revenue       int64       `json:"revenue_centavos"`
	Cost          int64       `json:"cost_centavos"`
	Expense       int64       `json:"expense_centavos"`
	Adjustment    int64       `json:"adjustment_centavos"`
}
