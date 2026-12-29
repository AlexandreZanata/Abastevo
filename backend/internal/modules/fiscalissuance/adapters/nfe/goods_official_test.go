package nfe

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Match the reviewed 010i v1.02 closure in scripts/fiscal_schemas/verify.py.
func goodsSchema(t *testing.T) string {
	t.Helper()
	path := os.Getenv("NFE_XSD_ZIP")
	if path == "" {
		t.Skip("set NFE_XSD_ZIP to the local 010i v1.02 ZIP")
	}
	const size = 74509
	const digest = "47816c411efac8b585e98d2f7526e9ccf30c96aa4824599f3684270adaf5f25b"
	f, err := os.Open(path)
	if err != nil {
		t.Fatal("unreadable NF-e schema package")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, size+1))
	if err != nil || len(raw) != size || fmt.Sprintf("%x", sha256.Sum256(raw)) != digest {
		t.Fatal("review NF-e schema package drift")
	}
	z, err := zip.NewReader(bytes.NewReader(raw), size)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{"nfe_v4.00.xsd", "leiauteNFe_v4.00.xsd", "tiposBasico_v4.00.xsd",
		"DFeTiposBasicos_v1.00.xsd", "xmldsig-core-schema_v1.01.xsd"} {
		data, err := fs.ReadFile(z, "PL_010i_v1.02/NFe/"+name)
		if err != nil || len(data) == 0 || len(data) > 512<<10 {
			t.Fatal("invalid package member")
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "nfe_v4.00.xsd")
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
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xmllint", "--nonet", "--nocatalogs", "--noout", "--schema", schema, "-")
	cmd.Stdin = strings.NewReader(doc)
	err := cmd.Run()
	if ctx.Err() != nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want || (err != nil && want == 0) {
		t.Fatalf("expected xmllint exit %d for synthetic goods, got %v", want, err)
	}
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
