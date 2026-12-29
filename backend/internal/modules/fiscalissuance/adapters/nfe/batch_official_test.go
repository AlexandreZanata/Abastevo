package nfe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B-BR-FIS-038. Declare only the three document roots locally. The complete
// content models come from the pinned 010i layout extracted by goodsSchema.
func TestGoodsSignatureBatchSchema(t *testing.T) {
	dir := filepath.Dir(goodsSchema(t))
	const roots = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
		targetNamespace="` + nfeNS + `" xmlns:nfe="` + nfeNS + `" elementFormDefault="qualified">
		<xs:include schemaLocation="leiauteNFe_v4.00.xsd"/>
		<xs:element name="enviNFe" type="nfe:TEnviNFe"/>
		<xs:element name="retEnviNFe" type="nfe:TRetEnviNFe"/>
		<xs:element name="nfeProc" type="nfe:TNfeProc"/>
	</xs:schema>`
	schema := filepath.Join(dir, "batch-roots.xsd")
	if err := os.WriteFile(schema, []byte(roots), 0600); err != nil {
		t.Fatal(err)
	}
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
			if sample.root == "retEnviNFe" {
				edit("<cStat>104</cStat>", "<cStat>103</cStat>", 0)
			}
		})
	}
}
