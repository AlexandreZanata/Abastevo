package nfe

import (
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
