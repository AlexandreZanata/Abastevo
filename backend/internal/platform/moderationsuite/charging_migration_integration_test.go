//go:build integration

package moderationsuite

import (
	"context"
	"testing"
	"testing/fstest"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// Migrations 000369 and 000370 leave no earlier note public and no unanswered
// report without a case, and they touch nothing else in the queue.
func TestExistingChargingNotesWaitForAReview(t *testing.T) {
	ctx := context.Background()
	entries, err := dbmigrations.Files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	before := fstest.MapFS{}
	for _, entry := range entries {
		if name := entry.Name(); name < "000369" {
			data, err := dbmigrations.Files.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			before[name] = &fstest.MapFile{Data: data}
		}
	}
	f := orgtest.NewWithMigrations(t, before)
	if _, err := f.Admin.Exec(ctx, `INSERT INTO accounts(id,alias,status) VALUES
 ('aaaaaaaa-1111-4111-8111-0000000000a1','writer','active'),('aaaaaaaa-1111-4111-8111-0000000000a2','reader','active');
INSERT INTO charging_observations(id,account_id,connector_code,condition,observed_day,note,deleted,hidden_at) VALUES
 ('cccccccc-1111-4111-8111-000000000001','aaaaaaaa-1111-4111-8111-0000000000a1','CCS2','STANDARD',current_date,'written',false,NULL),
 ('cccccccc-1111-4111-8111-000000000002','aaaaaaaa-1111-4111-8111-0000000000a1','CCS2','STANDARD',current_date,' ',false,NULL),
 ('cccccccc-1111-4111-8111-000000000003','aaaaaaaa-1111-4111-8111-0000000000a1','CCS2','STANDARD',current_date,'withdrawn',true,NULL),
 ('cccccccc-1111-4111-8111-000000000004','aaaaaaaa-1111-4111-8111-0000000000a1','CCS2','STANDARD',current_date,'hidden',false,now()),
 ('cccccccc-1111-4111-8111-000000000005','aaaaaaaa-1111-4111-8111-0000000000a1','CCS2','STANDARD',current_date,'',false,NULL);
INSERT INTO charging_observation_reports(id,account_id,observation_id,reason,detail) VALUES
 (gen_random_uuid(),'aaaaaaaa-1111-4111-8111-0000000000a2','cccccccc-1111-4111-8111-000000000005','SPAM','private words');
INSERT INTO moderation_cases(id,target_type,target_id,status,priority,reason,detail,opened_at,policy_version) VALUES
 ('dddddddd-1111-4111-8111-000000000001','COMMUNITY_ACCOUNT','aaaaaaaa-1111-4111-8111-0000000000a1','OPEN','P2','SPAM','',now(),'moderation-v1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := migratetest.Apply(ctx, f.AdminDSN, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	var cases string
	if err := f.Admin.QueryRow(ctx, `SELECT string_agg(target_type||' '||right(target_id,1)||' '||priority||' '||reason||' '||detail||' '||status, '; ' ORDER BY target_type, target_id) FROM moderation_cases`).Scan(&cases); err != nil {
		t.Fatal(err)
	}
	const want = "CHARGING_OBSERVATION 1 P3 NOTE_REVIEW charging observation OPEN; " +
		"CHARGING_OBSERVATION 5 P2 SPAM charging observation OPEN; COMMUNITY_ACCOUNT 1 P2 SPAM  OPEN"
	if cases != want {
		t.Errorf("cases %q\nwant  %q", cases, want)
	}
	var approved int
	if err := f.Admin.QueryRow(ctx, `SELECT count(*) FROM charging_observations WHERE note_approved_revision IS NOT NULL`).Scan(&approved); err != nil || approved != 0 {
		t.Errorf("%d earlier notes approved, %v", approved, err)
	}
}
