package plan

import (
	"errors"
	"math"
	"testing"
)

func TestWorkOrderReconciliationRejectsOverflow(t *testing.T) {
	maximum := int64(math.MaxInt64)
	line := WorkOrderLine{Kind: LinePart, QuantityMilli: 1000, UnitPriceMilli: 1000}
	for _, check := range []struct {
		name     string
		lines    []WorkOrderLine
		approved int64
		discount int64
	}{
		{"part price", []WorkOrderLine{{Kind: LinePart, QuantityMilli: maximum, UnitPriceMilli: 2}}, 0, 0},
		{"part subtotal", []WorkOrderLine{line, {Kind: LinePart, QuantityMilli: 1, InvoicedCents: &maximum}}, 0, 0},
		{"order total", []WorkOrderLine{line, {Kind: LineService, QuantityMilli: 1, InvoicedCents: &maximum}}, 0, 0},
		{"overrun ceiling", []WorkOrderLine{line}, maximum, 0},
		{"discount and payment", []WorkOrderLine{line}, 0, maximum},
	} {
		t.Run(check.name, func(t *testing.T) {
			if got, err := EvaluateWorkOrder(check.lines, check.approved, 10, check.discount, 100); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("expected an invalid input, got %+v / %v", got, err)
			}
		})
	}
}

func TestStockLineKeepsTheExactValuation(t *testing.T) {
	cost := int64(104)
	line := WorkOrderLine{Kind: LinePart, QuantityMilli: 100000, UnitPriceMilli: 10, InvoicedCents: &cost, IssuedStock: true}
	got, err := EvaluateWorkOrder([]WorkOrderLine{line}, 104, 0, 0, 104)
	if err != nil || got.ArithmeticMismatch || got.SumCentavos != 104 {
		t.Fatal("a rounded display price must not replace the stock cost", got, err)
	}
	line.IssuedStock = false
	if got, err = EvaluateWorkOrder([]WorkOrderLine{line}, 104, 0, 0, 104); err != nil || !got.ArithmeticMismatch {
		t.Fatal("invoice price discrepancies must remain visible", got, err)
	}
}
