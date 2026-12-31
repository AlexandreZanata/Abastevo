//go:build integration

package main

import (
	"net/url"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// The check after a release (B-BR-MODULE-08) runs in a session that cannot
// write, so it would fail if it kept a look or opened an incident.
func TestModulesCheckReadsOnly(t *testing.T) {
	f := orgtest.New(t)
	dsn, err := url.Parse(f.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	query := dsn.Query()
	query.Set("default_transaction_read_only", "on")
	dsn.RawQuery = query.Encode()
	t.Setenv("ANPFUEL_ENV", "development")
	t.Setenv("ANPFUEL_DATABASE_URL", dsn.String())

	if err := runModules([]string{"check"}); err != nil {
		t.Fatalf("a product without data = %v, want no broken contract", err)
	}
	if _, err := f.Admin.Exec(t.Context(), `INSERT INTO module_samples (bucket, module, answered, failed, refused, slow)
		VALUES (now(), 'forum', 9, 9, 0, 0)`); err != nil {
		t.Fatal(err)
	}
	if err := runModules([]string{"check"}); err == nil || !strings.Contains(err.Error(), "1 contracts are broken") {
		t.Fatalf("a module that only fails = %v, want one broken contract", err)
	}
}
