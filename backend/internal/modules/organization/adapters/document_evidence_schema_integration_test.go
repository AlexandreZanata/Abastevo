//go:build integration

package adapters_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5/pgconn"
)

func evidenceCode(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return ""
}

func evidenceExec(t *testing.T, f *orgtest.Fixture, org, statement string, args ...any) error {
	t.Helper()
	tx, err := f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(t.Context(), statement, args...)
	return err
}

// BR-FIND-003: org_document_evidence is forced-RLS append-only evidence that
// only exists for a stored document of the same organization.
func TestDocumentEvidenceSchemaGuardsAndIsolation(t *testing.T) {
	x := detectionFixture(t)
	org := x.scope.OrgID().String()
	fueling := x.record(t, "20000", "184200000")
	doc := x.receipt(t, "evidence schema", "STORED", fueling)
	var forced, scoped bool
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT c.relrowsecurity AND c.relforcerowsecurity,
 EXISTS(SELECT 1 FROM pg_policy p WHERE p.polrelid=c.oid AND p.polname='org_document_evidence_scope')
 FROM pg_class c WHERE c.oid='public.org_document_evidence'::regclass`).Scan(&forced, &scoped); err != nil || !forced || !scoped {
		t.Fatal("forced RLS policy missing", forced, scoped, err)
	}
	if err := evidenceExec(t, x.f, org, `INSERT INTO org_document_evidence(org_id,document_id,fiscal_access_key,document_total_centavos) VALUES($1,$2,$3,20400)`, org, doc, strings.Repeat("1", 44)); err != nil {
		t.Fatal("valid evidence insert refused", err)
	}
	if code := evidenceCode(evidenceExec(t, x.f, org, `INSERT INTO org_document_evidence(org_id,document_id,fiscal_access_key) VALUES($1,$2,'123')`, org, doc)); code != "23514" {
		t.Fatal("invalid fiscal key accepted", code)
	}
	if code := evidenceCode(evidenceExec(t, x.f, org, `INSERT INTO org_document_evidence(org_id,document_id,document_total_centavos) VALUES($1,$2,100)`, org, onboardingID(t))); code != "23503" {
		t.Fatal("evidence for unknown document accepted", code)
	}
	other := x.f.Organizations[1].ID
	if code := evidenceCode(evidenceExec(t, x.f, other, `INSERT INTO org_document_evidence(org_id,document_id,document_total_centavos) VALUES($1,$2,100)`, org, doc)); code != "42501" {
		t.Fatal("cross-organization insert accepted", code)
	}
	if code := evidenceCode(evidenceExec(t, x.f, org, `UPDATE org_document_evidence SET document_total_centavos=1 WHERE org_id=$1`, org)); code != "55000" {
		t.Fatal("evidence update accepted", code)
	}
	if code := evidenceCode(evidenceExec(t, x.f, org, `DELETE FROM org_document_evidence WHERE org_id=$1`, org)); code != "55000" {
		t.Fatal("evidence delete accepted", code)
	}
	if code := evidenceCode(evidenceExec(t, x.f, org, `TRUNCATE org_document_evidence`)); code != "55000" {
		t.Fatal("evidence truncate accepted", code)
	}
}

// The migration is append-only: a failed apply rolls back cleanly, recovery
// applies once, replay changes nothing and the previous image stays readable.
func TestDocumentEvidenceMigrationUpgradeFailureRecoveryReplay(t *testing.T) {
	const file = "000802_document_evidence.sql"
	previous := mapFSBefore(t, file)
	f := orgtest.NewWithMigrations(t, previous)
	raw, err := fs.ReadFile(migrations.Files, file)
	if err != nil {
		t.Fatal(err)
	}
	broken := copyFS(previous)
	broken[file] = &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}
	if _, err := migratetest.Apply(t.Context(), f.AdminDSN, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatal("injected evidence migration failure not reached", err)
	}
	var clean bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_document_evidence') IS NULL AND NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version='000802')`).Scan(&clean); err != nil || !clean {
		t.Fatal("failed evidence migration changed the schema", err)
	}
	current := copyFS(previous)
	current[file] = &fstest.MapFile{Data: raw}
	applied, err := migratetest.Apply(t.Context(), f.AdminDSN, current)
	if err != nil || len(applied) != 1 || applied[0] != "000802" {
		t.Fatal("evidence migration recovery", applied, err)
	}
	if again, err := migratetest.Apply(t.Context(), f.AdminDSN, current); err != nil || len(again) != 0 {
		t.Fatal("evidence migration replay", again, err)
	}
	if err := migrate.Check(t.Context(), f.Admin, previous); err != nil {
		t.Fatal("previous embedded image incompatible", err)
	}
}

func copyFS(in fstest.MapFS) fstest.MapFS {
	out := make(fstest.MapFS, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	return out
}

func mapFSBefore(t *testing.T, stop string) fstest.MapFS {
	t.Helper()
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() != "schema_min_supported" && (!strings.HasSuffix(entry.Name(), ".sql") || entry.Name() >= stop) {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	return files
}
