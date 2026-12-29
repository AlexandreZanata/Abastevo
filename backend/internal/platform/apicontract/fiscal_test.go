package apicontract

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"

	fiscalweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/http"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	grants "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
)

// The signed machine API has its own document and authority. The company
// gateway must never advertise an integration route or accept its proof.
func TestFiscalMachineRouteInventory(t *testing.T) {
	const base = "/v1/fiscal/organizations/{org_id}/"
	expected := map[string]string{
		"overview/read": "ledger.read", "report/read": "ledger.read",
		"entries/post": "ledger.write", "drafts/create": "ledger.write",
		"cash/read": "cash.read", "cash/history": "cash.read", "cash/record": "cash.write",
	}
	router := chi.NewRouter()
	gateway := orgapi.Gateway{Enabled: true, Origin: "https://fiscal.example.invalid", CursorSecret: make([]byte, 32)}
	if err := fiscalweb.RegisterMachine(router, struct{ fiscal.ClientWorkspace }{}, gateway); err != nil {
		t.Fatal(err)
	}
	actual := map[string]string{}
	err := chi.Walk(router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		action, ok := strings.CutPrefix(path, base)
		if !ok || method != http.MethodPost {
			t.Fatalf("unexpected machine route %s %s", method, path)
		}
		actual[action] = grants.RequiredScope(action)
		return nil
	})
	if err != nil || !maps.Equal(actual, expected) || grants.MaxBody != 8192 {
		t.Fatal("signed operations, scopes or request limit drift", actual, err)
	}
	doc := loadSpec(t)
	count := 0
	for path := range doc.Paths.Map() {
		if strings.HasPrefix(path, base) {
			t.Fatal("machine route in private contract", path)
		}
		if strings.HasPrefix(path, "/v1/orgs/{org_id}/fiscal/") {
			count++
		}
	}
	if count != 11 {
		t.Fatalf("expected eleven private Fiscal operations, got %d", count)
	}
}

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
		{"clients/list", "EnterpriseFiscalClientListRequest", "EnterpriseFiscalClientList", false},
		{"clients/grant", "EnterpriseFiscalClientGrant", "EnterpriseFiscalReceipt", true},
		{"clients/revoke", "EnterpriseFiscalClientRevoke", "EnterpriseFiscalReceipt", true},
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
			if route.path == "checkout/start" || strings.HasPrefix(route.path, "clients/") {
				want = "subs.plan.manage"
			} else if strings.HasPrefix(route.path, "cash/") {
				want = "fin.payment.record"
			}
			raw, err := json.Marshal(op.Extensions["x-abastevo-organization"])
			if err != nil || json.Unmarshal(raw, &guard) != nil || !guard.CompanyOnly || guard.Fresh != (route.write || route.path == "clients/list") || guard.Write != route.write || guard.Permission != want ||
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

// B-BR-FIS-017 and 019. Grants never accept private keys or implied
// scopes. The owner can still inspect grant metadata after a term ends.
func TestFiscalClientContracts(t *testing.T) {
	doc := loadSpec(t)
	for action, effect := range map[string]access.Effect{"list": access.Read, "grant": access.ConfigurationWrite, "revoke": access.ReduceAccess} {
		want := access.Policy{Permission: "subs.plan.manage", Capability: "organizations", Effect: effect, Fresh: true}
		if fiscal.ClientPolicy(action) != want {
			t.Fatal("owner policy drift", action)
		}
	}
	type obj = map[string]any
	check := func(name string, valid bool, body obj) {
		t.Helper()
		schema := doc.Components.Schemas["EnterpriseFiscalClient"+name]
		if schema == nil || schema.Value == nil {
			t.Fatal("missing client schema", name)
		}
		if err := schema.Value.VisitJSON(body); (err == nil) != valid {
			t.Fatalf("unexpected validity of %s, want %t", name, valid)
		}
	}
	change := func(body obj, field string, value any) obj {
		row := maps.Clone(body)
		row[field] = value
		return row
	}
	closed := func(name string, body obj) {
		t.Helper()
		check(name, true, body)
		for key := range body {
			v := maps.Clone(body)
			delete(v, key)
			check(name, false, v)
			check(name, false, change(body, key, nil))
		}
		for _, key := range []string{"private_key", "org_id", "revision", "access_token"} {
			check(name, false, change(body, key, "SYNTHETIC"))
		}
	}
	const id = "7b0e2a54-0000-4000-8000-000000002321"
	const key = "ed25519:l437lfKiydvZ07K5a4ua-4Pz01AQEwgzdt3k8O3QhhA"
	scopes := []any{"ledger.read", "ledger.write", "cash.read", "cash.write"}
	grant := obj{"schema_version": float64(1), "operation_id": id, "public_key": key, "days": float64(1), "scopes": scopes}
	closed("Grant", grant)
	closed("Revoke", obj{"schema_version": float64(1), "operation_id": "7b0e2a54-0000-4000-8000-000000002322", "client_id": id})
	closed("ListRequest", obj{})
	check("Grant", true, change(grant, "days", float64(90)))
	for _, days := range []any{float64(0), float64(91), 1.5, "30"} {
		check("Grant", false, change(grant, "days", days))
	}
	if _, ok := grants.DecodeKey(key); !ok {
		t.Fatal("grant example failed server validation")
	}
	for _, invalid := range []string{
		key[8:], key + "=", key[:len(key)-1], key[:len(key)-1] + "B",
		strings.Replace(key, "-", "+", 1), strings.ToUpper(key),
		"ed25519:" + strings.Repeat("A", 43), "ed25519:AQ" + strings.Repeat("A", 41),
	} {
		if _, ok := grants.DecodeKey(invalid); ok {
			t.Fatal("server accepted an invalid public key")
		}
		check("Grant", false, change(grant, "public_key", invalid))
	}
	client := obj{"client_id": id, "fingerprint": strings.Repeat("a", 64), "scopes": scopes, "created_at": "2027-01-01T00:00:00Z", "expires_at": "2027-02-01T00:00:00Z"}
	closed("", client)
	check("", false, change(client, "public_key", key))
	for _, invalid := range []any{[]any{}, []any{"ledger.read", "ledger.read"}, []any{"cash"}, []any{"*"}, []any{"cash.write", nil}, "ledger.read"} {
		check("Grant", false, change(grant, "scopes", invalid))
		check("", false, change(client, "scopes", invalid))
	}
	for _, invalid := range []string{strings.Repeat("a", 63), strings.Repeat("A", 64), strings.Repeat("g", 64)} {
		check("", false, change(client, "fingerprint", invalid))
	}
	inactive := obj{"enabled": false, "plan": "", "limit": float64(0), "used": float64(0), "term_start": float64(0), "term_end": float64(0), "clients": []any{client}}
	closed("List", inactive)
	for _, key := range []string{"limit", "used", "term_start", "term_end"} {
		check("List", false, change(inactive, key, float64(1)))
	}
	check("List", false, change(inactive, "plan", "STARTER"))
	var many []any
	for range grants.MaxClients + 1 {
		many = append(many, client)
	}
	check("List", false, change(inactive, "clients", many))
	for plan, limit := range map[string]float64{"STARTER": 25000, "BUSINESS": 150000, "SCALE": 1000000} {
		if grants.Limit(plan) != int64(limit) {
			t.Fatal("paid term allowance drift", plan)
		}
		active := obj{"enabled": true, "plan": plan, "limit": limit, "used": limit, "term_start": float64(1798761600), "term_end": float64(1801440000), "clients": []any{}}
		check("List", true, active)
		check("List", false, change(active, "used", limit+1))
		check("List", false, change(active, "limit", limit+1))
		check("List", false, change(active, "term_start", float64(0)))
		check("List", false, change(active, "plan", ""))
	}
}
