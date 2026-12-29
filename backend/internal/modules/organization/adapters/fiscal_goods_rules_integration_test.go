//go:build integration

package adapters_test

import (
	"maps"
	"strings"
	"testing"
)

const testCPF = "52998224725"

// B-BR-FIS-100. A date outside every reviewed scenario names its own reason,
// even before the clock reaches it. No refusal changes private state.
func TestFiscalGoodsPreviewScenarioPeriod(t *testing.T) {
	x := expenseSplitFixture(t)
	in := goodsRequest(t, x, "55")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	for _, tc := range [][3]string{
		{"2027-03-01T00:00:00-04:00", "SIMPLES_RESALE_CASH_2027_PRE_RTC", "issued_at:OUTSIDE_SCENARIO_PERIOD"},
		{"2027-03-01T00:00:00-04:00", "SIMPLES_RESALE_CASH_2026", "issued_at:OUTSIDE_SCENARIO_PERIOD"},
		{"2025-12-31T23:59:59-04:00", "SIMPLES_RESALE_CASH_2026", "issued_at:OUTSIDE_SCENARIO_PERIOD"},
		{"2026-12-22T11:00:00-04:00", "SIMPLES_RESALE_CASH_2027_PRE_RTC", ""},
		{"2027-03-01T03:00:00Z", "SIMPLES_RESALE_CASH_2027_PRE_RTC", ""},
	} {
		bad := maps.Clone(in)
		bad["issued_at"], bad["scenario"] = tc[0], tc[1]
		x.call(t, x.owner, goodsPath, bad, 422, "VALIDATION_FAILED", tc[2])
	}
	verifyGoodsResponse(t, x, in, x.call(t, x.owner, goodsPath, in, 200, "", ""))
}

// B-BR-FIS-101. The amount comes from the locked sale, never from the wire.
func TestFiscalGoodsPreviewConsumer(t *testing.T) {
	x := expenseSplitFixture(t)
	small := goodsRequest(t, x, "65")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	draft := func(amount int) productBody {
		sale, id := onboardingID(t), onboardingID(t)
		for _, line := range []productBody{{"operation_id": onboardingID(t), "kind": "PURCHASE", "amount_centavos": 930}, {"operation_id": sale, "kind": "SALE", "amount_centavos": amount}} {
			maps.Copy(line, productBody{"schema_version": 1, "sku": "MESA-01", "unit": "M", "quantity_milli": 1250})
			x.call(t, x.finance, fiscalPost, line, 200, "", "")
		}
		x.call(t, x.finance, "/fiscal/drafts/create", productBody{"schema_version": 1, "operation_id": id, "sale_id": sale, "model": "65"}, 200, "", "")
		in := maps.Clone(small)
		in["draft_id"], in["sale_id"] = id, sale
		return in
	}
	with := func(in productBody, document any) productBody {
		next := maps.Clone(in)
		next["consumer_document"] = document
		return next
	}
	schema := x.document.Components.Schemas["EnterpriseFiscalGoodsPreview"].Value
	accept := func(in productBody, dest string) {
		t.Helper()
		before := matrixPrivateState(t, x.deviceFixtureState)
		out := x.call(t, x.owner, goodsPath, in, 200, "", "")
		raw := out["xml"].(string)
		if schema.VisitJSON(out) != nil || len(out) != 19 || strings.Contains(raw, "<dest>") != (dest != "") || !strings.Contains(raw, dest) ||
			before != matrixPrivateState(t, x.deviceFixtureState) {
			t.Fatal("consumer response, contract or business state")
		}
	}
	const label = "<xNome>NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL</xNome><indIEDest>9</indIEDest></dest>"
	below, limit, last, over := draft(99_999), draft(100_000), draft(999_999), draft(1_000_000)
	accept(below, "")
	accept(with(below, testCPF), "<dest><CPF>"+testCPF+"</CPF>"+label)
	x.call(t, x.owner, goodsPath, limit, 422, "VALIDATION_FAILED", "consumer_document:REQUIRED_FROM_BRL_1000")
	accept(with(limit, testCPF), "<dest><CPF>"+testCPF+"</CPF>"+label)
	accept(with(limit, previewBuyer), "<dest><CNPJ>"+previewBuyer+"</CNPJ>"+label)
	accept(with(last, testCPF), "<dest><CPF>"+testCPF+"</CPF>"+label)
	x.call(t, x.owner, goodsPath, with(over, testCPF), 422, "VALIDATION_FAILED", "")
	for _, document := range []string{"52998224724", "11111111111", previewProvider, "529.982.247-25"} {
		x.call(t, x.owner, goodsPath, with(limit, document), 422, "VALIDATION_FAILED", "consumer_document:INVALID_DOCUMENT")
	}
	for _, document := range []any{nil, "", 52998224725} {
		x.call(t, x.owner, goodsPath, with(limit, document), 400, "MALFORMED", "")
	}
	x.call(t, x.finance, goodsPath, with(limit, testCPF), 403, "FORBIDDEN", "org.legal_entity.manage")
	// The rehearsal keeps no copy of the personal document anywhere.
	if strings.Contains(matrixPrivateState(t, x.deviceFixtureState), testCPF) {
		t.Fatal("consumer document persisted")
	}
}
