//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// TestMonitoringRoleFitsTheMigrationItNames: the script and the guide name the
// migration that must be there first. On that schema the script grants everything.
func TestMonitoringRoleFitsTheMigrationItNames(t *testing.T) {
	named := func(path, pattern string) (string, string) {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		found := regexp.MustCompile(pattern).FindStringSubmatch(string(raw))
		if found == nil {
			t.Fatalf("%s names no migration", path)
		}
		return found[1], string(raw)
	}
	after, script := named("../../../infra/db/monitoring-role.sql", `Apply after (\d{6})`)
	if guide, _ := named("../../../docs/operations/monitoring.md", `release with migration\s+(\d{6})\s+is\s+deployed`); guide != after {
		t.Errorf("the guide asks for migration %s and the script for %s", guide, after)
	}

	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	chain := fstest.MapFS{}
	for _, file := range files {
		if version, _, _ := strings.Cut(file, "_"); version > after {
			continue
		}
		raw, err := fs.ReadFile(dbmigrations.Files, file)
		if err != nil {
			t.Fatal(err)
		}
		chain[file] = &fstest.MapFile{Data: raw}
	}
	f := orgtest.NewWithMigrations(t, chain)
	role := "mon_" + strings.ToLower(rand.Text())
	name := pgx.Identifier{role}.Sanitize()
	if _, err := f.Admin.Exec(t.Context(), "CREATE ROLE "+name+" LOGIN NOINHERIT"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.Admin.Exec(context.WithoutCancel(t.Context()), "DROP OWNED BY "+name+"; DROP ROLE "+name); err != nil {
			t.Error(err)
		}
	})
	provision := strings.NewReplacer(`:'monitoring_role'`, "'"+role+"'", `:"monitoring_role"`, name).Replace(script)
	if _, err := f.Admin.Exec(t.Context(), provision); err != nil {
		t.Errorf("on the schema of migration %s: %v", after, err)
	}
}
