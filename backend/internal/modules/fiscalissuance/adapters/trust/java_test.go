package trust_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe/testdata/verifygoods"
)

// B-BR-FIS-170. The JDK canonicalizes the same bytes on its own.
func TestJavaAgrees(t *testing.T) {
	if os.Getenv("NFE_JAVA_VERIFY") != "1" {
		t.Skip("set NFE_JAVA_VERIFY=1 to run the independent verifier")
	}
	p := newPKI(t)
	v := p.verifier(t, goodLists(t, p))
	docs := documents(t)
	for name, text := range map[string]string{"evento": "sintética", "inutNFe": "sintética"} {
		signed := sign(t, p, v, docs[name])
		verifygoods.JavaEvent(t, p.leaf.Raw, signed, true)
		verifygoods.JavaEvent(t, keysOther(t, p), signed, false)
		verifygoods.JavaEvent(t, p.leaf.Raw, bytes.Replace(signed, []byte(text), []byte("alterada "), 1), false)
		verifygoods.JavaEvent(t, p.leaf.Raw, []byte(strings.Replace(string(signed), "<"+name+" ", "<"+name+` xmlns:x="urn:x" `, 1)), false)
	}
}

func keysOther(t *testing.T, p pki) []byte {
	t.Helper()
	return issue(t, holder(), p.middle, &keys()[3].PublicKey, keys()[1]).Raw
}
