package apicontract

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// B-BR-FIS-033. A page belongs to one SKU and immutable high-water revision.
// Continuation, correction and zero-balance rules apply on both transports.
func TestFiscalStockHistoryContract(t *testing.T) {
	type obj = map[string]any
	doc := loadSpec(t)
	check := func(name string, body obj, valid bool) {
		t.Helper()
		ref := doc.Components.Schemas["EnterpriseFiscalStock"+name]
		if ref == nil || ref.Value == nil {
			t.Fatal("missing stock schema", name)
		}
		if (ref.Value.VisitJSON(body) == nil) != valid {
			t.Fatalf("stock %s expected valid=%v", name, valid)
		}
	}
	change := func(source obj, key string, value any) obj {
		changed := maps.Clone(source)
		changed[key] = value
		return changed
	}
	strict := func(name string, body obj) {
		t.Helper()
		check(name, body, true)
		for key := range body {
			missing := maps.Clone(body)
			delete(missing, key)
			check(name, missing, false)
			check(name, change(body, key, nil), false)
		}
		check(name, change(body, "org_id", "override"), false)
	}
	query := obj{"sku": "A.1-B_2", "revision": float64(1)}
	strict("HistoryRequest", query)
	for key, values := range map[string][]any{
		"sku":      {"", "abc", "-X", strings.Repeat("A", 41)},
		"revision": {"1", 0.5, float64(0), float64(9007199254740992)},
		"cursor":   {"", nil, strings.Repeat("x", 2049)},
	} {
		for _, value := range values {
			check("HistoryRequest", change(query, key, value), false)
		}
	}
	check("HistoryRequest", obj{"sku": strings.Repeat("A", 40), "revision": float64(9007199254740991), "cursor": strings.Repeat("x", 2048)}, true)

	op := doc.Paths.Value("/v1/orgs/{org_id}/fiscal/stock/history").Post
	raw, err := json.Marshal(op.Responses.Value("200").Value.Content.Get("application/json").Example)
	var page obj
	if err != nil || json.Unmarshal(raw, &page) != nil || len(page) != 10 {
		t.Fatal("invalid history page example")
	}
	strict("History", page)
	movement := page["movements"].([]any)[0].(obj)
	if len(movement) != 14 {
		t.Fatal("wrong stock movement width")
	}
	strict("Movement", movement)
	for key, values := range map[string][]any{
		"unit": {"", "LT"}, "more": {true}, "next_cursor": {"cursor"}, "movements": {[]any{}},
		"closing_quantity_milli": {float64(0), float64(ledger.MaxQuantityMilli + 1)},
		"closing_value_centavos": {float64(-1), float64(ledger.MaxValueCentavos + 1)},
		"opening_quantity_milli": {float64(1)}, "opening_value_centavos": {float64(1)},
		"billing": {obj{}}, "profile": {obj{}},
	} {
		for _, value := range values {
			check("History", change(page, key, value), false)
		}
	}
	rows := make([]any, fiscal.StockPageSize)
	for i := range rows {
		revision := len(rows) + 1 - i
		row := change(movement, "revision", float64(revision))
		row["operation_id"] = fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", 5200+revision)
		row["quantity_after_milli"], row["value_after_centavos"] = float64(2000*revision), float64(2000*revision)
		rows[i] = row
	}
	next := maps.Clone(page)
	next["more"], next["next_cursor"], next["revision"], next["movements"] = true, "position", float64(51), rows
	next["opening_quantity_milli"], next["opening_value_centavos"] = float64(2000), float64(2000)
	next["closing_quantity_milli"], next["closing_value_centavos"] = float64(102000), float64(102000)
	check("History", next, true)
	check("History", change(next, "movements", rows[:49]), false)
	check("History", change(next, "movements", append(rows, movement)), false)
	check("History", change(next, "revision", float64(50)), false)
	check("History", change(next, "next_cursor", ""), false)
	check("History", change(next, "next_cursor", strings.Repeat("x", 2049)), false)
	check("History", change(next, "opening_quantity_milli", float64(0)), false)
	for key, values := range map[string][]any{
		"revision":     {float64(0), float64(9007199254740992)},
		"kind":         {"RETURN", "REVERSAL", "SERVICE", "EXPENSE", "UNKNOWN"},
		"operation_id": {"00000000-0000-0000-0000-000000000000"},
		"original_id":  {"7b0e2a54-0000-4000-8000-000000005200"},
		"recorded_at":  {"2026-12-22"}, "reporting_day": {"2026-12-22T00:00:00Z"},
		"quantity_after_milli": {float64(-1), float64(0), float64(ledger.MaxQuantityMilli + 1)},
		"quantity_delta_milli": {float64(-ledger.MaxQuantityMilli - 1)},
		"value_after_centavos": {float64(-1), float64(ledger.MaxValueCentavos + 1)},
		"corrected":            {true}, "draft_model": {"55"}, "sku": {"FILTER"},
	} {
		for _, value := range values {
			check("Movement", change(movement, key, value), false)
		}
	}
	correction := change(movement, "original_id", "7b0e2a54-0000-4000-8000-000000005200")
	for _, kind := range []string{"RETURN", "REVERSAL"} {
		correction["kind"] = kind
		check("Movement", correction, true)
		check("Movement", change(correction, "original_id", "bad"), false)
	}
	for _, key := range []string{"value_delta_centavos", "revenue_centavos", "cost_centavos", "expense_centavos", "adjustment_centavos"} {
		for _, sign := range []float64{1, -1} {
			check("Movement", change(correction, key, sign*ledger.MaxValueCentavos), true)
			check("Movement", change(correction, key, sign*(ledger.MaxValueCentavos+1)), false)
		}
	}
	// A zero valuation can persist after rounding while units remain.
	check("Movement", change(movement, "value_after_centavos", float64(0)), true)
}

func TestFiscalStockHistoryExampleMatchesServer(t *testing.T) {
	op := loadSpec(t).Paths.Value("/v1/orgs/{org_id}/fiscal/stock/history")
	if op == nil || op.Post == nil {
		t.Fatal("missing stock card")
	}
	media := op.Post.Responses.Value("200").Value.Content.Get("application/json")
	data, err := json.Marshal(media.Example)
	var page fiscal.StockHistory
	if err != nil || httpapi.DecodeJSON(data, &page) != nil || len(page.Movements) != 1 {
		t.Fatal("stock card example incompatible with server DTO")
	}
	rendered, err := json.Marshal(page)
	var body map[string]any
	if err != nil || json.Unmarshal(rendered, &body) != nil || media.Schema.Value.VisitJSON(body) != nil {
		t.Fatal("stock response DTO drift")
	}
	m := page.Movements[0]
	// The example posts after midnight UTC but before midnight in Sorriso.
	if m.Day != m.At.In(time.FixedZone("MT", -4*3600)).Format(time.DateOnly) || m.Day == m.At.UTC().Format(time.DateOnly) {
		t.Fatal("stock example lost the local reporting day")
	}
	p, err := ledger.Apply(ledger.Balance{}, ledger.Command{Kind: m.Kind, QuantityMilli: m.QuantityDelta, AmountCentavos: m.ValueDelta})
	if err != nil || m.Kind != ledger.Purchase || p.After.QuantityMilli != page.ClosingQuantity || p.After.ValueCentavos != page.ClosingValue ||
		p.After.QuantityMilli != m.QuantityAfter || p.After.ValueCentavos != m.ValueAfter ||
		p.RevenueCentavos != m.Revenue || p.CostCentavos != m.Cost || p.ExpenseCentavos != m.Expense || p.AdjustmentCentavos != m.Adjustment {
		t.Fatal("stock example disagrees with the ledger")
	}
}
