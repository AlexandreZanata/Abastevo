package application

import (
	"strings"
	"testing"
)

func TestStockLookupValid(t *testing.T) {
	for _, s := range []string{"1", "A-1_K.L", strings.Repeat("Z", 40)} {
		if !(StockLookup{SKU: s}).Valid() {
			t.Fatal("valid SKU refused")
		}
	}
	for _, s := range []string{"", " SKU", "SKU ", "sku", "SKU/1", "%", "*", "_", "-X", ".SKU", "Á", "SKU\n", strings.Repeat("Z", 41)} {
		if (StockLookup{SKU: s}).Valid() {
			t.Fatal("invalid or inexact lookup")
		}
	}
}
