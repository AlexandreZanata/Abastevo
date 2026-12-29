package http

import (
	"encoding/json"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

func TestExpenseCommand(t *testing.T) {
	const before = `{"kind":"EXPENSE","amount_centavos":209`
	var p posting
	if err := httpapi.DecodeJSON([]byte(before+"}"), &p); err != nil {
		t.Fatal(err)
	}
	if raw, err := json.Marshal(p.Input); err != nil || string(raw) != before+"}" {
		t.Fatal("changed prior receipt binding")
	}
	for _, category := range []string{"RENT", "UTILITIES", "PAYROLL", "TAXES", "SERVICES", "MAINTENANCE", "TRANSPORT", "OTHER"} {
		raw := []byte(before + `,"expense_category":"` + category + `"}`)
		if err := httpapi.DecodeJSON(raw, &p); err != nil || !p.Input.Valid() || !machinePostingFields(raw) {
			t.Fatalf("rejected %s: %v", category, err)
		}
		if canon, err := json.Marshal(p.Input); err != nil || string(canon) != string(raw) {
			t.Fatal("missing category in receipt")
		}
	}
	for _, tail := range []string{`"expense_category":null`, `"EXPENSE_CATEGORY":"RENT"`, `"expense_category":""`, `"expense_category":12`,
		`"expense_category":"OTHER","expense_category":"RENT"`, `"expense_category":"UNCLASSIFIED"`, `"expense_category":"STOCK_CONSUMPTION"`, `"expense_category":"RENT "`, `"expense_category":"rent"`} {
		var cmd posting
		if httpapi.DecodeJSON([]byte(before+","+tail+"}"), &cmd) == nil && cmd.Input.Valid() {
			t.Errorf("accepted %s", tail)
		}
	}
	for _, kind := range []string{"SERVICE", "PURCHASE", "SALE", "WITHDRAWAL", "RETURN", "COUNT", "REVERSAL"} {
		if httpapi.DecodeJSON([]byte(`{"kind":"`+kind+`","expense_category":"RENT"}`), &p) == nil {
			t.Errorf("category accepted on %s", kind)
		}
	}
}

func TestExpenseReportShape(t *testing.T) {
	const base = `{"month":"2026-12"`
	for _, tail := range []string{"", `,"include_expenses":true`, `,"include_expenses":false`} {
		if err := httpapi.DecodeJSON([]byte(base+tail+"}"), &report{}); err != nil {
			t.Errorf("rejected %s: %v", tail, err)
		}
	}
	for _, tail := range []string{`"include_expenses":null`, `"INCLUDE_EXPENSES":true`, `"include_expenses":"true"`, `"include_expenses":0`, `"include_expenses":false,"include_expenses":true`} {
		if httpapi.DecodeJSON([]byte(base+","+tail+"}"), &report{}) == nil {
			t.Errorf("accepted %s", tail)
		}
	}
}
