package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func environment(t *testing.T, changes map[string]string) func(string) string {
	t.Helper()
	values := map[string]string{
		"E2E_API": "http://127.0.0.1:1", "E2E_DATABASE_URL": "postgres://owner@127.0.0.1:1/e2e", "E2E_DIR": t.TempDir(),
		"E2E_STORAGE_ENDPOINT": "http://127.0.0.1:1", "E2E_STORAGE_BUCKET": "b", "E2E_STORAGE_REGION": "r",
		"E2E_STORAGE_ACCESS_KEY_ID": "a", "E2E_STORAGE_SECRET_ACCESS_KEY": "s",
	}
	for name, value := range changes {
		values[name] = value
	}
	return func(name string) string { return values[name] }
}

// The journeys create accounts and send payment events: whatever the other
// values say, a production name ends the command before it does anything.
func TestProductionIsRefused(t *testing.T) {
	for name, value := range map[string]string{
		"E2E_API":          "https://api.abastevo.com.br",
		"E2E_API ":         "https://ABASTEVO.com.br.:443/",
		"E2E_HOST":         "abastevo.com.br",
		"E2E_DATABASE_URL": "postgres://owner@db.abastevo.com.br/e2e",
	} {
		t.Run(value, func(t *testing.T) {
			dir := t.TempDir()
			var out bytes.Buffer
			err := run(t.Context(), environment(t, map[string]string{strings.TrimSpace(name): value, "E2E_DIR": dir}), &out)
			if err == nil || !strings.Contains(err.Error(), "never run against production") {
				t.Fatalf("got %v", err)
			}
			if files, _ := os.ReadDir(dir); len(files) != 0 || out.Len() != 0 {
				t.Errorf("the refused run left %v and said %q", files, out.String())
			}
		})
	}
}

func TestSettings(t *testing.T) {
	if _, err := read(environment(t, nil)); err != nil {
		t.Fatal(err)
	}
	for want, change := range map[string]map[string]string{
		"missing E2E_API, E2E_DIR": {"E2E_API": " ", "E2E_DIR": ""},
		"not an http origin":       {"E2E_API": "127.0.0.1:8080"},
		"three ports":              {"E2E_PORTS": "1,2"},
		"not a port":               {"E2E_PORTS": "1,2,70000"},
		"E2E_WAIT":                 {"E2E_WAIT": "soon"},
	} {
		if _, err := read(environment(t, change)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: got %v, want %q", change, err, want)
		}
	}
	// A failed connection must not print the login.
	if _, err := read(environment(t, map[string]string{"E2E_DATABASE_URL": "postgres://owner:hidden-word@%zz/"})); err == nil || strings.Contains(err.Error(), "hidden-word") {
		t.Errorf("got %v", err)
	}
}
