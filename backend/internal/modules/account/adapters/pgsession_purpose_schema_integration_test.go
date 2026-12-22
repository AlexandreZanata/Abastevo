//go:build integration

package adapters

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

// Standard sessions keep working on both sides of migration 000304, a
// failed upgrade leaves no partial state, and the retry admits company_web
// families while existing and previous-image rows stay standard.
func TestPGSessionsAcrossSessionPurposeExpansion(t *testing.T) {
	const purposeMigration = "000304_account_session_purpose.sql"
	previous := fstest.MapFS{}
	migrations, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range migrations {
		if name >= purposeMigration {
			continue
		}
		data, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		previous[name] = &fstest.MapFile{Data: data}
	}
	svc, clock, _ := freshServiceSchema(t, previous)
	ctx := t.Context()
	store := svc.Store.(*PGStore)
	key, err := svc.CreateKeyAccount(ctx, "purposelegacy")
	if err != nil {
		t.Fatal(err)
	}
	before, err := svc.LoginWithKey(ctx, key.Key)
	if err != nil {
		t.Fatalf("standard login before the purpose column: %v", err)
	}
	if _, err := svc.ValidateAccess(ctx, before.Session.FamilyID, before.Session.AccessToken); err != nil {
		t.Fatalf("standard access before the purpose column: %v", err)
	}
	rotated, err := svc.Refresh(ctx, before.Session.FamilyID, before.Session.RefreshToken)
	if err != nil {
		t.Fatalf("standard refresh before the purpose column: %v", err)
	}
	if n, err := svc.Store.CountLiveFamiliesByAccount(ctx, before.Account.ID, clock.NowUnix()); err != nil || n != 1 {
		t.Fatalf("live families before the purpose column = %d (%v)", n, err)
	}
	if _, err := svc.LoginWithKeyPurpose(ctx, key.Key, domain.SessionPurposeCompanyWeb); err == nil {
		t.Fatal("company web family admitted without the purpose column")
	}
	if n, err := svc.Store.CountLiveFamiliesByAccount(ctx, before.Account.ID, clock.NowUnix()); err != nil || n != 1 {
		t.Fatalf("refused company web login left a family: %d (%v)", n, err)
	}

	migration, err := fs.ReadFile(dbmigrations.Files, purposeMigration)
	if err != nil {
		t.Fatal(err)
	}
	dsn := store.pool.Config().ConnString()
	previous[purposeMigration] = &fstest.MapFile{Data: append(append([]byte(nil), migration...), []byte("\nSELECT 1 / 0;\n")...)}
	if _, err := migratetest.Apply(ctx, dsn, previous); err == nil {
		t.Fatal("fault injected at the end of migration must roll back")
	}
	var clean bool
	if err := store.pool.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM information_schema.columns
			WHERE table_name = 'account_session_families' AND column_name = 'purpose')
		AND NOT EXISTS (SELECT 1 FROM schema_migrations WHERE version = '000304')`).Scan(&clean); err != nil || !clean {
		t.Fatalf("migration failure left partial state: clean=%v err=%v", clean, err)
	}
	previous[purposeMigration] = &fstest.MapFile{Data: migration}
	applied, err := migratetest.Apply(ctx, dsn, previous)
	if err != nil || len(applied) != 1 || applied[0] != "000304" {
		t.Fatalf("retry did not solely apply 000304: %v, %v", applied, err)
	}

	existing, found, err := store.Family(ctx, before.Session.FamilyID)
	if err != nil || !found || existing.Purpose != domain.SessionPurposeStandard {
		t.Fatalf("existing family purpose = %q (%v, %v), want standard", existing.Purpose, found, err)
	}
	if _, err := svc.Refresh(ctx, rotated.FamilyID, rotated.RefreshToken); err != nil {
		t.Fatalf("existing family refresh after the purpose column: %v", err)
	}
	// The previous image inserts families without naming the column.
	const legacyFamily = "aaaaaaaa-1111-4111-8111-999999999999"
	if _, err := store.pool.Exec(ctx, `INSERT INTO account_session_families
		(id, account_id, refresh_salt, refresh_hash, access_salt, access_hash, access_expires, issued_at)
		VALUES ($1, $2, 's', 'h', 's', 'h', now() + interval '15 minutes', now())`, legacyFamily, before.Account.ID); err != nil {
		t.Fatal(err)
	}
	if legacy, found, err := store.Family(ctx, legacyFamily); err != nil || !found || legacy.Purpose != domain.SessionPurposeStandard {
		t.Fatalf("previous-image family purpose = %q (%v, %v), want standard", legacy.Purpose, found, err)
	}
	if _, err := store.pool.Exec(ctx, "UPDATE account_session_families SET purpose = 'admin' WHERE id = $1", legacyFamily); err == nil {
		t.Fatal("unknown family purpose stored")
	}
	company, err := svc.LoginWithKeyPurpose(ctx, key.Key, domain.SessionPurposeCompanyWeb)
	if err != nil {
		t.Fatalf("company web login after the purpose column: %v", err)
	}
	if got, _, err := store.Family(ctx, company.Session.FamilyID); err != nil || got.Purpose != domain.SessionPurposeCompanyWeb {
		t.Fatalf("company web family purpose = %q (%v)", got.Purpose, err)
	}
	if _, err := svc.Refresh(ctx, company.Session.FamilyID, company.Session.RefreshToken); !errors.Is(err, domain.ErrSessionInvalid) {
		t.Fatalf("company web refresh after the purpose column: %v", err)
	}
}
