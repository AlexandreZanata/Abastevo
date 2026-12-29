package nfe

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe/testdata/verifygoods"
)

// B-BR-FIS-046. TNfeProc exercises the published protocol sequence inside
// a local fixture. It does not validate the enclosing SOAP inquiry.
func TestGoodsSignatureInquirySchema(t *testing.T) {
	schema := verifygoods.BatchSchema(t)
	for _, model := range []string{"55", "65"} {
		t.Run(model, func(t *testing.T) {
			sale := syntheticGoods(model)
			leaf, signed := signedSample(t, model)
			ref, err := checkSample(sale, leaf, signed, sale.IssuedAt)
			if err != nil || ref == "" {
				t.Fatal("unverified synthetic original")
			}
			key := sale.AccessKey()
			valid, reordered, mismatched := inquiryReplies(model, key, ref)
			ns, _, _ := testContract(model, true)
			extract := func(soap string) reply {
				t.Helper()
				v, ok := decode([]byte(soap), ns, "retConsSitNFe")
				if !ok || !portableProtocol(v.fragment) || v.top["chNFe"] != key || v.protocol["chNFe"] != key ||
					v.top["cStat"] != "100" || v.protocol["cStat"] != "100" {
					t.Fatal("missing synthetic inquiry protocol")
				}
				return v
			}
			good, swapped, other := extract(valid), extract(reordered), extract(mismatched)
			number := "<nProt>" + good.protocol["nProt"] + "</nProt>"
			digest := "<digVal>" + ref + "</digVal>"
			replacement := "<digVal>" + other.protocol["digVal"] + "</digVal>"
			original := string(good.fragment)
			if strings.Count(original, number+digest) != 1 || other.protocol["digVal"] == "" || replacement == digest ||
				string(swapped.fragment) != strings.Replace(original, number+digest, digest+number, 1) ||
				string(other.fragment) != strings.Replace(original, digest, replacement, 1) {
				t.Fatal("inquiry controls must change only field order or the digest")
			}
			for _, tc := range []struct {
				name string
				body []byte
				exit int
			}{
				{"original", good.fragment, 0},
				{"reordered", swapped.fragment, 3},
				{"mismatched-digest", other.fragment, 0},
			} {
				t.Run(tc.name, func(t *testing.T) {
					// Preserve both original byte sequences without reserialization.
					doc := `<nfeProc xmlns="` + nfeNS + `" versao="4.00">` + string(signed) + string(tc.body) + "</nfeProc>"
					verifygoods.CheckSchema(t, schema, doc, tc.exit)
				})
			}
		})
	}
}
