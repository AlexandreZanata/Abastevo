package apicontract

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	fiscalweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfse"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/cash"
	grants "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/schedule"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
)

// The signed machine API has its own document and authority. The company
// gateway must never advertise an integration route or accept its proof.
func TestFiscalMachineRouteInventory(t *testing.T) {
	const base = "/v1/fiscal/organizations/{org_id}/"
	expected := map[string]string{
		"overview/read": "ledger.read", "report/read": "ledger.read", "stock/history": "ledger.read", "stock/read": "ledger.read", "operations/read": "any",
		"entries/post": "ledger.write", "drafts/create": "ledger.write",
		"cash/read": "cash.read", "cash/movements": "cash.read", "cash/history": "cash.read", "cash/record": "cash.write",
		"cash/terms": "schedule.read", "cash/schedule": "schedule.write", "cash/agenda": "schedule.read",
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
	if count != 39 {
		t.Fatalf("expected thirty-nine private Fiscal operations, got %d", count)
	}
	for _, path := range []string{"cash/compare", "cash/reconcile", "establishments/read", "establishments/default", "archive/list", "archive/open", "archive/hold", "accountant/income", "accountant/ageing"} {
		if grants.RequiredScope(path) != "" {
			t.Fatal("private operation mapped to a machine scope", path)
		}
	}
}

// B-BR-FIS-040. The private owner can resume only the original pending
// operation. The overview cannot deliver a checkout URL or a reference.
func TestFiscalCheckoutResumeContract(t *testing.T) {
	type obj = map[string]any
	const field = "resume_operation_id"
	const id = "7b0e2a54-0000-4000-8000-000000002399"
	op := loadSpec(t).Paths.Value("/v1/orgs/{org_id}/fiscal/overview/read").Post
	request := op.RequestBody.Value.Content.Get("application/json").Schema.Value
	response := op.Responses.Value("200").Value.Content.Get("application/json").Schema.Value
	page := obj{"items": []any{}, "entries": []any{}, "drafts": []any{}, "more": false, "next_cursor": ""}
	check := func(billing obj, valid bool) {
		t.Helper()
		page["billing"] = billing
		if (response.VisitJSON(page) == nil) != valid {
			t.Fatalf("unexpected checkout resume contract, expected valid=%v", valid)
		}
	}
	check(obj{"state": "DISABLED", "plan": "", "sales": false, "can_write": true, "portal_url": ""}, true)
	check(obj{"state": "UNPAID", "plan": "", "sales": true, "can_write": false, "portal_url": ""}, true)
	check(obj{"state": "ACTIVE", "plan": "STARTER", "sales": false, "can_write": true, "portal_url": ""}, true)
	pending := obj{"state": "UNPAID", "plan": "STARTER", "sales": false, "can_write": false, "portal_url": "", field: id}
	for _, state := range []string{"UNPAID", "ENDED"} {
		for _, plan := range []string{"STARTER", "BUSINESS", "SCALE"} {
			sample := maps.Clone(pending)
			sample["state"], sample["plan"] = state, plan
			check(sample, true)
			delete(sample, field)
			check(sample, true)
		}
	}
	for name, values := range map[string][]any{
		field:   {nil, "", "invalid", strings.ToUpper(id), "00000000-0000-0000-0000-000000000000", true},
		"state": {"ACTIVE", "REVIEW", "DISABLED"}, "plan": {"", "FREE"},
		"sales": {true}, "can_write": {true}, "client_reference_id": {"synthetic"},
		"checkout_url": {"https://example.invalid"}, "nonce": {"synthetic"},
	} {
		for _, value := range values {
			changed := maps.Clone(pending)
			changed[name] = value
			check(changed, false)
		}
	}
	for name := range pending {
		missing := maps.Clone(pending)
		delete(missing, name)
		check(missing, name == field)
	}
	page[field] = id
	check(pending, false)
	if request.VisitJSON(obj{field: id}) == nil {
		t.Fatal("client supplied a checkout identity on overview")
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
		{"stock/read", "EnterpriseFiscalStockReadRequest", "EnterpriseFiscalItem", false},
		{"stock/history", "EnterpriseFiscalStockHistoryRequest", "EnterpriseFiscalStockHistory", false},
		{"cash/read", "EnterpriseFiscalCashOverviewRequest", "EnterpriseFiscalCashOverview", false},
		{"cash/movements", "EnterpriseFiscalCashMovementsRequest", "EnterpriseFiscalCashMovements", false},
		{"cash/history", "EnterpriseFiscalCashHistoryRequest", "EnterpriseFiscalCashHistory", false},
		{"cash/record", "EnterpriseFiscalCashRecord", "EnterpriseFiscalReceipt", true},
		{"cash/compare", "EnterpriseFiscalCashCompareRequest", "EnterpriseFiscalCashCompare", false},
		{"cash/reconcile", "EnterpriseFiscalCashReconcile", "EnterpriseFiscalReceipt", true},
		{"cash/terms", "EnterpriseFiscalCashTermsRequest", "EnterpriseFiscalCashTerms", false},
		{"cash/schedule", "EnterpriseFiscalCashSchedule", "EnterpriseFiscalReceipt", true},
		{"cash/agenda", "EnterpriseFiscalCashAgendaRequest", "EnterpriseFiscalCashAgenda", false},
		{"entries/post", "EnterpriseFiscalPost", "EnterpriseFiscalReceipt", true},
		{"products/read", "EnterpriseFiscalProductRead", "EnterpriseFiscalProduct", false},
		{"products/save", "EnterpriseFiscalProductSave", "EnterpriseFiscalReceipt", true},
		{"codes/search", "EnterpriseFiscalCodeSearch", "EnterpriseFiscalCodeCandidates", false},
		{"parties/list", "EnterpriseFiscalPartiesRequest", "EnterpriseFiscalParties", false},
		{"parties/read", "EnterpriseFiscalPartyRead", "EnterpriseFiscalPartyView", false},
		{"parties/save", "EnterpriseFiscalPartySave", "EnterpriseFiscalReceipt", true},
		{"parties/erase", "EnterpriseFiscalPartyErase", "EnterpriseFiscalReceipt", true},
		{"parties/draft", "EnterpriseFiscalPartyDraftRead", "EnterpriseFiscalPartyDraft", false},
		{"parties/choose", "EnterpriseFiscalPartyChoose", "EnterpriseFiscalReceipt", true},
		{"drafts/review", "EnterpriseFiscalReviewRequest", "EnterpriseFiscalReview", false},
		{"drafts/preview", "EnterpriseFiscalPreviewRequest", "EnterpriseFiscalPreview", false},
		{"drafts/goods-preview", "EnterpriseFiscalGoodsPreviewRequest", "EnterpriseFiscalGoodsPreview", false},
		{"drafts/create", "EnterpriseFiscalPrepare", "EnterpriseFiscalReceipt", true},
		{"journal/read", "EnterpriseFiscalJournalRequest", "EnterpriseFiscalJournalStatus", false},
		{"checkout/start", "EnterpriseFiscalCheckout", "EnterpriseFiscalLink", true},
		{"clients/list", "EnterpriseFiscalClientListRequest", "EnterpriseFiscalClientList", false},
		{"clients/grant", "EnterpriseFiscalClientGrant", "EnterpriseFiscalReceipt", true},
		{"clients/revoke", "EnterpriseFiscalClientRevoke", "EnterpriseFiscalReceipt", true},
		{"archive/list", "EnterpriseFiscalArchiveListRequest", "EnterpriseFiscalArchiveList", false},
		{"archive/open", "EnterpriseFiscalArchiveOpenRequest", "EnterpriseFiscalArchiveFile", false},
		{"archive/hold", "EnterpriseFiscalArchiveHold", "EnterpriseFiscalReceipt", true},
		{"accountant/income", "EnterpriseFiscalIncomeRequest", "EnterpriseFiscalIncomeStatement", false},
		{"accountant/ageing", "EnterpriseFiscalAgeingRequest", "EnterpriseFiscalAgeing", false},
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
			} else if strings.HasPrefix(route.path, "cash/") || route.path == "accountant/ageing" {
				want = "fin.payment.record"
			} else if route.path == "accountant/income" {
				want = "fiscal.ledger.read"
			} else if strings.HasPrefix(route.path, "archive/") {
				want = "fiscal.document.read"
				if route.write {
					want = "fiscal.document.approve"
				}
			}
			raw, err := json.Marshal(op.Extensions["x-abastevo-organization"])
			if err != nil || json.Unmarshal(raw, &guard) != nil || !guard.CompanyOnly || guard.Fresh != (route.write || route.path == "clients/list") || guard.Write != route.write || guard.Permission != want ||
				guard.Success != 200 || guard.Revision == nil || *guard.Revision != (route.path == "cash/record" || route.path == "cash/schedule") || !op.RequestBody.Value.Required {
				t.Fatal("unexpected organization guard", guard)
			}
			if extra, err := json.Marshal(op.Extensions["x-abastevo-additional-permissions"]); route.path == "drafts/create" && (err != nil || string(extra) != `["fiscal.document.prepare"]`) {
				t.Fatal("the contract hides the permission to prepare")
			} else if route.path == "accountant/ageing" && string(extra) != `["fiscal.ledger.manage"]` {
				t.Fatal("the contract hides the permission of the journal")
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

func fiscalPrivatePreview(t *testing.T, action string) *openapi3.Operation {
	t.Helper()
	doc := loadSpec(t)
	item := doc.Paths.Value("/v1/orgs/{org_id}/fiscal/" + action)
	if item == nil || item.Post == nil || grants.RequiredScope(action) != "" {
		t.Fatal("missing private preview, or exposed to machine clients")
	}
	op := item.Post
	extra, err := json.Marshal(op.Extensions["x-abastevo-additional-permissions"])
	if err != nil || string(extra) != `["org.legal_entity.manage"]` || op.Responses.Value("403") == nil {
		t.Fatal("missing secondary organization permission")
	}
	return op
}

func checkPreviewSchema(t *testing.T, media *openapi3.MediaType, allowed, rejected map[string][]any) map[string]any {
	type obj = map[string]any
	t.Helper()
	var sample obj
	raw, err := json.Marshal(media.Example)
	if err != nil || json.Unmarshal(raw, &sample) != nil || media.Schema.Value.VisitJSON(sample) != nil {
		t.Fatal("invalid preview example")
	}
	validate := func(field string, input obj, valid bool) {
		t.Helper()
		if (media.Schema.Value.VisitJSON(input) == nil) != valid {
			t.Errorf("preview property %s expected valid=%v", field, valid)
		}
	}
	for field := range sample {
		bad := maps.Clone(sample)
		delete(bad, field)
		validate(field, bad, false)
		bad[field] = nil
		validate(field, bad, false)
	}
	for valid, fields := range map[bool]map[string][]any{true: allowed, false: rejected} {
		for field, choices := range fields {
			for _, v := range choices {
				changed := maps.Clone(sample)
				changed[field] = v
				validate(field, changed, valid)
			}
		}
	}
	return sample
}

func TestFiscalPreviewContract(t *testing.T) {
	op := fiscalPrivatePreview(t, "drafts/preview")
	type obj = map[string]any
	request := op.RequestBody.Value.Content.Get("application/json")
	checkPreviewSchema(t, request, map[string][]any{
		"simples_basis_points": {float64(0), float64(9999)}, "series": {float64(49999)},
		"number": {float64(999999999999999)}, "nbs": {"123456789"}, "buyer_street": {"Rua São José"},
	}, map[string][]any{
		"amount_centavos": {float64(1)}, "provider_cnpj": {"ZZTEST00000101"}, "xml": {"<DPS/>"},
		"entity_revision": {float64(0)}, "establishment_revision": {float64(-1)},
		"competence": {"2026-10-31", "2026-11-31", "2027-03-01", "2100-01-01"}, "regime": {"MEI"},
		"issued_at": {"2026-11-15T12:00:00Z", "2026-11-15T12:00:00.000-04:00", "2026-11-15T24:00:00-04:00"},
		"profile":   {""}, "provider_city": {"1234567"}, "service_city": {"1234567"},
		"issue_city": {"1234567"}, "buyer_city": {"1234567"}, "variant": {map[string]any{}, nil}, "service_code": {"990001", "000000"},
		"series": {float64(0), float64(50000)}, "number": {float64(0), float64(1000000000000000)},
		"simples_basis_points": {float64(-1), float64(10000), "0"},
		"provider_im":          {strings.Repeat("1", 16)}, "municipal_code": {"000", "01"},
		"description": {"", " a", "a ", "a\nb", strings.Repeat("x", 2001)}, "buyer_cnpj": {"zztest00000292", "00000000000000", ""},
		"buyer_postal_code": {"00000000", "7000000"}, "buyer_street": {"東京"}, "buyer_number": {""}, "buyer_district": {" "},
		"nbs": {"000000000"}, "cst": {"000"}, "operation": {"012345"}, "classification": {"000001"},
	})
	// B-BR-FIS-104. The group is optional up to the last day before the duty.
	for day, valid := range map[string]bool{"2026-12-31": true, "2027-01-01": true, "2027-02-28": true, "2027-02-29": false, "2027-03-01": false, "2027-10-01": false} {
		var plain obj
		raw, err := json.Marshal(request.Example)
		if err != nil || json.Unmarshal(raw, &plain) != nil || plain["operation"] != "" {
			t.Fatal("missing plain example")
		}
		plain["competence"], plain["issued_at"] = day, "2027-12-31T09:00:00-04:00"
		if (request.Schema.Value.VisitJSON(plain) == nil) != valid {
			t.Error("unexpected RTC window", day)
		}
	}
	var rtc obj
	raw, err := json.Marshal(request.Example)
	if err != nil || json.Unmarshal(raw, &rtc) != nil {
		t.Fatal("missing preview example")
	}
	maps.Copy(rtc, obj{"competence": "2028-02-29", "issued_at": "2028-02-29T09:00:00-04:00", "operation": "012345", "nbs": "123456789", "classification": "000001", "cst": "000"})
	if request.Schema.Value.VisitJSON(rtc) != nil {
		t.Fatal("valid rehearsal with RTC refused")
	}
	for _, field := range []string{"operation", "nbs", "classification", "cst"} {
		bad := maps.Clone(rtc)
		bad[field] = ""
		if request.Schema.Value.VisitJSON(bad) == nil {
			t.Error("incomplete RTC accepted", field)
		}
	}
	// B-BR-FIS-264. The wider profile and its object only exist together.
	var wide obj
	if json.Unmarshal(raw, &wide) != nil {
		t.Fatal("missing preview example")
	}
	maps.Copy(wide, obj{"profile": "DOMESTIC_SIMPLES_SERVICE_V1", "buyer_cnpj": "", "buyer_city": "3550308",
		"variant": obj{"buyer_cpf": "52998224725", "iss_withheld_basis_points": float64(0), "unconditional_discount_centavos": float64(1)}})
	if request.Schema.Value.VisitJSON(wide) != nil {
		t.Fatal("valid variant refused")
	}
	for name, change := range map[string]obj{
		"ordinary profile": {"profile": "DOMESTIC_B2B_SIMPLIFIED"}, "no profile": {"profile": ""}, "null": {"variant": nil},
		"empty":    {"variant": obj{}},
		"part":     {"variant": obj{"buyer_cpf": "52998224725"}},
		"rate":     {"variant": obj{"buyer_cpf": "", "iss_withheld_basis_points": float64(501), "unconditional_discount_centavos": float64(0)}},
		"negative": {"variant": obj{"buyer_cpf": "", "iss_withheld_basis_points": float64(0), "unconditional_discount_centavos": float64(-1)}},
		"dotted":   {"variant": obj{"buyer_cpf": "529.982.247-25", "iss_withheld_basis_points": float64(0), "unconditional_discount_centavos": float64(0)}},
		"extra":    {"variant": obj{"buyer_cpf": "", "iss_withheld_basis_points": float64(201), "unconditional_discount_centavos": float64(0), "iss_centavos": float64(1)}},
	} {
		bad := maps.Clone(wide)
		maps.Copy(bad, change)
		if request.Schema.Value.VisitJSON(bad) == nil {
			t.Error("unexpected variant accepted", name)
		}
	}
	delete(wide, "variant")
	if request.Schema.Value.VisitJSON(wide) == nil {
		t.Error("wider profile accepted without its object")
	}
	checkPreviewSchema(t, op.Responses.Value("200").Value.Content.Get("application/json"), nil, map[string][]any{
		"issuance": {"AUTHORIZED"}, "environment": {float64(1), "2"}, "layout": {"1.01"},
		"signed": {true}, "reserved": {true}, "xml": {"", "<other/>"}, "sha256": {strings.Repeat("A", 64), strings.Repeat("0", 63)},
		"amount_centavos": {float64(0)}, "protocol": {"fixture"},
	})
}

func decodeFiscalPreview(t *testing.T, media *openapi3.MediaType, dst any) {
	t.Helper()
	raw, err := json.Marshal(media.Example)
	if err != nil || httpapi.DecodeJSON(raw, dst) != nil {
		t.Fatal("preview example incompatible with server DTO")
	}
	rendered, err := json.Marshal(dst)
	// Inputs are read-only. Their JSON diagnostic must redact the
	// entire payload. Only the response has an outbound wire format.
	var redacted string
	switch dst.(type) {
	case *fiscal.DPSPreviewRequest:
		redacted = `"[private DPS preview]"`
	case *fiscal.GoodsPreviewRequest:
		redacted = `"[private goods preview]"`
	}
	if redacted != "" {
		if err != nil || string(rendered) != redacted {
			t.Fatal("unredacted preview DTO")
		}
		rendered = raw
	}
	var body map[string]any
	if err != nil || json.Unmarshal(rendered, &body) != nil || media.Schema.Value.VisitJSON(body) != nil {
		t.Fatal("preview DTO drift")
	}
}

// B-BR-FIS-027. Rebuild the example with the same transient snapshot and
// unsigned serializer as the server. Never log an input or the document.
func TestFiscalPreviewExampleMatchesSerializer(t *testing.T) {
	op := fiscalPrivatePreview(t, "drafts/preview")
	var in fiscal.DPSPreviewRequest
	var out fiscal.DPSPreview
	decodeFiscalPreview(t, op.RequestBody.Value.Content.Get("application/json"), &in)
	decodeFiscalPreview(t, op.Responses.Value("200").Value.Content.Get("application/json"), &out)
	provider := fiscal.Provider{
		EntityID: out.EntityID, EntityRevision: out.EntityRevision,
		EstablishmentID: out.EstablishmentID, EstablishmentRevision: out.EstablishmentRevision,
		CNPJ: "ZZTEST00000101", City: "5107925",
	}
	row := fiscal.ServiceReview{DraftID: out.DraftID, SaleID: out.SaleID, Amount: out.Amount, Day: out.Day, Issuance: out.Issuance}
	snapshot, err := in.Snapshot(provider, row, time.Date(2026, 12, 28, 16, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal("synthetic service and declaration disagree")
	}
	xml, err := nfse.PrepareDPS(snapshot)
	if err != nil || string(xml) != out.XML {
		t.Fatal("preview example differs from unsigned server output")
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
	facts := obj{"draft_id": id, "regime": "SIMPLES_ME_EPP", "competence": "2026-11-01", "provider_city": "5107925", "service_city": "5107925", "service_code": "010101"}
	check("ReviewRequest", true, facts)
	for field, values := range map[string][]any{
		"competence": {"1999-12-31", "2100-01-01", "2026-0,-29"},
		"regime":     {"ME", nil}, "provider_city": {"0000000", "123456"},
		"service_city": {"0000000", "510792A"}, "service_code": {"000000", float64(10101)},
		"amount_centavos": {float64(1)}, "operation_id": {id},
	} {
		for _, v := range values {
			bad := maps.Clone(facts)
			bad[field] = v
			check("ReviewRequest", false, bad)
		}
	}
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
	fix := obj{"operation_id": "7b0e2a54-0000-4000-8000-000000002303", "schema_version": float64(1), "kind": "CORRECTION", "corrects_id": id,
		"quantity_delta_milli": float64(0), "value_delta_centavos": float64(-9000), "expected_revision": float64(2)}
	check("Post", true, fix) // An older client sends no reviewed state.
	fix["expected_acquired_quantity_milli"] = float64(100000)
	check("Post", false, fix)
	fix["expected_acquired_value_centavos"] = float64(10000)
	check("Post", true, fix)
	for _, field := range []string{"expected_acquired_quantity_milli", "expected_acquired_value_centavos"} {
		for _, v := range []any{nil, float64(0), float64(-1), 1.5, "1", float64(1e12 + 1)} {
			bad := maps.Clone(fix)
			bad[field] = v
			check("Post", false, bad)
		}
	}
	check("Post", false, obj{"operation_id": "7b0e2a54-0000-4000-8000-000000002304", "schema_version": float64(1), "kind": "EXPENSE", "amount_centavos": float64(1),
		"expected_acquired_quantity_milli": float64(1), "expected_acquired_value_centavos": float64(1)})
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
	entry := obj{
		"operation_id": id, "kind": "SALE", "sku": "X1", "unit": "UN", "original_id": "",
		"quantity_delta_milli": float64(-1000), "value_delta_centavos": float64(-50),
		"revenue_centavos": float64(90), "cost_centavos": float64(50),
		"expense_centavos": float64(0), "adjustment_centavos": float64(0), "recorded_at": "2027-01-01T00:00:00Z",
	}
	page["entries"] = []any{entry}
	check("Overview", true, page)
	for _, model := range []string{"55", "65", "NFSE"} {
		if model == "NFSE" {
			entry["kind"], entry["sku"], entry["unit"] = "SERVICE", "", ""
			entry["quantity_delta_milli"], entry["value_delta_centavos"], entry["cost_centavos"] = float64(0), float64(0), float64(0)
		}
		entry["draft_model"] = model
		check("Overview", true, page)
		entry["corrected"] = true
		check("Overview", true, page)
		delete(entry, "draft_model")
		check("Overview", true, page)
		delete(entry, "corrected")
	}
	for key, invalid := range map[string][]any{
		"corrected":   {false, nil, "true", float64(1)},
		"draft_model": {nil, "", float64(55), "57", "nfse", true},
	} {
		for _, value := range invalid {
			entry[key] = value
			check("Overview", false, page)
		}
		delete(entry, key)
	}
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
	// B-BR-FIS-036. Statement observations are inputs only. Every READY
	// result identifies one active unmatched flow, never a prior match.
	line := obj{"reference": "TEST-1", "direction": "OUT", "amount_centavos": float64(450)}
	reviewed := maps.Clone(line)
	reviewed["entry_id"], reviewed["original_id"], reviewed["revision"] = entry, original, float64(2)
	compare := obj{"lines": []any{line}}
	reconcile := obj{"schema_version": float64(1), "operation_id": operation, "lines": []any{reviewed}}
	for name, row := range map[string]obj{"CompareLine": line, "ReconcileLine": reviewed} {
		closed(name, row)
		for field, bad := range map[string][]any{
			"reference":       {"short", "ABC12", "test-1", "-FIRST", "TEST 1", strings.Repeat("X", 65)},
			"amount_centavos": {float64(0), 0.5, float64(1000000000001), "450"},
			"direction":       {"", "CASH"}, "operation_id": {operation}, "kind": {"MATCH"},
			"entry_id": {strings.ToUpper(entry)}, "original_id": {""},
			"revision": {float64(0), 1.5, float64(9007199254740992), "2"},
		} {
			for _, value := range bad {
				check(name, false, change(row, field, value))
			}
		}
		check(name, true, change(row, "reference", strings.Repeat("A", 64)))
		check(name, true, change(row, "amount_centavos", float64(1e12)))
	}
	check("CompareRequest", false, change(compare, "lines", []any{reviewed}))
	check("Reconcile", false, change(reconcile, "lines", []any{line}))
	check("Reconcile", false, change(reconcile, "schema_version", float64(2)))
	check("Reconcile", false, change(reconcile, "operation_id", "not-a-uuid"))
	for name, body := range map[string]obj{"CompareRequest": compare, "Reconcile": reconcile} {
		closed(name, body)
		check(name, false, change(body, "revision", float64(2)))
		row := body["lines"].([]any)[0].(obj)
		for _, invalid := range []any{[]any{}, []any{nil}, []any{row, row}, row} {
			check(name, false, change(body, "lines", invalid))
		}
		// Several payments can belong to the same reviewed entry.
		rows := make([]any, 21)
		for i := range rows {
			next := change(row, "reference", fmt.Sprintf("TEST-%02d", i))
			if name == "Reconcile" {
				next["original_id"] = fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", 2400+i)
			}
			rows[i] = next
		}
		check(name, true, change(body, "lines", rows[:20]))
		check(name, false, change(body, "lines", rows))
	}
	unresolved := obj{"status": "UNRESOLVED"}
	ready := obj{"status": "READY", "item": item, "event": event}
	closed("CompareResult", unresolved)
	closed("CompareResult", ready)
	for _, row := range []obj{unresolved, ready} {
		check("CompareResult", false, change(row, "reference", "TEST-1"))
		check("CompareResult", false, change(row, "status", "REVERSED"))
	}
	for _, field := range []string{"item", "event"} {
		check("CompareResult", false, change(unresolved, field, ready[field]))
	}
	check("CompareResult", false, change(ready, "status", "UNRESOLVED"))
	check("CompareResult", false, change(ready, "item", change(item, "unmatched", float64(0))))
	check("CompareResult", true, obj{"status": "READY", "item": change(overpaid, "revision", float64(4)),
		"event": change(change(event, "kind", "REFUND"), "direction", "IN")})
	for _, bad := range []obj{
		change(event, "matched", true), change(event, "reversed", true),
		change(event, "reference", "TEST-1"), change(event, "reference_digest", "private"),
		change(change(event, "kind", "MATCH"), "original_id", operation),
		change(change(event, "kind", "REVERSE"), "original_id", operation),
	} {
		check("CompareResult", false, change(ready, "event", bad))
	}
	closed("Compare", obj{"items": []any{ready, unresolved}})
	results := make([]any, 21)
	for i := range results {
		results[i] = unresolved
	}
	for _, size := range []int{0, 1, 20, 21} {
		check("Compare", size == 1 || size == 20, obj{"items": results[:size]})
	}
	overview := obj{
		"month": "2027-01", "items": []any{item}, "more": false, "next_cursor": "",
		"receivable_centavos": "0", "payable_centavos": "450", "inflow_centavos": "0",
		"outflow_centavos": "450", "net_centavos": "-450", "unmatched": float64(1),
	}
	history := obj{"item": item, "events": []any{event}, "more": false, "next_cursor": ""}
	agendaRow := obj{"entry_id": entry, "kind": "PURCHASE", "sku": "X1", "direction": "OUT", "number": float64(2), "due_date": "2027-02-10", "balance_centavos": float64(450), "state": "UPCOMING"}
	agenda := obj{"period": "2027-02", "today": "2027-01-10", "items": []any{agendaRow}, "receivable_centavos": "0", "payable_centavos": "450", "more": false, "next_cursor": ""}
	for name, body := range map[string]obj{"Overview": overview, "History": history, "Agenda": agenda} {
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
	// B-BR-FIS-020 and 021. Plans have an independent revision and
	// remain visible after source corrections with cancelled lines.
	{
		closed("TermsRequest", obj{"entry_id": entry})
		check("TermsRequest", false, obj{"entry_id": entry, "cursor": ""})
		line := obj{"due_date": "2027-02-10", "amount_centavos": float64(900)}
		closed("ScheduleLine", line)
		schedule := obj{"schema_version": float64(1), "operation_id": operation, "entry_id": entry, "revision": float64(2), "schedule_revision": float64(0), "installments": []any{line}}
		closed("Schedule", schedule)
		check("Schedule", true, change(change(schedule, "schedule_revision", float64(1)), "installments", []any{}))
		check("Schedule", true, change(schedule, "schedule_revision", float64(9007199254740991)))
		for key, invalid := range map[string][]any{
			"entry_id": {strings.ToUpper(entry)}, "operation_id": {"x"}, "schema_version": {float64(2)},
			"revision":          {float64(0), float64(9007199254740992)},
			"schedule_revision": {float64(-1), 1.5, "1", float64(9007199254740992)},
			"installments":      {[]any{nil}, []any{line, line}, []any{change(line, "number", float64(1))}},
		} {
			for _, v := range invalid {
				check("Schedule", false, change(schedule, key, v))
			}
		}
		for _, date := range []string{"2000-01-01", "2000-02-29", "2028-02-29", "2099-12-31"} {
			check("ScheduleLine", true, change(line, "due_date", date))
		}
		for _, date := range []string{"", "1999-12-31", "2100-01-01", "2027-00-01", "2027-02-29", "2028-02-30", "2027-04-31", "2027-01-00", "2027-2-01", "2027-02-01T00:00:00Z"} {
			check("ScheduleLine", false, change(line, "due_date", date))
		}
		for _, amount := range []any{float64(0), float64(-1), float64(1000000000001), 0.5, "100"} {
			check("ScheduleLine", false, change(line, "amount_centavos", amount))
		}
		var lines []any
		for i := range 61 {
			lines = append(lines, change(line, "due_date", time.Date(2027, 1, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)))
		}
		check("Schedule", true, change(schedule, "installments", lines[:60]))
		check("Schedule", false, change(schedule, "installments", lines))
		row := maps.Clone(line)
		row["number"], row["paid_centavos"], row["balance_centavos"], row["state"] = float64(1), float64(450), float64(450), "UPCOMING"
		closed("Installment", row)
		for _, n := range []float64{0, 61} {
			check("Installment", false, change(row, "number", n))
		}
		for _, state := range []string{"OVERDUE", "TODAY", "UPCOMING"} {
			check("Installment", true, change(row, "state", state))
		}
		paid := change(change(change(row, "state", "PAID"), "paid_centavos", float64(900)), "balance_centavos", float64(0))
		cancelled := change(change(paid, "state", "CANCELLED"), "paid_centavos", float64(0))
		check("Installment", true, paid)
		check("Installment", true, cancelled)
		check("Installment", false, change(paid, "balance_centavos", float64(1)))
		check("Installment", false, change(cancelled, "paid_centavos", float64(1)))
		check("Installment", false, change(row, "state", "UNDATED"))
		terms := obj{"item": item, "schedule_revision": float64(1), "today": "2027-01-10", "installments": []any{row}}
		closed("Terms", terms)
		check("Terms", false, change(terms, "today", "2100-01-01"))
		check("Terms", false, change(terms, "schedule_revision", float64(0)))
		noLines := change(terms, "installments", []any{})
		check("Terms", true, noLines)
		check("Terms", true, change(noLines, "schedule_revision", float64(0)))
		check("Terms", true, change(change(terms, "item", overpaid), "installments", []any{cancelled}))
		check("Terms", false, change(terms, "item", overpaid))
		check("Terms", false, change(terms, "installments", []any{cancelled}))
	}
	// B-BR-FIS-022. Only undated refunds may reverse the cash direction.
	{
		closed("AgendaRequest", obj{"period": "OVERDUE"})
		for _, period := range []string{"OVERDUE", "UNDATED", "2000-01", "2099-12"} {
			check("AgendaRequest", true, obj{"period": period, "cursor": ""})
		}
		for _, period := range []string{"overdue", "TODAY", "2027-1", "2100-01", "2027-13", ""} {
			check("AgendaRequest", false, obj{"period": period})
		}
		for _, cursor := range []any{nil, strings.Repeat("x", 2049)} {
			check("AgendaRequest", false, obj{"period": "UNDATED", "cursor": cursor})
		}
		closed("AgendaItem", agendaRow)
		for key, invalid := range map[string][]any{"due_date": {"", "2027-04-31"}, "number": {float64(0), float64(61)}, "sku": {""}, "direction": {"IN"}, "state": {"CANCELLED", "PAID", "UNDATED"}, "balance_centavos": {float64(0)}} {
			for _, v := range invalid {
				check("AgendaItem", false, change(agendaRow, key, v))
			}
		}
		undated := maps.Clone(agendaRow)
		undated["number"], undated["due_date"], undated["state"], undated["direction"] = float64(0), "", "UNDATED", "IN"
		closed("AgendaItem", undated)
		check("AgendaItem", false, change(undated, "due_date", "2027-02-10"))
		check("AgendaItem", false, change(undated, "number", float64(1)))
		check("Agenda", true, change(change(agenda, "period", "UNDATED"), "items", []any{undated}))
		check("Agenda", false, change(agenda, "items", []any{undated}))
		check("Agenda", false, change(agenda, "period", "UNDATED"))
		check("Agenda", false, change(agenda, "period", "OVERDUE"))
		check("Agenda", true, change(change(agenda, "period", "OVERDUE"), "items", []any{change(change(agendaRow, "state", "OVERDUE"), "due_date", "2027-01-01")}))
		check("Agenda", false, change(agenda, "payable_centavos", "-1"))
		check("Agenda", false, change(agenda, "receivable_centavos", "01"))
		check("Agenda", false, change(agenda, "today", "2027-02-29"))
	}
}

// The two selected payments share a reviewed revision on a corrected
// purchase, even though their historical cash directions are opposite.
func TestFiscalStatementExamples(t *testing.T) {
	doc := loadSpec(t)
	type request struct {
		Version   int                    `json:"schema_version"`
		Operation string                 `json:"operation_id"`
		Lines     []fiscal.StatementLine `json:"lines"`
	}
	var compare, reconcile request
	var review fiscal.StatementReview
	for action, target := range map[string]*request{"compare": &compare, "reconcile": &reconcile} {
		path := doc.Paths.Value("/v1/orgs/{org_id}/fiscal/cash/" + action)
		if path == nil || path.Post == nil {
			t.Fatal("missing private statement operation", action)
		}
		op := path.Post
		extra, _ := json.Marshal(op.Extensions["x-abastevo-additional-permissions"])
		limit, _ := json.Marshal(op.RequestBody.Value.Extensions["x-max-bytes"])
		if string(extra) != `["fiscal.ledger.manage"]` || string(limit) != "8192" {
			t.Fatal("missing fiscal permission or statement limit")
		}
		b, err := json.Marshal(op.RequestBody.Value.Content.Get("application/json").Example)
		if err != nil || len(b) > grants.MaxBody || httpapi.DecodeJSON(b, target) != nil || !fiscal.ValidStatement(target.Lines, action == "reconcile") {
			t.Fatal("statement example incompatible with server", action)
		}
		if action == "compare" {
			media := op.Responses.Value("200").Value.Content.Get("application/json")
			b, err = json.Marshal(media.Example)
			if err != nil || httpapi.DecodeJSON(b, &review) != nil || len(review.Items) != len(compare.Lines) {
				t.Fatal("invalid comparison response")
			}
			var body map[string]any
			b, err = json.Marshal(review)
			if err != nil || json.Unmarshal(b, &body) != nil || media.Schema.Value.VisitJSON(body) != nil {
				t.Fatal("server response shape drift")
			}
		}
	}
	var rows []cash.Observation
	for i, result := range review.Items {
		if result.Status == "UNRESOLVED" {
			continue
		}
		if result.Item == nil || result.Event == nil || len(rows) >= len(reconcile.Lines) {
			t.Fatal("missing comparison evidence")
		}
		item, event := result.Item, result.Event
		line := compare.Lines[i]
		line.EntryID, line.OriginalID, line.Revision = item.EntryID, event.ID, item.Revision
		if line != reconcile.Lines[len(rows)] {
			t.Fatal("reconciliation differs from the ordered comparison")
		}
		account := cash.Account{Kind: item.Kind, Face: item.Face, Paid: item.Paid, Revision: item.Revision, Unmatched: item.Unmatched, Corrected: item.Due == 0}
		position, err := account.Position()
		if err != nil || position.Balance != item.Balance || position.State != item.State || position.Direction != item.Direction {
			t.Fatal("example position disagrees with cash ledger")
		}
		// Distinct synthetic digests stand in for the server-side scoped lookup.
		digest := fmt.Sprintf("%064x", i+1)
		original := cash.Event{Kind: event.Kind, Method: event.Method, Direction: event.Direction, Amount: event.Amount, Digest: digest, Matched: event.Matched, Reversed: event.Reversed}
		rows = append(rows, cash.Observation{EntryID: item.EntryID, OriginalID: event.ID, Account: account,
			Command: cash.Command{Kind: "MATCH", Direction: line.Direction, Amount: line.Amount, Digest: digest, Revision: line.Revision, Original: &original}})
	}
	plan, err := cash.PlanMatches(rows)
	if err != nil || len(plan) != 2 || len(reconcile.Lines) != 2 || plan[0].Revision != 4 || plan[1].Revision != 5 ||
		rows[0].EntryID != rows[1].EntryID || rows[0].Account.Paid != plan[0].Event.Amount-plan[1].Event.Amount {
		t.Fatal("statement example lost the shared revision, refund or net paid amount")
	}
}

// Use the actual wire structs and domain allocation to keep the three
// schedule examples consistent as terms and agenda projections evolve.
func TestFiscalScheduleAllocationExamples(t *testing.T) {
	doc := loadSpec(t)
	decode := func(action string, request bool, dst any) {
		t.Helper()
		op := doc.Paths.Value("/v1/orgs/{org_id}/fiscal/cash/" + action).Post
		content := op.Responses.Value("200").Value.Content
		if request {
			content = op.RequestBody.Value.Content
		}
		media := content.Get("application/json")
		raw, err := json.Marshal(media.Example)
		if err != nil || json.Unmarshal(raw, dst) != nil {
			t.Fatal("example incompatible with server DTO", action)
		}
		roundTrip, err := json.Marshal(dst)
		var body map[string]any
		if err != nil || json.Unmarshal(roundTrip, &body) != nil || media.Schema.Value.VisitJSON(body) != nil {
			t.Fatal("server DTO drift", action)
		}
	}
	var command struct {
		fiscal.ScheduleInput
		SchemaVersion int    `json:"schema_version"`
		OperationID   string `json:"operation_id"`
		Revision      int64  `json:"revision"`
	}
	var terms fiscal.Terms
	var agenda fiscal.Agenda
	decode("schedule", true, &command)
	decode("terms", false, &terms)
	decode("agenda", false, &agenda)
	lines, err := schedule.Allocate(terms.Item.Face, terms.Item.Paid, false, terms.Today, command.Installments)
	if err != nil || !slices.Equal(lines, terms.Installments) || command.EntryID != terms.Item.EntryID || command.Revision != terms.Item.Revision || command.RevisionOfTerms+1 != terms.Revision {
		t.Fatal("schedule and allocation disagree")
	}
	if len(agenda.Items) != 1 || len(lines) != 2 || agenda.Items[0].Balance != lines[1].Balance || agenda.Items[0].EntryID != terms.Item.EntryID {
		t.Fatal("agenda omitted the outstanding installment")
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
	scopes := []any{"ledger.read", "ledger.write", "cash.read", "cash.write", "schedule.read", "schedule.write"}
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
	// Accept all subsets, including legacy grants and schedule-only clients.
	// No write scope implies read access.
	for mask := 1; mask < 1<<len(scopes); mask++ {
		var input []any
		var names []string
		for i, scope := range scopes {
			if mask&(1<<i) != 0 {
				input = append(input, scope)
				names = append(names, scope.(string))
			}
		}
		if !grants.ValidGrant(names, 30) {
			t.Fatalf("server rejected independent scopes %v", names)
		}
		check("Grant", true, change(grant, "scopes", input))
		check("", true, change(client, "scopes", input))
	}
	for _, invalid := range []any{
		[]any{}, []any{"ledger.read", "ledger.read"}, []any{"cash"}, []any{"*"}, []any{"cash.write", nil}, "ledger.read",
		[]any{"schedule.read", "schedule.read"}, []any{"schedule.*"}, []any{"cash.schedule"}, []any{"schedule"},
		append(slices.Clone(scopes), "schedule.write"),
	} {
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
