package application

import (
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"testing"
)

// B-BR-FIS-275..277. The operator supplies a quantity, never a value.
func TestQuantityReturnInput(t *testing.T) {
	var one, zero int64 = 1, 0
	for _, kind := range []string{"CUSTOMER_RETURN", "SUPPLIER_RETURN"} {
		in := Input{CorrectsID: "7b0e2a54-0000-4000-8000-000000000275", Quantity: &one, ExpectedRevision: &one}
		in.Kind = ledger.Kind(kind)
		if !in.Valid() {
			t.Fatalf("valid %s refused", kind)
		}
		for _, change := range []func(*Input){
			func(i *Input) { i.OriginalID = i.CorrectsID }, func(i *Input) { i.CorrectsID = "" }, func(i *Input) { i.Quantity = nil },
			func(i *Input) { i.Quantity = &zero }, func(i *Input) { i.ExpectedRevision = &zero }, func(i *Input) { i.Amount = &one },
			func(i *Input) { i.ValueDelta = &one }, func(i *Input) { i.SKU = "SOME" }, func(i *Input) { i.AcquiredQuantity = &one },
			func(i *Input) { i.Unit = "UN" }, func(i *Input) { i.ExpenseCategory = "RENT" }, func(i *Input) { i.DestinationID = i.CorrectsID },
		} {
			other := in
			change(&other)
			if other.Valid() {
				t.Errorf("accepted %+v", other)
			}
		}
	}
}
