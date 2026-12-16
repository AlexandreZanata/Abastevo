//go:build integration

package migrate

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
)

func TestSystemCameraDeadlineMigrationRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dsn := freshDB(t, testDSN(t))
	const upgrade = "000307_system_camera_deadline.sql"
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	chain := fstest.MapFS{}
	for _, name := range files {
		if name >= upgrade {
			continue
		}
		body, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		chain[name] = &fstest.MapFile{Data: body}
	}
	if _, err := Apply(ctx, dsn, chain); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `INSERT INTO directory_stations(id,display_name)
        VALUES ('00000000-0000-4000-8000-000000000101','Synthetic camera station');
        INSERT INTO community_photo_captures(id,contributor_ref,key_id,client_capture_id,station_id,
            issued_at,camera_expires_at,expires_at,policy_version)
        VALUES ('00000000-0000-4000-8000-000000000102','owner','key','existing',
            '00000000-0000-4000-8000-000000000101',now(),now()+interval '2 minutes',
            now()+interval '24 hours','photo-capture-community-v2')`); err != nil {
		t.Fatal(err)
	}
	const stretch = `UPDATE community_photo_captures SET camera_expires_at = issued_at + interval '10 minutes'`
	if _, err := conn.Exec(ctx, stretch); err == nil {
		t.Fatal("previous schema allowed extended receipt")
	}
	body, err := fs.ReadFile(dbmigrations.Files, upgrade)
	if err != nil {
		t.Fatal(err)
	}
	chain[upgrade] = &fstest.MapFile{Data: append(body, []byte("\nSELECT 1 / 0;\n")...)}
	if _, err := Apply(ctx, dsn, chain); err == nil {
		t.Fatal("injected failure committed")
	}
	if _, err := conn.Exec(ctx, stretch); err == nil {
		t.Fatal("failed upgrade left expanded window")
	}
	chain[upgrade] = &fstest.MapFile{Data: body}
	applied, err := Apply(ctx, dsn, chain)
	if err != nil || len(applied) != 1 || applied[0] != "000307" {
		t.Fatalf("retry=%v err=%v", applied, err)
	}
	var unchanged bool
	if err := conn.QueryRow(ctx, `SELECT camera_expires_at=issued_at+interval '2 minutes'
        AND expires_at=issued_at+interval '24 hours' FROM community_photo_captures WHERE client_capture_id='existing'`).Scan(&unchanged); err != nil || !unchanged {
		t.Fatalf("existing deadlines altered: %v", err)
	}
	if _, err := conn.Exec(ctx, stretch); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		`UPDATE community_photo_captures SET policy_version='photo-capture-v1'`,
		`UPDATE community_photo_captures SET policy_version='photo-capture-ui-test-v1'`,
		`UPDATE community_photo_captures SET camera_expires_at=issued_at+interval '10 minutes 1 second'`,
		`UPDATE community_photo_captures SET camera_expires_at=issued_at+interval '5 minutes'`,
		`UPDATE community_photo_captures SET camera_expires_at=issued_at`,
		`UPDATE community_photo_captures SET expires_at=issued_at+interval '24 hours 1 second'`,
	} {
		if _, err := conn.Exec(ctx, invalid); err == nil {
			t.Fatalf("invalid deadline accepted: %s", invalid)
		}
	}
	if applied, err := Apply(ctx, dsn, chain); err != nil || len(applied) != 0 {
		t.Fatalf("replay=%v err=%v", applied, err)
	}
}
