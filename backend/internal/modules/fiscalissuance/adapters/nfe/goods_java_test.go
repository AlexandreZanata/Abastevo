package nfe

import (
	"crypto/sha1"
	"os"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe/testdata/verifygoods"
)

func checkJavaGoods(t *testing.T, der, document []byte, valid bool, mode ...string) {
	t.Helper()
	verifygoods.Java(t, der, document, valid, mode...)
}

func requireJavaGoods(t *testing.T) {
	t.Helper()
	switch os.Getenv("NFE_JAVA_VERIFY") {
	case "":
		t.Skip("set NFE_JAVA_VERIFY=1 to run independent verification with Java 21")
	case "1":
	default:
		t.Fatal("NFE_JAVA_VERIFY must be empty or 1")
	}
}

// The journal numbers an identified consumer too (B-BR-FIS-211).
func TestGoodsSignatureConsumerJava(t *testing.T) {
	requireJavaGoods(t)
	s := syntheticGoods("65")
	parts := func(der []byte) (string, string, string, [sha1.Size]byte, error) { return sampleParts(s, der) }
	s.BuyerCNPJ = syntheticGoods("55").BuyerCNPJ
	der, doc := signSynthetic(t, s, parts)
	checkJavaGoods(t, der, doc, true)
	s.BuyerCNPJ, s.BuyerCPF = "", "52998224725"
	der, doc = signSynthetic(t, s, parts)
	checkJavaGoods(t, der, doc, false) // The fixture pins one consumer.
}

func TestGoodsSignatureJava(t *testing.T) {
	requireJavaGoods(t)
	for _, model := range []string{"55", "65"} {
		t.Run(model, func(t *testing.T) {
			der, doc := signedSample(t, model)
			checkJavaGoods(t, der, doc, true)
			other, _ := signedSample(t, model)
			t.Run("different-pin", func(t *testing.T) { checkJavaGoods(t, other, doc, false) })
			edits(t, model, doc, func(name string, changed []byte) {
				t.Run(name, func(t *testing.T) { checkJavaGoods(t, der, changed, false) })
			})
		})
	}
}
