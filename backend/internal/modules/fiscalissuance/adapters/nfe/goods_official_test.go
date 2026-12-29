package nfe

import (
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe/testdata/verifygoods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

func goodsSchema(t *testing.T) string {
	t.Helper()
	return verifygoods.Schema(t)
}

// Schema shape only. AA== is a single placeholder byte. No keys or signing.
func goodsPlaceholder(key string) string {
	const ds = "http://www.w3.org/2000/09/xmldsig#"
	const c14n = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	return `<Signature xmlns="` + ds + `"><SignedInfo><CanonicalizationMethod Algorithm="` + c14n +
		`"/><SignatureMethod Algorithm="` + ds + `rsa-sha1"/><Reference URI="#NFe` + key +
		`"><Transforms><Transform Algorithm="` + ds + `enveloped-signature"/><Transform Algorithm="` +
		c14n + `"/></Transforms><DigestMethod Algorithm="` + ds + `sha1"/><DigestValue>AA==</DigestValue>` +
		`</Reference></SignedInfo><SignatureValue>AA==</SignatureValue>` +
		`<KeyInfo><X509Data><X509Certificate>AA==</X509Certificate></X509Data></KeyInfo></Signature>`
}

func checkGoodsSchema(t *testing.T, schema, doc string, want int) {
	t.Helper()
	verifygoods.CheckSchema(t, schema, doc, want)
}

func TestOfficialRestrictedGoodsXSD(t *testing.T) {
	schema := goodsSchema(t)
	for _, model := range []string{"55", "65"} {
		s := syntheticGoods(model)
		raw, err := PrepareGoods(s)
		if err != nil {
			t.Fatal(err)
		}
		checkGoodsSchema(t, schema, string(raw), 3) // A preview must not pass as a complete document.
		synthetic := strings.TrimSuffix(string(raw), "</NFe>") + goodsPlaceholder(s.AccessKey()) + "</NFe>"
		checkGoodsSchema(t, schema, synthetic, 0)
		if model == "65" {
			// Both the legacy preview and the opt-in QR rehearsal stay
			// unsigned. Only the local scaffold adds a Signature element.
			withQR, err := PrepareGoodsWithQR(s)
			if err != nil || !strings.Contains(string(withQR), "</infNFe><infNFeSupl>") {
				t.Fatal("missing online preview supplement")
			}
			checkGoodsSchema(t, schema, string(withQR), 3)
			supplemented := strings.TrimSuffix(string(withQR), "</NFe>") + goodsPlaceholder(s.AccessKey()) + "</NFe>"
			checkGoodsSchema(t, schema, supplemented, 0)
		}
		if model == "65" {
			for _, consumer := range [][2]string{{"52998224725", ""}, {"", "ZZBUYER0000140"}} {
				c := s
				c.BuyerCPF, c.BuyerCNPJ, c.AmountCentavos = consumer[0], consumer[1], 100_000
				raw, err := PrepareGoods(c)
				if err != nil {
					t.Fatal("identified consumer")
				}
				doc := strings.TrimSuffix(string(raw), "</NFe>") + goodsPlaceholder(c.AccessKey()) + "</NFe>"
				checkGoodsSchema(t, schema, doc, 0)
				checkGoodsSchema(t, schema, strings.Replace(doc, "<indIEDest>9", "<indIEDest>0", 1), 3)
			}
		}
		c := s
		c.Scenario, c.IssuedAt = goods.ScenarioPreRTC, time.Date(2027, 1, 1, 0, 0, 0, 0, s.IssuedAt.Location())
		next, err := PrepareGoods(c)
		if err != nil {
			t.Fatal("2027 preview")
		}
		checkGoodsSchema(t, schema, strings.TrimSuffix(string(next), "</NFe>")+goodsPlaceholder(c.AccessKey())+"</NFe>", 0)
		for _, pair := range [][2]string{
			{"<tpAmb>2", "<tpAmb>3"},
			{"<NCM>94033000", "<NCM>9403300"},
			{"<CSOSN>102", "<CSOSN>999"},
			{"<vUnTrib>49.3800000000", "<vUnTrib>49.38000000000"},
			{"<qCom>2.500", "<qCom>2.50000"},
			{"<vPag>123.45", "<vPag>123.456"},
		} {
			checkGoodsSchema(t, schema, strings.Replace(synthetic, pair[0], pair[1], 1), 3)
		}
	}
}
