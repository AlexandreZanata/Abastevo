//go:build integration

package migrate

import (
	"io/fs"
	"testing"
	"testing/fstest"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5"
)

func TestTrackingScaleUpgradeRecovery(t *testing.T) {
	ctx := t.Context()
	dsn := freshDB(t, testDSN(t))
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	targets := map[string]string{
		"000553_directory_read_keys.sql":      "directory_nearby_versions",
		"000554_community_mission_prices.sql": "community_mission_prices",
		"000555_wake_queues.sql":              "wake_job_lane",
		"000557_checklist_evidence.sql":       "checklist_photo_identity",
		"000559_advance_proposals.sql":        "org_advance_proposals",
		"000561_fueling_tank_declaration.sql": "org_keep_tank_declaration",
		"000558_field_gps_decisions.sql":      "org_field_gps_decisions",
		"000560_workshop_history.sql":         "org_work_order_pages",
		"000556_tracking_scale.sql":           "org_tracking_replay_delta",
		"000562_tracking_alert_cases.sql":     "org_tracking_alert_cases",
		"000563_tracker_signal_quality.sql":   "org_tracker_signal_windows",
		"000564_telematics_expiry.sql":        "org_tracker_service_expiry",
	}
	chain := fstest.MapFS{}
	validated := 0
	for _, name := range files {
		raw, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		chain[name] = &fstest.MapFile{Data: raw}
		relation, ok := targets[name]
		if !ok {
			continue
		}
		// Pre-upgrade component records could have distinct literal serials
		// that normalize to the same label. A search index cannot erase either.
		if name == "000560_workshop_history.sql" {
			if _, err := conn.Exec(ctx, `BEGIN;
			 SET LOCAL session_replication_role=replica;
			 INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,suspension_reason)
			 VALUES('00000000-0000-0000-0000-000000000533',true,'Synthetic workshop','UTC','{OTHER}','ACTIVE','');
			 SET LOCAL session_replication_role=origin;
			 SET LOCAL anpfuel.org_id='00000000-0000-0000-0000-000000000533';
			 INSERT INTO org_fleet_components(org_id,id,operation_id,kind,serial_number,position,state)
			 SELECT '00000000-0000-0000-0000-000000000533',gen_random_uuid(),gen_random_uuid(),'TYRE',serial,slot,'INSTALLED'
			 FROM (VALUES(' pn  42 ','D  1'),('PN 42','D 1')) AS old(serial,slot);
			 COMMIT`); err != nil {
				t.Fatal(err)
			}
		}
		chain[name].Data = append(raw, []byte("\nSELECT 1/0;")...)
		if _, err := Apply(ctx, dsn, chain); err == nil {
			t.Fatal("injected failure ignored", name)
		}
		check := func(applied bool) {
			t.Helper()
			var installed, version bool
			if err := conn.QueryRow(ctx, `SELECT to_regclass($1::text) IS NOT NULL OR EXISTS(SELECT FROM pg_proc WHERE proname=$1::text AND pronamespace='public'::regnamespace), EXISTS(SELECT FROM schema_migrations WHERE version=$2)`, relation, name[:6]).Scan(&installed, &version); err != nil || installed != applied || version != applied {
				t.Fatal("partial migration", name, applied, err)
			}
			if name == "000560_workshop_history.sql" {
				var intact bool
				var indexCount int
				if err := conn.QueryRow(ctx, `SELECT
				 count(*)=2 AND count(*) FILTER(WHERE serial_number=' pn  42 ' AND position='D  1')=1 AND
				 count(*) FILTER(WHERE serial_number='PN 42' AND position='D 1')=1,
				 (SELECT count(*) FROM pg_indexes WHERE schemaname='public'
				   AND indexname IN ('org_component_labels','org_component_positions')
				   AND indexdef LIKE '%regexp_replace%' AND indexdef NOT LIKE 'CREATE UNIQUE%')
				 FROM org_fleet_components WHERE org_id='00000000-0000-0000-0000-000000000533'`).Scan(&intact, &indexCount); err != nil ||
					!intact || applied && indexCount != 2 || !applied && indexCount != 0 {
					t.Fatal("legacy component labels or search indexes changed unexpectedly", applied, intact, indexCount, err)
				}
			}
		}
		check(false)
		chain[name].Data = raw
		for range 2 {
			if _, err := Apply(ctx, dsn, chain); err != nil {
				t.Fatal(name, err)
			}
			check(true)
		}
		validated++
	}
	if validated != len(targets) {
		t.Fatal("missing migration")
	}
}
