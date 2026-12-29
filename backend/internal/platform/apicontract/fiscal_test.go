package apicontract

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestFiscalContractExamplesAndGuards(t *testing.T) {
	doc := loadSpec(t)
	for _, route := range []struct {
		path, request, response string
		write                   bool
	}{
		{"overview/read", "EnterpriseFiscalOverviewRequest", "EnterpriseFiscalOverview", false},
		{"report/read", "EnterpriseFiscalReportRequest", "EnterpriseFiscalReport", false},
		{"cash/read", "EnterpriseFiscalCashOverviewRequest", "EnterpriseFiscalCashOverview", false},
		{"cash/history", "EnterpriseFiscalCashHistoryRequest", "EnterpriseFiscalCashHistory", false},
		{"cash/record", "EnterpriseFiscalCashRecord", "EnterpriseFiscalReceipt", true},
		{"entries/post", "EnterpriseFiscalPost", "EnterpriseFiscalReceipt", true},
		{"drafts/create", "EnterpriseFiscalPrepare", "EnterpriseFiscalReceipt", true},
		{"checkout/start", "EnterpriseFiscalCheckout", "EnterpriseFiscalLink", true},
	} {
		t.Run(route.path, func(t *testing.T) {
			item := doc.Paths.Value("/v1/orgs/{org_id}/fiscal/" + route.path)
			if item == nil || item.Post == nil || item.Post.RequestBody == nil || item.Post.Responses.Value("200") == nil {
				t.Fatal("missing private Fiscal route")
			}
			op := item.Post
			var guard struct {
				Permission   string `json:"permission"`
				CompanyOnly  bool   `json:"company_only"`
				Fresh, Write bool
				Revision     *bool `json:"require_revision"`
				Success      int   `json:"success"`
			}
			want := "fiscal.ledger.manage"
			if route.path == "checkout/start" {
				want = "subs.plan.manage"
			} else if strings.HasPrefix(route.path, "cash/") {
				want = "fin.payment.record"
			}
			raw, err := json.Marshal(op.Extensions["x-abastevo-organization"])
			if err != nil || json.Unmarshal(raw, &guard) != nil || !guard.CompanyOnly || guard.Fresh != route.write || guard.Write != route.write || guard.Permission != want ||
				guard.Success != 200 || guard.Revision == nil || *guard.Revision != (route.path == "cash/record") || !op.RequestBody.Value.Required {
				t.Fatal("unexpected organization guard", guard)
			}
			for name, media := range map[string]*openapi3.MediaType{
				route.request:  op.RequestBody.Value.Content.Get("application/json"),
				route.response: op.Responses.Value("200").Value.Content.Get("application/json"),
			} {
				if media == nil || media.Schema == nil || media.Schema.Ref != "#/components/schemas/"+name || media.Example == nil {
					t.Fatal("missing schema binding or example", name)
				}
				var value map[string]any
				b, err := json.Marshal(media.Example)
				if err != nil || json.Unmarshal(b, &value) != nil {
					t.Fatal("invalid example", name)
				}
				if err := media.Schema.Value.VisitJSON(value); err != nil {
					t.Fatal(name, err)
				}
				value["org_id"] = "7b0e2a54-0000-4000-8000-000000002300"
				if media.Schema.Value.VisitJSON(value) == nil {
					t.Fatal("body may override company", name)
				}
			}
		})
	}
}

func TestFiscalLedgerShapesAndReports(t *testing.T) {
	doc := loadSpec(t)
	type obj = map[string]any
	check := func(name string, valid bool, v obj) {
		t.Helper()
		schema := doc.Components.Schemas["EnterpriseFiscal"+name]
		if schema == nil || schema.Value == nil {
			t.Fatal("missing schema", name)
		}
		if err := schema.Value.VisitJSON(v); (err == nil) != valid {
			t.Fatalf("%s should be valid=%v for %.160v, got %v", name, valid, v, err)
		}
	}
	const id = "7b0e2a54-0000-4000-8000-000000002301"
	for kind, fields := range map[string]obj{
		"PURCHASE":   {"sku": "X1", "unit": "UN", "quantity_milli": float64(1), "amount_centavos": float64(1)},
		"SALE":       {"sku": "X1", "unit": "UN", "quantity_milli": float64(1), "amount_centavos": float64(1)},
		"COUNT":      {"expected_revision": float64(0), "sku": "X1", "unit": "UN", "quantity_milli": float64(0)},
		"WITHDRAWAL": {"sku": "X1", "unit": "UN", "quantity_milli": float64(1)},
		"SERVICE":    {"amount_centavos": float64(1)},
		"EXPENSE":    {"amount_centavos": float64(1)},
		"RETURN":     {"original_id": id},
		"REVERSAL":   {"original_id": id},
	} {
		value := obj{"operation_id": "7b0e2a54-0000-4000-8000-000000002302", "schema_version": float64(1), "kind": kind}
		maps.Copy(value, fields)
		check("Post", true, value)
		for k := range value {
			incomplete := maps.Clone(value)
			delete(incomplete, k)
			check("Post", false, incomplete)
		}
		for k, v := range (obj{"expected_revision": float64(1), "sku": "X", "unit": "UN", "quantity_milli": float64(1), "amount_centavos": float64(1), "original_id": id}) {
			if _, ok := value[k]; ok {
				continue
			}
			extra := maps.Clone(value)
			if kind == "COUNT" && k == "amount_centavos" {
				extra["quantity_milli"] = float64(2)
			}
			extra[k] = v
			check("Post", kind == "COUNT" && k == "amount_centavos", extra)
		}
		if kind != "COUNT" {
			for _, key := range []string{"quantity_milli", "amount_centavos"} {
				if _, ok := value[key]; ok {
					zero := maps.Clone(value)
					zero[key] = float64(0)
					check("Post", false, zero)
				}
			}
		}
	}
	check("Item", true, obj{"revision": float64(1), "sku": "X", "unit": "UN", "quantity_milli": float64(1e9), "value_centavos": float64(1e12)})
	for _, n := range []float64{-1, 0, 1e9 + 1} {
		check("Item", false, obj{"revision": float64(1), "sku": "X", "unit": "UN", "quantity_milli": n, "value_centavos": float64(1)})
	}
	check("OverviewRequest", true, obj{})
	check("OverviewRequest", true, obj{"cursor": strings.Repeat("s", 2048)})
	check("OverviewRequest", false, obj{"cursor": strings.Repeat("s", 2049)})
	page := obj{"items": []any{}, "entries": []any{}, "drafts": []any{}, "billing": obj{"state": "DISABLED", "plan": "", "sales": false, "can_write": false, "portal_url": ""}, "more": false}
	check("Overview", false, page)
	page["next_cursor"] = ""
	check("Overview", true, page)
	page["more"] = true
	check("Overview", false, page)
	page["next_cursor"] = "sealed"
	check("Overview", true, page)
	page["more"] = false
	check("Overview", false, page)
	for _, month := range []string{"2000-01", "2099-12"} {
		check("ReportRequest", true, obj{"month": month})
	}
	for _, month := range []string{"1999-12", "2100-01", "2027-00", "2027-13", "2027-1", "2027-02-01"} {
		check("ReportRequest", false, obj{"month": month})
	}
	report := obj{"month": "2027-01", "revenue_centavos": "9007199254740993", "cost_centavos": "10", "expense_centavos": "0", "adjustment_centavos": "-3", "result_centavos": "9007199254740980", "entries": float64(3), "sales": float64(1), "open_drafts": float64(1)}
	check("Report", true, report)
	for k := range report {
		row := maps.Clone(report)
		delete(row, k)
		check("Report", false, row)
		if strings.HasSuffix(k, "_centavos") {
			for _, v := range []any{"-0", "+1", "01", "1.00", "", float64(1)} {
				row[k] = v
				check("Report", false, row)
			}
		}
	}
	check("Link", false, obj{"url": "https://buy.stripe.com/test_example?client_reference_id=other"})
}

// B-BR-FIS-011 through 013 restrict writes to one operation shape. Mutate
// whole envelopes so missing IDs, hidden defaults and mixed kinds are tested.
func TestFiscalCashContracts(t *testing.T) {
	doc := loadSpec(t)
	type obj = map[string]any
	check := func(name string, valid bool, body obj) {
		t.Helper()
		schema := doc.Components.Schemas["EnterpriseFiscalCash"+name]
		if schema == nil || schema.Value == nil {
			t.Fatal("missing cash schema", name)
		}
		if err := schema.Value.VisitJSON(body); (err == nil) != valid {
			t.Fatalf("%s valid=%v for %.250v, got %v", name, valid, body, err)
		}
	}
	change := func(body obj, k string, v any) obj {
		changed := maps.Clone(body)
		changed[k] = v
		return changed
	}
	closed := func(name string, body obj) {
		t.Helper()
		check(name, true, body)
		for field := range body {
			partial := maps.Clone(body)
			delete(partial, field)
			check(name, false, partial)
			check(name, false, change(body, field, nil))
		}
		for _, field := range []string{"org_id", "reference_digest", "account_number"} {
			check(name, false, change(body, field, "SYNTHETIC"))
		}
	}
	const (
		entry     = "7b0e2a54-0000-4000-8000-000000002301"
		original  = "7b0e2a54-0000-4000-8000-000000002310"
		operation = "7b0e2a54-0000-4000-8000-000000002311"
		at        = "2027-01-04T12:00:00-04:00"
	)
	all := obj{"amount_centavos": float64(450), "method": "PIX", "reference": "TEST-1", "direction": "OUT", "original_id": original}
	for kind, fields := range map[string][]string{
		"SETTLE":  {"amount_centavos", "method", "reference"},
		"REFUND":  {"amount_centavos", "method", "reference"},
		"MATCH":   {"original_id", "amount_centavos", "direction", "reference"},
		"REVERSE": {"original_id"},
	} {
		cmd := obj{"schema_version": float64(1), "operation_id": operation, "entry_id": entry, "revision": float64(2), "kind": kind}
		for _, field := range fields {
			cmd[field] = all[field]
		}
		closed("Record", cmd)
		for field, v := range all {
			if _, ok := cmd[field]; !ok {
				check("Record", false, change(cmd, field, v))
			}
		}
		for field, values := range map[string][]any{
			"entry_id":     {"", strings.ToUpper(entry), "00000000-0000-0000-0000-000000000000"},
			"operation_id": {"x"}, "original_id": {""}, "kind": {"CANCEL"}, "method": {"CREDIT"}, "direction": {"CASH"},
			"revision": {float64(0), 1.1, float64(9007199254740992)}, "schema_version": {float64(2)},
			"amount_centavos": {float64(0), 0.5, float64(1000000000001), "1"},
			"reference":       {"", "ABCDE", "-TOKEN", "TEST+x", "TEST 1", "abc123", strings.Repeat("T", 65)},
		} {
			if _, ok := cmd[field]; ok {
				for _, v := range values {
					check("Record", false, change(cmd, field, v))
				}
			}
		}
		check("Record", true, change(cmd, "revision", float64(9007199254740991)))
		if kind != "REVERSE" {
			check("Record", true, change(cmd, "amount_centavos", float64(1e12)))
			check("Record", true, change(cmd, "reference", strings.Repeat("T", 64)))
		}
	}
	for name, request := range map[string]obj{"OverviewRequest": {"month": "2027-01"}, "HistoryRequest": {"entry_id": entry}} {
		closed(name, request)
		for _, cursor := range []string{"", strings.Repeat("x", 2048)} {
			check(name, true, change(request, "cursor", cursor))
		}
		for _, cursor := range []any{nil, false, strings.Repeat("x", 2049)} {
			check(name, false, change(request, "cursor", cursor))
		}
	}
	check("OverviewRequest", false, obj{"month": "2100-01"})
	item := obj{
		"entry_id": entry, "kind": "PURCHASE", "sku": "X1", "recorded_at": at,
		"face_centavos": float64(900), "due_centavos": float64(900), "paid_centavos": float64(450),
		"balance_centavos": float64(450), "direction": "OUT", "state": "PARTIAL", "revision": float64(2), "unmatched": float64(1),
	}
	closed("Item", item)
	check("Item", false, change(item, "sku", ""))
	check("Item", false, change(item, "kind", "EXPENSE"))
	check("Item", true, change(change(item, "kind", "EXPENSE"), "sku", ""))
	check("Item", false, change(item, "direction", "IN"))
	check("Item", false, change(item, "revision", float64(0)))
	check("Item", false, change(item, "face_centavos", float64(0)))
	check("Item", false, change(item, "unmatched", float64(-1)))
	check("Item", false, change(item, "state", "SETTLED"))
	overpaid := change(change(change(item, "due_centavos", float64(0)), "direction", "IN"), "state", "OVERPAID")
	check("Item", true, overpaid)
	check("Item", false, change(overpaid, "direction", "OUT"))
	for state, amounts := range map[string][]float64{
		"OPEN": {900, 0, 900}, "SETTLED": {900, 900, 0}, "CANCELLED": {0, 0, 0}, "OVERPAID": {0, 450, 450},
	} {
		sale := maps.Clone(item)
		sale["kind"], sale["direction"], sale["state"] = "SALE", "IN", state
		sale["due_centavos"], sale["paid_centavos"], sale["balance_centavos"] = amounts[0], amounts[1], amounts[2]
		sale["unmatched"] = float64(0)
		if state == "OVERPAID" {
			sale["direction"] = "OUT"
		}
		check("Item", true, sale)
		check("Item", true, change(change(sale, "kind", "SERVICE"), "sku", ""))
	}
	event := obj{
		"operation_id": original, "kind": "SETTLE", "original_id": "", "amount_centavos": float64(450),
		"direction": "OUT", "method": "PIX", "recorded_at": at, "matched": false, "reversed": false,
	}
	closed("Event", event)
	check("Event", false, change(event, "reference", "TEST-1"))
	check("Event", false, change(event, "original_id", entry))
	check("Event", false, change(change(event, "matched", true), "reversed", true))
	for _, kind := range []string{"MATCH", "REVERSE"} {
		linked := change(event, "kind", kind)
		check("Event", false, linked)
		linked["original_id"] = operation
		check("Event", true, linked)
		for _, flag := range []string{"matched", "reversed"} {
			check("Event", false, change(linked, flag, true))
		}
	}
	overview := obj{
		"month": "2027-01", "items": []any{item}, "more": false, "next_cursor": "",
		"receivable_centavos": "0", "payable_centavos": "450", "inflow_centavos": "0",
		"outflow_centavos": "450", "net_centavos": "-450", "unmatched": float64(1),
	}
	history := obj{"item": item, "events": []any{event}, "more": false, "next_cursor": ""}
	for name, body := range map[string]obj{"Overview": overview, "History": history} {
		closed(name, body)
		check(name, false, change(body, "next_cursor", "unexpected"))
		check(name, false, change(body, "more", true))
		check(name, true, change(change(body, "more", true), "next_cursor", "sealed"))
		check(name, false, change(change(body, "more", true), "next_cursor", strings.Repeat("x", 2049)))
		field := "items"
		if name == "History" {
			field = "events"
		}
		page := make([]any, 51)
		for i := range page {
			page[i] = body[field].([]any)[0]
		}
		check(name, true, change(body, field, page[:50]))
		check(name, false, change(body, field, page))
	}
	for field := range overview {
		if !strings.HasSuffix(field, "_centavos") {
			continue
		}
		check("Overview", true, change(overview, field, "9007199254740993"))
		check("Overview", field == "net_centavos", change(overview, field, "-9"))
		for _, v := range []any{"-0", "00", "+9", "0.1", float64(1)} {
			check("Overview", false, change(overview, field, v))
		}
	}
}
