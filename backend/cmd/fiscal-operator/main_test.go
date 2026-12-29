package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func settings(pairs ...string) func(string) string {
	m := map[string]string{}
	for i := 0; i < len(pairs); i += 2 {
		m[pairs[i]] = pairs[i+1]
	}
	return func(k string) string { return m[k] }
}

func enabled() []string { return []string{keyMode, mode, keyEnv, "development", keyFiscal, "true"} }

// B-BR-FIS-240. Without the exact switches the command reads no other setting.
func TestOperatorIsOffByDefault(t *testing.T) {
	const open = "true"
	for name, env := range map[string]func(string) string{
		"empty": settings(), "production": settings(keyMode, mode, keyEnv, "production", keyFiscal, open),
		"staging":        settings(keyMode, mode, keyEnv, "staging", keyFiscal, open),
		"no environment": settings(keyMode, mode, keyFiscal, open), "other mode": settings(keyMode, "true", keyEnv, "development", keyFiscal, open),
		"no Fiscal": settings(keyMode, mode, keyEnv, "development"), "closed Fiscal": settings(keyMode, mode, keyEnv, "development", keyFiscal, "false"),
	} {
		var out, diag bytes.Buffer
		read := []string{}
		code := run(t.Context(), []string{"run"}, func(k string) string { read = append(read, k); return env(k) }, &out, &diag)
		if code != 3 || out.Len() != 0 || strings.TrimSpace(diag.String()) != disabled || len(read) > 3 {
			t.Error(name, code, diag.String(), read)
		}
	}
}

func TestOperatorRefusesWithoutEchoing(t *testing.T) {
	on := enabled()
	const org = "7b0e2a54-0000-4000-8000-000000000021"
	for name, c := range map[string]struct {
		args []string
		env  func(string) string
		code int
	}{
		"no arguments":     {nil, settings(on...), 2},
		"unknown argument": {[]string{"run", "-private-value"}, settings(on...), 2},
		"open address":     {[]string{"authority", "-outcome", "late", "-listen", "0.0.0.0:0"}, settings(on...), 2},
		"no outcome":       {[]string{"authority"}, settings(on...), 2},
		"odd outcome":      {[]string{"authority", "-outcome", "private-value"}, settings(on...), 1},
		"no company":       {[]string{"run", "-once"}, settings(on...), 1},
		"real authority": {[]string{"run", "-once"}, settings(append(on, keyOrg, org, keyExchange, "https://private-value.gov.br",
			keyBilling, "disabled")...), 1},
		"no billing choice": {[]string{"run", "-once"}, settings(append(on, keyOrg, org, keyExchange, "http://127.0.0.1:9")...), 1},
		"no keys": {[]string{"run", "-once"}, settings(append(on, keyOrg, org, keyExchange, "http://127.0.0.1:9", keyBilling, "test",
			keyFiles, "/private-value")...), 1},
	} {
		var out, diag bytes.Buffer
		if code := run(t.Context(), c.args, c.env, &out, &diag); code != c.code || strings.Contains(out.String()+diag.String(), "private-value") {
			t.Error(name, code, out.String(), diag.String())
		}
	}
}

// B-BR-FIS-240. A synthetic company lives in a local database only.
func TestOperatorOpensOnlyLocalDatabase(t *testing.T) {
	for dsn, want := range map[string]bool{
		"postgres://u@127.0.0.1:5432/db": true, "postgres://u@[::1]/db": true, "host=127.0.0.1 user=u dbname=db": true,
		"": false, "postgres://u@10.0.0.1/db": false, "postgres://u@db.example.com/db": false, "postgres://u@localhost/db": false,
		"postgres://u@127.0.0.1,10.0.0.1/db": false, "host=/run/postgresql user=u": false, "postgres://u@127.0.0.1/db?host=db.example.com": false,
	} {
		if localDatabase(dsn) != want {
			t.Error("unexpected answer for", dsn)
		}
	}
}

// B-BR-FIS-240. The script of the runbook makes a directory that the command
// accepts, and never writes over another one.
func TestSyntheticCredentialScript(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keys")
	create := func(dir, issuer string) error {
		return exec.CommandContext(t.Context(), "./synthetic-credential.sh", dir, issuer).Run()
	}
	for _, bad := range []string{"", "ZZTEST0000010", "ZZTEST0000010;", "zztest00000101"} {
		if create(filepath.Join(t.TempDir(), "bad"), bad) == nil {
			t.Error("script accepted an invalid issuer")
		}
	}
	if err := create(dir, "ZZTEST00000101"); err != nil {
		t.Fatal("synthetic credential", err)
	}
	if _, err := readKeys(t.Context(), dir); err != nil {
		t.Fatal("the command refused the credential of its own script")
	}
	if create(dir, "ZZTEST00000101") == nil {
		t.Fatal("script wrote over a credential")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 7 {
		t.Fatal("unexpected files beside the credential", len(files))
	}
}

func TestAuthorityStops(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	var out, diag bytes.Buffer
	if code := run(ctx, []string{"authority", "-outcome", "authorized"}, settings(enabled()...), &out, &diag); code != 0 ||
		!strings.Contains(out.String(), "http://127.0.0.1:") || !strings.Contains(out.String(), "SEM VALOR FISCAL") {
		t.Fatal(code, out.String(), diag.String())
	}
}

// B-BR-FIS-240. The build graph proves that no serving binary contains the
// process, its exchange or its credential.
func TestServingBinariesCannotSubmit(t *testing.T) {
	const module = "github.com/AlexandreZanata/brazil-fuel-prices/backend/"
	graph := func(command string) string {
		t.Helper()
		raw, err := exec.CommandContext(t.Context(), "go", "list", "-deps", module+"cmd/"+command).Output()
		if err != nil {
			t.Fatal("read build graph of", command)
		}
		return string(raw)
	}
	private := []string{"internal/modules/fiscalissuance/adapters/process", "internal/modules/fiscalissuance/adapters/rehearsal"}
	recipe, err := os.ReadFile("../../../infra/docker/Dockerfile")
	if err != nil {
		t.Fatal("read the image recipe", err)
	}
	served := regexp.MustCompile(`go build .* \./cmd/([a-z-]+)`).FindAllStringSubmatch(string(recipe), -1)
	names := make([]string, 0, len(served))
	for _, m := range served {
		names = append(names, m[1])
	}
	for _, needed := range []string{"api", "worker", "ops"} {
		if !slices.Contains(names, needed) {
			t.Fatal("the check no longer finds the command", needed)
		}
	}
	for _, command := range names {
		if command == "fiscal-operator" {
			t.Fatal("the operator process is in the server image")
		}
		deps := graph(command)
		for _, p := range private {
			if strings.Contains(deps, module+p) {
				t.Error(command, "contains", p)
			}
		}
	}
	for _, p := range private {
		if !strings.Contains(graph("fiscal-operator"), module+p) {
			t.Error("the check no longer finds", p)
		}
	}
}
