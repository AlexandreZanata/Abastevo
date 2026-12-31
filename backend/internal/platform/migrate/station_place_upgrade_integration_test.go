//go:build integration

package migrate

import (
	"errors"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgconn"
)

const stationPlaceIntegrity = "station_place_integrity.sql"

func violates(err error, constraint string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.ConstraintName == constraint
}

func TestAStationKeepsToItsLocationRevision(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	before, name, sql := chainBefore(t, stationPlaceIntegrity)
	if _, err := Apply(ctx, dsn, before); err != nil {
		t.Fatal(err)
	}
	conn := upgradeConn(t, ctx, dsn)
	const station, revision = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-0000000000a1"
	if _, err := conn.Exec(ctx, `
		INSERT INTO directory_stations(id,display_name,state,municipality_code) VALUES
		 ('`+station+`','Synthetic station','MT','5107909'),
		 ('00000000-0000-0000-0000-000000000002','Synthetic station without a place',NULL,NULL);
		INSERT INTO directory_location_revisions(id,station_id,point,quality,provider,source_reference)
		VALUES('`+revision+`','`+station+`','SRID=4326;POINT(-55.5 -11.86)','reviewed','synthetic','test');
		UPDATE directory_stations SET current_point='SRID=4326;POINT(-55.5 -11.86)',current_quality='reviewed',current_revision_id='`+revision+`' WHERE id='`+station+`'`); err != nil {
		t.Fatal(err)
	}
	// A row that breaks the rule stops the release instead of being guessed.
	if _, err := conn.Exec(ctx, `UPDATE directory_stations SET current_revision_id=gen_random_uuid() WHERE state IS NULL`); err != nil {
		t.Fatal(err)
	}
	before[name] = &fstest.MapFile{Data: sql}
	if _, err := Apply(ctx, dsn, before); !violates(err, "directory_stations_current_revision_fkey") {
		t.Fatalf("a position of no revision passed: %v", err)
	}
	var left int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conrelid='directory_stations'::regclass
		AND conname IN ('directory_stations_current_revision_fkey','directory_stations_state_check','directory_stations_municipality_code_check')`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("left %d constraints err=%v", left, err)
	}
	if _, err := conn.Exec(ctx, `UPDATE directory_stations SET current_revision_id=NULL WHERE state IS NULL`); err != nil {
		t.Fatal(err)
	}
	if applied, err := Apply(ctx, dsn, before); err != nil || len(applied) != 1 {
		t.Fatalf("applied %v err=%v", applied, err)
	}
	for constraint, statement := range map[string]string{
		"directory_stations_current_revision_fkey":   `UPDATE directory_stations SET current_revision_id=gen_random_uuid() WHERE id='` + station + `'`,
		"directory_stations_state_check":             `UPDATE directory_stations SET state='mt' WHERE id='` + station + `'`,
		"directory_stations_municipality_code_check": `UPDATE directory_stations SET municipality_code='510790' WHERE id='` + station + `'`,
	} {
		if _, err := conn.Exec(ctx, statement); !violates(err, constraint) {
			t.Fatalf("%s did not hold: %v", constraint, err)
		}
	}
	if _, err := conn.Exec(ctx, `DELETE FROM directory_location_revisions WHERE id='`+revision+`'`); !violates(err, "directory_stations_current_revision_fkey") {
		t.Fatalf("the revision that a station shows was deleted: %v", err)
	}
	// The write path of a new position: revision and station in one statement.
	if _, err := conn.Exec(ctx, `WITH ins AS (
		INSERT INTO directory_location_revisions(id,station_id,point,quality,provider,source_reference,supersedes_id)
		SELECT gen_random_uuid(),id,'SRID=4326;POINT(-55.51 -11.87)','reviewed','synthetic','test',current_revision_id
		FROM directory_stations WHERE id='`+station+`' RETURNING id,station_id,point,quality)
		UPDATE directory_stations s SET current_point=ins.point,current_quality=ins.quality,current_revision_id=ins.id
		FROM ins WHERE s.id=ins.station_id`); err != nil {
		t.Fatal(err)
	}
	if again, err := Apply(ctx, dsn, before); err != nil || len(again) != 0 {
		t.Fatalf("replay %v err=%v", again, err)
	}
}
