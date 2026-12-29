package nfe

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe/testdata/verifygoods"
)

// B-BR-FIS-038. Use the three local roots over the pinned 010i layout.
func TestGoodsSignatureBatchSchema(t *testing.T) {
	schema := verifygoods.BatchSchema(t)
	_, batch, response, processed := sampleBatch55(t)
	_, tail, ok := strings.Cut(string(batch), "<DigestValue>")
	digest, _, closed := strings.Cut(tail, "</DigestValue>")
	if !ok || !closed || digest == "" || digest == dg {
		t.Fatal("missing distinct signed reference")
	}
	for _, sample := range []struct {
		root string
		body []byte
	}{
		{"enviNFe", batch},
		{"retEnviNFe", response},
		{"nfeProc", processed},
	} {
		t.Run(sample.root, func(t *testing.T) {
			doc := string(sample.body)
			if !strings.HasPrefix(doc, "<"+sample.root+" ") {
				t.Fatal("unexpected document root")
			}
			checkGoodsSchema(t, schema, doc, 0)
			edit := func(before, after string, want int) {
				t.Helper()
				if strings.Count(doc, before) != 1 || before == after {
					t.Fatal("ambiguous schema mutation")
				}
				checkGoodsSchema(t, schema, strings.Replace(doc, before, after, 1), want)
			}
			if sample.root == "enviNFe" {
				edit("<indSinc>1</indSinc>", "<indSinc>2</indSinc>", 3)
				return
			}
			const number = "<nProt>" + protocol + "</nProt>"
			edit(number, "<nProt>1</nProt>", 3)
			// These remain structurally valid. Authorization requires a bound
			// digest, a protocol number and both success statuses.
			edit("<digVal>"+digest+"</digVal>", "<digVal>"+dg+"</digVal>", 0)
			edit(number, "", 0)
			edit("<cStat>100</cStat>", "<cStat>204</cStat>", 0)
			// B-BR-FIS-102. The layout allows at most five ordered alert pairs.
			const alert = "<cMsg>1</cMsg><xMsg>Teste</xMsg>"
			for _, code := range []string{"120", "150"} {
				edit("<cStat>100</cStat><xMotivo>Teste</xMotivo>", "<cStat>"+code+"</cStat><xMotivo>Teste</xMotivo>"+alert, 0)
			}
			edit("</infProt>", strings.Repeat(alert, 5)+"</infProt>", 0)
			edit("</infProt>", strings.Repeat(alert, 6)+"</infProt>", 3)
			edit("</infProt>", "<cMsg>1</cMsg></infProt>", 3)
			edit("</infProt>", "<xMsg>Teste</xMsg><cMsg>1</cMsg></infProt>", 3)
			if sample.root == "retEnviNFe" {
				edit("<cStat>104</cStat>", "<cStat>103</cStat>", 0)
			}
		})
	}
}
