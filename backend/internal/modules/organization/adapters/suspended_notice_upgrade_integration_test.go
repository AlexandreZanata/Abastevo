//go:build integration

package adapters_test

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// JRN-03. The release only adds one read policy: a failure after it leaves the
// prior image, the retry adds it once and the previous image accepts the head.
func TestSuspendedNoticeUpgradeRecovers(t *testing.T) {
	const migration = "000318_suspended_membership_notice.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	dsn := migratorRole(t, f, "_notice", `GRANT USAGE,CREATE ON SCHEMA public TO $role;GRANT SELECT,INSERT ON schema_migrations TO $role;ALTER TABLE org_memberships OWNER TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	policies := func() (n int) {
		t.Helper()
		if err := f.Admin.QueryRow(ctx, `SELECT count(*) FROM pg_policy WHERE polrelid='org_memberships'::regclass AND polname='org_memberships_account_suspended_read'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") || policies() != 0 {
		t.Fatalf("forced failure changed the prior image: %v", err)
	}
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	for name, file := range previous {
		current[name] = file
	}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000318" || policies() != 1 {
		t.Fatalf("recovery failed: %v %v", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
}
