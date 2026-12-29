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
			}
			want := "fiscal.ledger.manage"
			if route.path == "checkout/start" {
				want = "subs.plan.manage"
			}
			raw, err := json.Marshal(op.Extensions["x-abastevo-organization"])
			if err != nil || json.Unmarshal(raw, &guard) != nil || !guard.CompanyOnly || guard.Fresh != route.write || guard.Write != route.write || guard.Permission != want {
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
