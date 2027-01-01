package http

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

// The model is contracts/lean/Abastevo/Rules/Emp5Stock.lean: a number that the
// request does not bring is not zero (BR-STOCK-002). The case is the body itself.
func TestLeanEmp5StockBasis(t *testing.T) {
	type out struct{ Amount, Measured int64 }
	leancontract.Replay(t, "emp5/stock-basis", func(body json.RawMessage) *out {
		var request movementRecordRequest
		if err := json.Unmarshal(body, &request); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		amount, measured, err := request.basis()
		if err != nil {
			if !errors.Is(err, orgapi.ValidationFailed) || amount != 0 || measured != 0 {
				t.Errorf("%s: %d, %d with %v", body, amount, measured, err)
			}
			return nil
		}
		return &out{amount, measured}
	})
}
