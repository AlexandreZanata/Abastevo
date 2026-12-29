//go:build integration

package migrate

import (
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

func TestOCREvaluationMigrationRollbackAndUpgradeKeepOldPhotosUnselected(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	const migration = "000523_ocr_evaluation_consent.sql"
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	previous := fstest.MapFS{}
	for _, name := range files {
		if name >= migration {
			continue
		}
		raw, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		previous[name] = &fstest.MapFile{Data: raw}
	}
	if _, err := Apply(ctx, dsn, previous); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `INSERT INTO evidence_sessions
		(id, contributor_ref, client_session_id, mime, declared_bytes, claimed_sha256, quarantine_key, expires_at, policy_version, photo_capture_id)
		VALUES (gen_random_uuid(), 'old-synthetic-owner', 'prior-photo', 'image/jpeg', 12, repeat('a', 64), 'q/prior-photo',
			statement_timestamp() + interval '24 hours', 'evidence-v1', gen_random_uuid())`); err != nil {
		t.Fatal(err)
	}
	sql, err := fs.ReadFile(dbmigrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	previous[migration] = &fstest.MapFile{Data: append(sql, []byte("\nSELECT 1/0;")...)}
	if _, err := Apply(ctx, dsn, previous); err == nil {
		t.Fatal("injected failure ignored")
	}
	var clean bool
	if err := conn.QueryRow(ctx, `SELECT
		NOT EXISTS(SELECT FROM schema_migrations WHERE version = '000523')
		AND NOT EXISTS(SELECT FROM information_schema.columns WHERE table_name = 'evidence_sessions'
			AND column_name = 'ocr_evaluation_consent_revision')`).Scan(&clean); err != nil || !clean {
		t.Fatalf("partial migration: %v, %v", clean, err)
	}
	previous[migration].Data = sql
	for range 2 {
		if _, err := Apply(ctx, dsn, previous); err != nil {
			t.Fatal(err)
		}
	}
	var unchanged bool
	if err := conn.QueryRow(ctx, `SELECT ocr_evaluation_consent_revision IS NULL
		FROM evidence_sessions WHERE client_session_id = 'prior-photo'`).Scan(&unchanged); err != nil || !unchanged {
		t.Fatalf("upgrade selected old photo: %v, %v", unchanged, err)
	}
	const bindingMigration = "000524_ocr_evaluation_binding.sql"
	if _, err := conn.Exec(ctx, `INSERT INTO privacy_training_consents
		(contributor_id, contributor_ref, state, terms_version, terms_digest, revision, granted_at, decided_at)
		VALUES ('legacy-v1', 'test-v1', 'GRANTED', 'training-terms-v1', repeat('a', 64), 1, now(), now()),
		       ('legacy-v2', 'test-v2', 'GRANTED', 'training-terms-v2', repeat('b', 64), 1, now(), now())`); err != nil {
		t.Fatal(err)
	}
	bindingSQL, err := fs.ReadFile(dbmigrations.Files, bindingMigration)
	if err != nil {
		t.Fatal(err)
	}
	previous[bindingMigration] = &fstest.MapFile{Data: append(bindingSQL, []byte("\nSELECT 1/0;")...)}
	if _, err := Apply(ctx, dsn, previous); err == nil {
		t.Fatal("injected binding migration failure ignored")
	}
	if err := conn.QueryRow(ctx, `SELECT
		NOT EXISTS(SELECT FROM schema_migrations WHERE version = '000524')
		AND NOT EXISTS(SELECT FROM information_schema.columns WHERE table_name = 'account_contributor_bindings'
			AND column_name = 'binding_instance_id')`).Scan(&clean); err != nil || !clean {
		t.Fatalf("partial binding migration: %v, %v", clean, err)
	}
	previous[bindingMigration].Data = bindingSQL
	for range 2 {
		if _, err := Apply(ctx, dsn, previous); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) = 2 FROM privacy_training_consents
		WHERE ocr_evaluation_binding_id IS NULL
		  AND ((contributor_id = 'legacy-v1' AND purpose = 'TRAINING')
		   OR (contributor_id = 'legacy-v2' AND purpose = 'OCR_EVALUATION'))`).Scan(&unchanged); err != nil || !unchanged {
		t.Fatalf("purpose and binding upgrade: %v, %v", unchanged, err)
	}
}
