//go:build integration

package migrate

import (
	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestPautaEditorMigrationRollbackAndRetry(t *testing.T) {
	pautaMigrationRecovery(t, "000362_pauta_editor.sql", "SELECT to_regclass('pauta_selections') IS NULL AND to_regprocedure('erase_pauta_selection()') IS NULL")
}
func TestPautaRenewalGuardMigrationRollbackAndRetry(t *testing.T) {
	pautaMigrationRecovery(t, "000364_pauta_renewal_guard.sql", "SELECT to_regprocedure('check_pauta_renewal_on_exit()') IS NULL")
}
func pautaMigrationRecovery(t *testing.T, name, absent string) {
	t.Helper()
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))

	chain := fstest.MapFS{}
	files, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file > name {
			continue
		}
		raw, e := fs.ReadFile(migrations.Files, file)
		if e != nil {
			t.Fatal(e)
		}
		chain[file] = &fstest.MapFile{Data: raw}
	}
	good := chain[name].Data
	chain[name].Data = append(append([]byte(nil), good...), []byte("\nSELECT 1/0;")...)
	if _, err = Apply(ctx, dsn, chain); err == nil {
		t.Fatal("broken migration committed")
	}
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	var clean bool
	if err = c.QueryRow(ctx, absent).Scan(&clean); err != nil || !clean {
		t.Fatal(err, clean)
	}
	chain[name].Data = good
	if _, err = Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	if v, e := Apply(ctx, dsn, chain); e != nil || len(v) != 0 {
		t.Fatal(v, e)
	}
}

func TestOverviewMigrationRollbackAndRetry(t *testing.T) {
	pautaMigrationRecovery(t, "000365_owner_overview.sql", "SELECT to_regclass('usage_play_installs') IS NULL AND to_regclass('accounts_created_id_idx') IS NULL")
}
