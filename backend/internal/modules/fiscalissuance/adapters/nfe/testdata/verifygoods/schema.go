package verifygoods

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
	"sync"
	"testing"
	"time"
)

// Keep schema arguments confined to the extracted, pinned fixtures.
// A parent test may share its schema with parallel subtests.
var schemas sync.Map

func register(t *testing.T, path string) string {
	t.Helper()
	schemas.Store(path, struct{}{})
	t.Cleanup(func() { schemas.Delete(path) })
	return path
}

// Schema extracts the reviewed 010i v1.02 closure in scripts/fiscal_schemas/verify.py.
func Schema(t *testing.T) string {
	t.Helper()
	dir := extract(t, "NFe/nfe_v4.00.xsd", "NFe/leiauteNFe_v4.00.xsd", "NFe/tiposBasico_v4.00.xsd",
		"NFe/DFeTiposBasicos_v1.00.xsd", "NFe/xmldsig-core-schema_v1.01.xsd")
	return register(t, filepath.Join(dir, "nfe_v4.00.xsd"))
}

// EventSchema declares local roots from the field tables of the MOC over the
// official base types. The pinned package has no schema for 110110, 110111,
// 110112 or inutNFe, so a pass checks lexical forms only (B-BR-FIS-167).
func EventSchema(t *testing.T) string {
	t.Helper()
	dir := extract(t, "Evento/tiposBasico_v1.03.xsd", "NFe/xmldsig-core-schema_v1.01.xsd")
	schema := filepath.Join(dir, "local-event-roots.xsd")
	if err := os.WriteFile(schema, []byte(eventRoots), 0600); err != nil {
		t.Fatal("cannot write temporary event schema")
	}
	return register(t, schema)
}

func extract(t *testing.T, members ...string) string {
	t.Helper()
	path := os.Getenv("NFE_XSD_ZIP")
	if path == "" {
		t.Skip("set NFE_XSD_ZIP to the local 010i v1.02 ZIP")
	}
	const size = 74509
	const digest = "47816c411efac8b585e98d2f7526e9ccf30c96aa4824599f3684270adaf5f25b"
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		t.Fatal("invalid NF-e schema package")
	}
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
		t.Fatal("invalid NF-e schema archive")
	}
	dir := t.TempDir()
	for _, name := range members {
		data, err := fs.ReadFile(z, "PL_010i_v1.02/"+name)
		if err != nil || len(data) == 0 || len(data) > 512<<10 {
			t.Fatal("invalid package member")
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(name)), data, 0600); err != nil {
			t.Fatal("cannot write temporary NF-e schema")
		}
	}
	return dir
}

// BatchSchema declares only the three batch roots. The complete content
// models come from the same pinned layout as the standalone invoice.
func BatchSchema(t *testing.T) string {
	t.Helper()
	const nfeNS = "http://www.portalfiscal.inf.br/nfe"
	dir := filepath.Dir(Schema(t))
	const roots = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
		targetNamespace="` + nfeNS + `" xmlns:nfe="` + nfeNS + `" elementFormDefault="qualified">
		<xs:include schemaLocation="leiauteNFe_v4.00.xsd"/>
		<xs:element name="enviNFe" type="nfe:TEnviNFe"/>
		<xs:element name="retEnviNFe" type="nfe:TRetEnviNFe"/>
		<xs:element name="nfeProc" type="nfe:TNfeProc"/>
	</xs:schema>`
	schema := filepath.Join(dir, "batch-roots.xsd")
	if err := os.WriteFile(schema, []byte(roots), 0600); err != nil {
		t.Fatal("cannot write temporary batch schema")
	}
	return register(t, schema)
}

// CheckSchema requires the exact expected xmllint result. Discard all
// diagnostics because the parser can include the document in an error.
func CheckSchema(t *testing.T, schema, doc string, want int) {
	t.Helper()
	if _, ok := schemas.Load(schema); !ok || (want != 0 && want != 3) {
		t.Fatal("invalid offline schema check")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/xmllint", "--nonet", "--nocatalogs", "--noout", "--schema", schema, "-")
	cmd.Dir = filepath.Dir(schema)
	cmd.Env = []string{"LC_ALL=C.UTF-8"}
	cmd.WaitDelay = time.Second
	cmd.Stdin = strings.NewReader(doc)
	err := cmd.Run()
	if ctx.Err() != nil || cmd.ProcessState == nil {
		t.Fatal("offline xmllint unavailable or timed out")
	}
	if cmd.ProcessState.ExitCode() != want || (err == nil) != (want == 0) {
		t.Fatalf("unexpected xmllint result (exit %d, expected %d)", cmd.ProcessState.ExitCode(), want)
	}
}
