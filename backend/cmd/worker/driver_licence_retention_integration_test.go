//go:build integration

package main

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// The daily retention of the real worker, with the privileges of its login,
// reaches every company and deletes only the licence data that is due
// (BR-IDN-040): not the one of an invitation that nobody used, of a record
// merged into somebody with access, or of a company under a legal hold.
func TestWorkerDeletesTheDueLicenceDataOfEveryCompany(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	pool := freshNativeWorkerDB(t)
	const first, second, third = 1, 2, 3
	const due, invited, merged, survivor = 10, 20, 30, 40
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, company := range []int{first, second, third} {
		exec(`SELECT set_config('anpfuel.org_id',$1,true)`, linkID(company, 1))
		exec(`INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,suspension_reason) VALUES($1,true,'Synthetic','UTC','{}','PENDING_SETUP','')`, linkID(company, 1))
	}
	// Periods of months ago have no command.
	exec(`SET LOCAL session_replication_role=replica`)
	for _, company := range []int{first, second, third} {
		org := linkID(company, 1)
		exec(`INSERT INTO org_employee_identities(org_id,id,state,merged_into) VALUES($1,$2,'ACTIVE',NULL),($1,$3,'ACTIVE',NULL),($1,$5,'ACTIVE',NULL),($1,$4,'TERMINATED',$5)`,
			org, linkID(company, due), linkID(company, invited), linkID(company, merged), linkID(company, survivor))
		exec(`INSERT INTO org_memberships(org_id,id,employee_id,account_id,access_model,state,end_reason,created_at,started_at,ended_at)
			VALUES($1,$2,$2,gen_random_uuid(),'EXISTING_ACCOUNT','ENDED','LEFT',now()-interval '400 days',now()-interval '400 days',now()-interval '91 days'),
			($1,$3,$3,NULL,'EXISTING_ACCOUNT','ENDED','ADMISSION_ENDED',now()-interval '400 days',NULL,now()-interval '91 days'),
			($1,$4,$4,gen_random_uuid(),'EXISTING_ACCOUNT','ENDED','LEFT',now()-interval '400 days',now()-interval '400 days',now()-interval '91 days'),
			($1,$5,$5,gen_random_uuid(),'EXISTING_ACCOUNT','ACTIVE','',now()-interval '400 days',now()-interval '400 days',NULL)`,
			org, linkID(company, due), linkID(company, invited), linkID(company, merged), linkID(company, survivor))
		exec(`INSERT INTO org_driver_profiles(org_id,employee_id,licence_categories,licence_expiry_day,revision,operation_id,created_at)
			SELECT org_id,id,'{B}','2099-12-31',1,gen_random_uuid(),now()-interval '300 days' FROM org_employee_identities WHERE org_id=$1`, org)
	}
	exec(`INSERT INTO org_retention_and_holds(org_id,id,operation_id,record_kind,category,hold_active,state) VALUES($1,gen_random_uuid(),gen_random_uuid(),'LEGAL_HOLD','EMPLOYEES',true,'HELD')`, linkID(second, 1))
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}

	log := startWorker(t, workerLogin(t, pool))
	for deadline := time.Now().Add(60 * time.Second); !bytes.Contains(log(), []byte("retention sweep")); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no retention pass\n%s", log())
		}
	}
	rows, err := pool.Query(t.Context(), `SELECT employee_id::text FROM org_driver_profiles ORDER BY employee_id`)
	if err != nil {
		t.Fatal(err)
	}
	left, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{linkID(first, invited), linkID(first, merged), linkID(first, survivor),
		linkID(second, due), linkID(second, invited), linkID(second, merged), linkID(second, survivor),
		linkID(third, invited), linkID(third, merged), linkID(third, survivor)}; !slices.Equal(left, want) {
		t.Errorf("licence data left: %v\n%s", left, log())
	}
	if !bytes.Contains(log(), []byte(`"company-driver-licences/purged":2`)) {
		t.Errorf("the pass does not count its category\n%s", log())
	}
}
