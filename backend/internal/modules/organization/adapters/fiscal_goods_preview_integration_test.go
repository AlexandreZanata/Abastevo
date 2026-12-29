//go:build integration

package adapters_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const goodsPath = "/fiscal/drafts/goods-preview"

func goodsRequest(t *testing.T, x splitFixture, model string) productBody {
	t.Helper()
	entity, site := previewCompany(t, x)
	return goodsAt(t, x, model, entity, site)
}

func goodsAt(t *testing.T, x splitFixture, model, entity, site string) productBody {
	t.Helper()
	sale, draft := onboardingID(t), onboardingID(t)
	for _, kind := range []string{"PURCHASE", "SALE"} {
		id, amount := onboardingID(t), 930
		if kind == "SALE" {
			id, amount = sale, 2561
		}
		x.call(t, x.finance, fiscalPost, productBody{"schema_version": 1, "operation_id": id, "kind": kind, "sku": "MESA-01", "unit": "M", "quantity_milli": 1250, "amount_centavos": amount,
			"establishment_id": site}, 200, "", "")
	}
	x.call(t, x.finance, "/fiscal/drafts/create", productBody{"schema_version": 1, "operation_id": draft, "sale_id": sale, "model": model}, 200, "", "")
	var in productBody
	if json.Unmarshal([]byte(`{"draft_id":"7b0e2a54-0000-4000-8000-000000000021","sale_id":"7b0e2a54-0000-4000-8000-000000000022","legal_entity_id":"7b0e2a54-0000-4000-8000-000000000023","entity_revision":1,"establishment_id":"7b0e2a54-0000-4000-8000-000000000024","establishment_revision":1,"product_revision":1,"sku":"MESA-01","model":"55","scenario":"SIMPLES_RESALE_CASH_2026","issued_at":"2026-12-22T11:00:00-04:00","series":1,"number":7,"numeric_code":"48261537","issuer_ie":"000000001","issuer_postal_code":"78890000","issuer_street":"Rua sintética","issuer_number":"1","issuer_district":"Centro","buyer_cnpj":"ZZBUYER0000140","buyer_postal_code":"78890000","buyer_street":"Rua do comprador","buyer_number":"2","buyer_district":"Centro"}`), &in) != nil {
		t.Fatal("invalid rehearsal")
	}
	in["legal_entity_id"], in["establishment_id"], in["draft_id"], in["sale_id"], in["model"] = entity, site, draft, sale, model
	if model == "65" {
		for k := range in {
			if strings.HasPrefix(k, "buyer_") {
				in[k] = ""
			}
		}
	}
	return in
}

func goodsDeclaration(t *testing.T, x splitFixture, revision int, ncm, description string) {
	t.Helper()
	cmd := productCommand(t, revision, description)
	cmd["sku"] = "MESA-01"
	cmd["profile"].(productBody)["ncm"] = ncm
	x.call(t, x.finance, productSavePath, cmd, 200, "", "")
}

func verifyGoodsResponse(t *testing.T, x splitFixture, in, out productBody) {
	t.Helper()
	schema := x.document.Components.Schemas["EnterpriseFiscalGoodsPreview"]
	if schema == nil || schema.Value == nil || schema.Value.VisitJSON(out) != nil {
		t.Fatal("goods preview response contract")
	}
	if len(out) != 19 || out["issuance"] != "BLOCKED" || out["layout"] != "4.00" || out["environment"] != float64(2) || out["reserved"] != false || out["signed"] != false || out["amount_centavos"] != float64(2561) || out["quantity_milli"] != float64(1250) || out["unit"] != "M" {
		t.Fatal("wrong goods preview state")
	}
	for _, k := range []string{"draft_id", "sale_id", "legal_entity_id", "entity_revision", "establishment_id", "establishment_revision", "sku", "model", "product_revision"} {
		if in[k] != out[k] {
			t.Fatal("wrong binding", k)
		}
	}
	raw := out["xml"].(string)
	sum := sha256.Sum256([]byte(raw))
	if out["sha256"] != hex.EncodeToString(sum[:]) || strings.Contains(raw, "Signature") {
		t.Fatal("unexpected signing or integrity result")
	}
	if in["include_qr_preview"] == true {
		_, rest, ok := strings.Cut(raw, ` Id="NFe`)
		key, _, found := strings.Cut(rest, `"`)
		tail := "</infNFe><infNFeSupl><qrCode>https://example.invalid/qr?p=" + key +
			"|3|2</qrCode><urlChave>https://example.invalid/consulta</urlChave></infNFeSupl></NFe>"
		if in["model"] != "65" || !ok || !found || len(key) != 44 || strings.Count(raw, "<infNFeSupl>") != 1 || !strings.HasSuffix(raw, tail) {
			t.Fatal("unbound model 65 supplement")
		}
	} else if strings.Contains(raw, "infNFeSupl") || strings.Contains(raw, "qrCode") || strings.Contains(raw, "urlChave") {
		t.Fatal("unexpected supplement")
	}
	for _, part := range []string{"<mod>" + in["model"].(string) + "</mod>", "<tpAmb>2</tpAmb>", "<xNome>Synthetic preview company</xNome>", "<CNPJ>" + previewProvider + "</CNPJ>", "<qCom>1.250</qCom>", "<vUnCom>20.4880000000</vUnCom>", "<NCM>94033000</NCM>", "<vNF>25.61</vNF>", "<vPag>25.61</vPag>"} {
		if strings.Count(raw, part) != 1 {
			t.Fatal("unbound amount, SKU or provider")
		}
	}
	if in["model"] == "55" {
		if !strings.Contains(raw, "<xProd>Mesa &amp; suporte</xProd>") || !strings.Contains(raw, "<CNPJ>"+previewBuyer+"</CNPJ>") {
			t.Fatal("wrong identified rehearsal")
		}
	} else if strings.Contains(raw, "<dest>") || !strings.Contains(raw, "<xProd>NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL</xProd>") {
		t.Fatal("wrong anonymous rehearsal")
	}
}

func TestFiscalGoodsPreviewAuthority(t *testing.T) {
	x := expenseSplitFixture(t)
	in := goodsRequest(t, x, "55")
	x.call(t, x.owner, goodsPath, in, 409, "CONFLICT", "")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	// Neither the cost of goods nor the remaining balance can supply vNF.
	x.call(t, x.finance, fiscalCashRecord, productBody{"operation_id": onboardingID(t), "schema_version": 1, "revision": 1, "kind": "SETTLE", "entry_id": in["sale_id"], "amount_centavos": 460, "method": "CASH", "reference": "SYNTHETIC-6210"}, 200, "", "")
	before := matrixPrivateState(t, x.deviceFixtureState)
	result := x.call(t, x.owner, goodsPath, in, 200, "", "")
	verifyGoodsResponse(t, x, in, result)
	if !reflect.DeepEqual(result, x.call(t, x.owner, goodsPath, in, 200, "", "")) || before != matrixPrivateState(t, x.deviceFixtureState) {
		t.Fatal("rehearsal changed business state")
	}
	for _, header := range []string{"Cookie", "X-CSRF", "Origin"} {
		matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+goodsPath, in, 401, "UNAUTHENTICATED", "", func(r *http.Request) { r.Header.Del(header) })
	}
	for _, tc := range []struct {
		size, status int
		code         string
	}{{8192, 200, ""}, {8193, 400, "MALFORMED"}} {
		matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+goodsPath, in, tc.status, tc.code, "", func(r *http.Request) {
			b, err := io.ReadAll(r.Body)
			if err != nil || len(b) >= tc.size {
				t.Fatal("invalid request size")
			}
			r.Body = io.NopCloser(strings.NewReader(" " + string(b) + strings.Repeat(" ", tc.size-len(b)-1)))
			r.ContentLength = -1
		})
	}
	x.call(t, x.finance, goodsPath, in, 403, "FORBIDDEN", "org.legal_entity.manage")
	x.call(t, x.as(t, "DRIVER", "ORG"), goodsPath, in, 403, "FORBIDDEN", "fiscal.ledger.manage")
	change := func(key string, value any) productBody { bad := maps.Clone(in); bad[key] = value; return bad }
	x.call(t, x.owner, goodsPath, change("include_qr_preview", true), 422, "VALIDATION_FAILED", "")
	for _, key := range []string{"legal_entity_id", "establishment_id", "draft_id", "sale_id"} {
		x.call(t, x.owner, goodsPath, change(key, onboardingID(t)), 404, "NOT_FOUND", "")
	}
	for _, key := range []string{"entity_revision", "establishment_revision", "product_revision"} {
		x.call(t, x.owner, goodsPath, change(key, 2), 409, "CONFLICT", "")
	}
	for key, value := range (productBody{"model": "65", "sku": "OTHER"}) {
		x.call(t, x.owner, goodsPath, change(key, value), 404, "NOT_FOUND", "")
	}
	for key, value := range (productBody{"issuer_cnpj": previewProvider, "issuer_name": "Other", "quantity_milli": 2000, "amount_centavos": 50, "xml": "<NFe/>", "buyer_cnpj": nil, "environment": 1}) {
		x.call(t, x.owner, goodsPath, change(key, value), 400, "MALFORMED", "")
	}
	for key, value := range (productBody{"issued_at": "2027-01-01T12:00:00-04:00", "scenario": "NORMAL", "series": 890, "numeric_code": "00000007", "issuer_ie": "000000000", "buyer_cnpj": previewProvider, "model": "NFSE", "product_revision": 0}) {
		x.call(t, x.owner, goodsPath, change(key, value), 422, "VALIDATION_FAILED", "")
	}
	other := secondCheckoutCompany(t, x)
	secondEntity, secondSite := previewCompany(t, other)
	swapped := maps.Clone(in)
	swapped["legal_entity_id"], swapped["establishment_id"] = secondEntity, secondSite
	x.call(t, x.owner, goodsPath, swapped, 404, "NOT_FOUND", "")
	other.call(t, other.owner, goodsPath, swapped, 404, "NOT_FOUND", "")
	// A renamed or re-located establishment invalidates the reviewed inputs.
	sitePath := "/legal-entities/" + in["legal_entity_id"].(string) + "/establishments/" + in["establishment_id"].(string) + "/change"
	x.call(t, x.owner, sitePath, productBody{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1,
		"declared_role": "HEAD_OFFICE", "municipality_code": "5103403"}, 200, "", "")
	x.call(t, x.owner, goodsPath, in, 409, "CONFLICT", "")
	x.call(t, x.owner, goodsPath, change("establishment_revision", 2), 422, "VALIDATION_FAILED", "")
	matrixAssign(t, x.deviceFixtureState, x.owner, "FINANCE", "ORG", "ACTIVE")
	x.call(t, x.owner, goodsPath, in, 403, "FORBIDDEN", "org.legal_entity.manage")
}

func TestFiscalGoodsPreviewCorrection(t *testing.T) {
	x := expenseSplitFixture(t)
	in := goodsRequest(t, x, "65")
	goodsDeclaration(t, x, 0, "01234567", "Unknown")
	x.call(t, x.owner, goodsPath, in, 422, "VALIDATION_FAILED", "")
	goodsDeclaration(t, x, 1, "94033000", "Mesa & suporte")
	x.call(t, x.owner, goodsPath, in, 409, "CONFLICT", "")
	in["product_revision"] = float64(2)
	verifyGoodsResponse(t, x, in, x.call(t, x.owner, goodsPath, in, 200, "", ""))
	in["buyer_cnpj"] = previewBuyer
	x.call(t, x.owner, goodsPath, in, 422, "VALIDATION_FAILED", "")
	in["buyer_cnpj"] = ""
	x.call(t, x.finance, fiscalPost, productBody{"operation_id": onboardingID(t), "schema_version": 1, "kind": "RETURN", "original_id": in["sale_id"]}, 200, "", "")
	x.call(t, x.owner, goodsPath, in, 404, "NOT_FOUND", "")
}

func TestFiscalGoodsPreviewInertQR(t *testing.T) {
	x := expenseSplitFixture(t)
	in := goodsRequest(t, x, "65")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	before := matrixPrivateState(t, x.deviceFixtureState)
	plain := x.call(t, x.owner, goodsPath, in, 200, "", "")
	verifyGoodsResponse(t, x, in, plain)
	in["include_qr_preview"] = false
	if !reflect.DeepEqual(plain, x.call(t, x.owner, goodsPath, in, 200, "", "")) {
		t.Fatal("false changed the base preview")
	}
	in["include_qr_preview"] = true
	out := x.call(t, x.owner, goodsPath, in, 200, "", "")
	verifyGoodsResponse(t, x, in, out)
	if plain["sha256"] == out["sha256"] || !strings.HasPrefix(out["xml"].(string), strings.TrimSuffix(plain["xml"].(string), "</NFe>")) ||
		!reflect.DeepEqual(out, x.call(t, x.owner, goodsPath, in, 200, "", "")) || before != matrixPrivateState(t, x.deviceFixtureState) {
		t.Fatal("inconsistent QR preview or business state changed")
	}
	x.call(t, x.finance, goodsPath, in, 403, "FORBIDDEN", "org.legal_entity.manage")
	matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+goodsPath, in, 401, "UNAUTHENTICATED", "", func(r *http.Request) { r.Header.Del("X-CSRF") })
	for key, value := range (productBody{"include_qr_preview": nil, "urlChave": "example", "qrCode": "example", "csc": "example"}) {
		bad := maps.Clone(in)
		bad[key] = value
		x.call(t, x.owner, goodsPath, bad, 400, "MALFORMED", "")
	}
	in["sale_id"] = onboardingID(t)
	x.call(t, x.owner, goodsPath, in, 404, "NOT_FOUND", "")
}

func TestFiscalGoodsPreviewConcurrentDeclaration(t *testing.T) {
	for _, model := range []string{"55", "65"} {
		t.Run(model, func(t *testing.T) { concurrentGoodsPreview(t, model) })
	}
}

func concurrentGoodsPreview(t *testing.T, model string) {
	x := expenseSplitFixture(t)
	in := goodsRequest(t, x, model)
	if model == "65" {
		in["include_qr_preview"] = true
	}
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal("fixture")
	}
	done := make(chan *httptest.ResponseRecorder, 4)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range cap(done) {
		wg.Go(func() {
			r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+x.base+goodsPath, bytes.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", deviceTestOrigin)
			r.Header.Set("X-CSRF", x.owner.csrf)
			r.AddCookie(x.owner.cookie)
			<-start
			response := httptest.NewRecorder()
			x.router.ServeHTTP(response, r)
			done <- response
		})
	}
	close(start)
	goodsDeclaration(t, x, 1, "94033000", "Revised")
	wg.Wait()
	close(done)
	for response := range done {
		var v productBody
		if json.Unmarshal(response.Body.Bytes(), &v) != nil {
			t.Fatal("malformed reply")
		}
		switch response.Code {
		case 200:
			verifyGoodsResponse(t, x, in, v)
		case 409:
			if strings.Contains(response.Body.String(), "NFe") || v["error"].(productBody)["code"] != "CONFLICT" {
				t.Fatal("partial reply")
			}
		default:
			t.Fatal("unexpected result", response.Code)
		}
	}
	x.call(t, x.owner, goodsPath, in, 409, "CONFLICT", "")
}
