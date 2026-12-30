package adapters

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
)

func TestNFePrivateSource(t *testing.T) {
	s := nfeSource{CNPJ: "private issuer", Name: "private company", XML: []byte("private xml")}
	s.Approval = NFeApproval{OperationID: "private approval", ReviewerID: "private reviewer", Lot: 40}
	s.Product = app.Product{SKU: "private sku", Profile: &product.Profile{Description: "private item", NCM: "94033000"}, NCMReference: &product.NCMReference{Edition: "private edition", Listed: true}, Draft: &app.GoodsDraft{SaleID: "private sale", Amount: 5678}}
	// Refuse a private codec that silently loses any new preview field.
	val := reflect.ValueOf(&s.Input).Elem()
	for i := 0; i < val.NumField(); i++ {
		field := val.Field(i)
		if !field.CanSet() {
			continue
		}
		switch field.Kind() {
		case reflect.String:
			field.SetString(fmt.Sprintf("private field %d", i))
		case reflect.Int, reflect.Int64:
			field.SetInt(int64(i + 1))
		default:
			t.Fatal("new input type needs review")
		}
	}
	raw, err := s.privateBytes()
	var recovered nfeSource
	if err != nil || json.Unmarshal(raw, &recovered) != nil || !reflect.DeepEqual(s, recovered) {
		t.Fatal("lost frozen fields")
	}
	initial := s.binding("org", "member", "actor")
	if initial == s.binding("other", "member", "actor") || initial == s.binding("org", "other", "actor") || initial == s.binding("org", "member", "other") {
		t.Fatal("incomplete binding")
	}
	recovered.Product.NCMReference.Edition += "changed"
	if initial == recovered.binding("org", "member", "actor") {
		t.Fatal("omitted NCM revision")
	}
	for _, data := range []any{s, s.Approval, s.Input, nfeJob{source: s, signed: []byte("private proof")}, NFeWorker{LeafDER: []byte("private leaf")}} {
		out, e := json.Marshal(data)
		redacted := fmt.Sprintf("%#v", data)
		if e != nil || !strings.HasPrefix(redacted, "[private ") || !strings.HasSuffix(redacted, "]") ||
			fmt.Sprintf("%+v", data) != redacted || string(out) != strconv.Quote(redacted) {
			t.Fatal("sensitive diagnostics")
		}
	}
}

// The sealed v1 record, its audit hash and the issuer key survive in the
// journal. Pin every byte so that a later preview option cannot rewrite an
// existing reservation or make its recovery fail.
func TestNFePrivateSourceFrozenV1(t *testing.T) {
	s := nfeSource{CNPJ: "ZZTEST00000101", Name: "Teste & Cia", XML: []byte("<NFe/>"),
		Approval: NFeApproval{OperationID: "op", ReviewerID: "rev", PreviewHash: "ph", LeafHash: "lh", FirstNumber: 7, FirstLot: 41, Lot: 42, Expires: 1800000000},
		Input: app.GoodsPreviewInput{DraftID: "d", SaleID: "s", EntityID: "e", EntityRevision: 1, EstablishmentID: "p", EstablishmentRevision: 2, ProductRevision: 3,
			SKU: "MESA-01", Model: "55", Scenario: "SIMPLES_RESALE_CASH_2026", IssuedAt: "2026-12-22T11:00:00-04:00", Series: 1, Number: 8, NumericCode: "48261537",
			IssuerIE: "000000001", IssuerPostalCode: "78890000", IssuerStreet: "Rua <A>", IssuerNumber: "1", IssuerDistrict: "Centro",
			BuyerCNPJ: "ZZBUYER0000140", BuyerPostalCode: "78890001", BuyerStreet: "Rua B", BuyerNumber: "2", BuyerDistrict: "Sul"},
		Product: app.Product{SKU: "MESA-01", Unit: "UN", Revision: 3, Status: "DECLARED", Issuance: "BLOCKED",
			Profile:      &product.Profile{Description: "Mesa", NCM: "94033000", Origin: "0", GTIN: "SEM GTIN"},
			NCMReference: &product.NCMReference{Edition: "2026", Listed: true},
			Draft:        &app.GoodsDraft{DraftID: "d", SaleID: "s", Model: "55", Quantity: 1250, Amount: 2561}}}
	raw, err := s.privateBytes()
	if err != nil || string(raw) != frozenNFeSourceV1 {
		t.Fatal("sealed v1 record changed")
	}
	if s.binding("org", "member", "actor") != "74147dc7244a5954315f65064a106b9c1d7fdb0b291bef914735ba169476972e" || s.issuer() != "07951a1a1ae1ade185fd3adc04fe61d1e739f39d2a5ac77cc6903ae87f654834" {
		t.Fatal("audit binding or issuer key changed")
	}
	var recovered nfeSource
	if json.Unmarshal([]byte(frozenNFeSourceV1), &recovered) != nil || !reflect.DeepEqual(s, recovered) {
		t.Fatal("existing v1 record is no longer recoverable")
	}
}

// B-BR-FIS-123. A successor names its predecessor inside the sealed and
// audited record. The key is absent from every first attempt.
func TestSuccessorIsBound(t *testing.T) {
	first, second := nfeSource{}, nfeSource{Approval: NFeApproval{Supersedes: "a0000000-0000-4000-8000-000000000003"}}
	one, _ := first.privateBytes()
	two, _ := second.privateBytes()
	var back nfeSource
	if strings.Contains(string(one), "Supersedes") || json.Unmarshal(two, &back) != nil || back.Approval != second.Approval ||
		first.binding("o", "m", "a") == second.binding("o", "m", "a") {
		t.Fatal("NF-e predecessor not bound")
	}
	service, next := dpsSource{}, dpsSource{Approval: DPSApproval{Supersedes: second.Approval.Supersedes}}
	one, _ = service.privateBytes()
	two, _ = next.privateBytes()
	var stored dpsSource
	if strings.Contains(string(one), "Supersedes") || json.Unmarshal(two, &stored) != nil || stored.Approval != next.Approval ||
		service.binding("o", "m", "a") == next.binding("o", "m", "a") {
		t.Fatal("DPS predecessor not bound")
	}
}

// B-BR-FIS-126. A report with missing rows is refused, never rounded.
func TestSeriesAccount(t *testing.T) {
	s, err := series("site", 1, 7, 11, 5, 2, 2, []int64{8, 9})
	if err != nil || s.Open != 1 || s.Reserved != s.Used+s.Open+s.Unused {
		t.Fatal("complete series", err)
	}
	if s, err = series("site", 1, 7, 6, 0, 0, 0, nil); err != nil || s.Open != 0 {
		t.Fatal("series without a number", err)
	}
	for _, bad := range [][5]int64{{7, 11, 4, 0, 0}, {7, 11, 6, 0, 0}, {7, 11, 5, 4, 2}} {
		if _, err := series("site", 1, bad[0], bad[1], bad[2], bad[3], bad[4], nil); err == nil {
			t.Error("incomplete series reported", bad)
		}
	}
}

const frozenNFeSourceV1 = `{"Approval":{"OperationID":"op","ReviewerID":"rev","PreviewHash":"ph","LeafHash":"lh","FirstNumber":7,"FirstLot":41,"Lot":42,"Expires":1800000000},"Input":{"draft_id":"d","sale_id":"s","legal_entity_id":"e","entity_revision":1,"establishment_id":"p","establishment_revision":2,"product_revision":3,"sku":"MESA-01","model":"55","scenario":"SIMPLES_RESALE_CASH_2026","issued_at":"2026-12-22T11:00:00-04:00","series":1,"number":8,"numeric_code":"48261537","issuer_ie":"000000001","issuer_postal_code":"78890000","issuer_street":"Rua \u003cA\u003e","issuer_number":"1","issuer_district":"Centro","buyer_cnpj":"ZZBUYER0000140","buyer_postal_code":"78890001","buyer_street":"Rua B","buyer_number":"2","buyer_district":"Sul"},"Product":{"sku":"MESA-01","unit":"UN","revision":3,"status":"DECLARED","issuance":"BLOCKED","profile":{"description":"Mesa","ncm":"94033000","origin":"0","gtin":"SEM GTIN","cest":""},"ncm_reference":{"edition":"2026","listed":true},"draft":{"draft_id":"d","sale_id":"s","model":"55","quantity_milli":1250,"amount_centavos":2561}},"CNPJ":"ZZTEST00000101","Name":"Teste \u0026 Cia","XML":"PE5GZS8+"}`

func TestNFeApprovalGuard(t *testing.T) {
	const actor = "a0000000-0000-4000-8000-000000000001"
	at := time.Unix(1800000000, 0)
	a := NFeApproval{OperationID: actor, ReviewerID: "a0000000-0000-4000-8000-000000000002", FirstNumber: 7, FirstLot: 41, Lot: 42, Expires: at.Unix() + 1, PreviewHash: nfeHash([]byte("preview")), LeafHash: nfeHash([]byte("leaf"))}
	if !a.valid(actor, 8, at) {
		t.Fatal("approved range")
	}
	for _, edit := range []func(*NFeApproval){
		func(a *NFeApproval) { a.OperationID = "" },
		func(a *NFeApproval) { a.ReviewerID = actor },
		func(a *NFeApproval) { a.FirstNumber = 9 },
		func(a *NFeApproval) { a.FirstLot = 43 },
		func(a *NFeApproval) { a.Lot = 0 },
		func(a *NFeApproval) { a.PreviewHash = "bad" },
		func(a *NFeApproval) { a.LeafHash = "" },
		func(a *NFeApproval) { a.Expires = at.Unix() },
		func(a *NFeApproval) { a.Supersedes = a.OperationID },
		func(a *NFeApproval) { a.Supersedes = "not an operation" },
	} {
		bad := a
		edit(&bad)
		if bad.valid(actor, 8, at) {
			t.Fatal("bad approval")
		}
	}
}

// B-BR-FIS-211. Version 2 exists only for model 65. The consumer document is
// part of the sealed bytes and of the audit hash.
func TestNFePrivateSourceV2(t *testing.T) {
	var s nfeSource
	if json.Unmarshal([]byte(frozenNFeSourceV1), &s) != nil {
		t.Fatal("v1 fixture")
	}
	v1 := s.binding("org", "member", "actor")
	s.Input.Model, s.Product.Draft.Model = "65", "65"
	s.Version, s.Consumer = retailRecord, "ZZBUYER0000140"
	raw, err := s.privateBytes()
	if err != nil || !strings.HasPrefix(string(raw), `{"Version":2,"Approval":{"OperationID":"op",`) || !strings.Contains(string(raw), `"Consumer":"ZZBUYER0000140","Product":{`) {
		t.Fatal("sealed v2 record changed", err)
	}
	if got := nfeHash(raw); got != "54ca27811d7635696e20247694c8b643319b2d8ecfd1c08ca5cbeb89feee5d8c" {
		t.Fatal("sealed v2 record changed", got)
	}
	var back nfeSource
	if json.Unmarshal(raw, &back) != nil || !reflect.DeepEqual(s, back) || !back.versioned() {
		t.Fatal("lost frozen fields")
	}
	one := s.binding("org", "member", "actor")
	if one == v1 || s.issuer() != nfeHash([]byte("NFE:2:51:65:ZZTEST00000101")) {
		t.Fatal("65 shares the audit hash or the numbering of 55")
	}
	back.Consumer = ""
	if one == back.binding("org", "member", "actor") {
		t.Fatal("consumer document not bound")
	}
	for name, edit := range map[string]func(*nfeSource){
		"unversioned 65":       func(s *nfeSource) { s.Version = 0 },
		"future version":       func(s *nfeSource) { s.Version = 3 },
		"versioned 55":         func(s *nfeSource) { s.Input.Model = "55" },
		"consumer beside a 55": func(s *nfeSource) { s.Input.Model, s.Version = "55", 0 },
	} {
		bad := s
		edit(&bad)
		if bad.versioned() {
			t.Error("accepted", name)
		}
	}
}
