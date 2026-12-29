package nfse

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json/v2"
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

func resource(t *testing.T, variable string) []byte {
	t.Helper()
	path := os.Getenv(variable)
	if path == "" {
		t.Skipf("set %s to the official local artifact", variable)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4<<20))
	if err != nil || len(b) == 4<<20 {
		t.Fatal("unreadable or oversized official artifact")
	}
	t.Logf("%s SHA-256 %x", variable, sha256.Sum256(b))
	return b
}

// Only unpack the reviewed dependency closure after pinning the entire ZIP.
func restrictedSchemas(t *testing.T) string {
	t.Helper()
	archive := resource(t, "NFSE_XSD_ZIP")
	if fmt.Sprintf("%x", sha256.Sum256(archive)) != "1674752917cda3f7d7ba318c4550e2dd9a1c5af93009680f24f42616db4529e3" {
		t.Fatal("review restricted XSD drift")
	}
	z, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{
		"DPS_v1.02.xsd", "NFSe_v1.02.xsd", "pedRegEvento_v1.02.xsd", "evento_v1.02.xsd",
		"tiposEventos_v1.02.xsd", "tiposComplexos_v1.02.xsd", "tiposSimples_v1.02.xsd", "xmldsig-core-schema.xsd",
	} {
		b, err := fs.ReadFile(z, "1.02/"+name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// xmllint reports a schema-invalid document with exit status 3. A broken
// schema, malformed XML or unavailable tool must never pass a negative test.
func checkRestrictedXSD(t *testing.T, dir, kind, fixture string, valid bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xmllint", "--nonet", "--nocatalogs", "--noout", "--schema", filepath.Join(dir, kind+"_v1.02.xsd"), "-")
	cmd.Stdin = strings.NewReader(fixture)
	err := cmd.Run()
	if ctx.Err() != nil || cmd.ProcessState == nil {
		t.Fatalf("%s validator unavailable: %v", kind, err)
	}
	want := 0
	if !valid {
		want = 3
	}
	if got := cmd.ProcessState.ExitCode(); got != want || (err != nil && valid) {
		t.Fatalf("synthetic %s: xmllint exit %d, want %d", kind, got, want)
	}
}

func TestOfficialRestrictedXSD(t *testing.T) {
	dir := restrictedSchemas(t)
	for kind, fixture := range map[string]string{"DPS": fixtureDPS(), "NFSe": fixtureNFSe()} {
		checkRestrictedXSD(t, dir, kind, fixture, true)
		checkRestrictedXSD(t, dir, kind, strings.Replace(fixture, `versao="1.02"`, `versao="1.01"`, 1), false)
	}
}

// Only inspect a reviewed, authenticated local Swagger 2 export. This check
// never resolves a reference over the network or reads certificate files.
func TestOfficialRestrictedOpenAPI(t *testing.T) {
	type schema struct {
		Ref        string `json:"$ref"`
		Type       string `json:"type"`
		Properties map[string]struct {
			Type string `json:"type"`
		} `json:"properties"`
	}
	type operation struct {
		Parameters []struct {
			In     string `json:"in"`
			Schema schema `json:"schema"`
		} `json:"parameters"`
		Responses map[string]struct {
			Schema schema `json:"schema"`
		} `json:"responses"`
	}
	var spec struct {
		Swagger     string                          `json:"swagger"`
		Host        string                          `json:"host"`
		Base        string                          `json:"basePath"`
		Paths       map[string]map[string]operation `json:"paths"`
		Definitions map[string]schema               `json:"definitions"`
	}
	if json.Unmarshal(resource(t, "NFSE_SWAGGER_JSON"), &spec) != nil || spec.Swagger != "2.0" || "https://"+spec.Host+strings.TrimSuffix(spec.Base, "/") != restrictedURL {
		t.Fatal("unexpected Sefin version or base URL")
	}
	check := func(s schema, fields ...string) {
		t.Helper()
		if strings.HasPrefix(s.Ref, "#/definitions/") {
			s = spec.Definitions[strings.TrimPrefix(s.Ref, "#/definitions/")]
		}
		for _, field := range fields {
			want := "string"
			switch field {
			case "tipoAmbiente":
				want = "integer"
			case "erros":
				want = "array"
			}
			if s.Properties[field].Type != want {
				t.Errorf("expected %s field %s", want, field)
			}
		}
	}
	post := spec.Paths["/nfse"]["post"]
	var body schema
	for _, p := range post.Parameters {
		if p.In == "body" {
			body = p.Schema
		}
	}
	check(body, "dpsXmlGZipB64")
	check(post.Responses["201"].Schema, "tipoAmbiente", "versaoAplicativo", "dataHoraProcessamento", "idDps", "chaveAcesso", "nfseXmlGZipB64")
	check(post.Responses["400"].Schema, "tipoAmbiente", "versaoAplicativo", "dataHoraProcessamento", "erros")
	check(spec.Paths["/dps/{id}"]["get"].Responses["200"].Schema, "tipoAmbiente", "versaoAplicativo", "dataHoraProcessamento", "idDps", "chaveAcesso")
	check(spec.Paths["/nfse/{chaveAcesso}"]["get"].Responses["200"].Schema, "tipoAmbiente", "versaoAplicativo", "dataHoraProcessamento", "chaveAcesso", "nfseXmlGZipB64")
}
