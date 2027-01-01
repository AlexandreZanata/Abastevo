//go:build integration

package adapters_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	intelligencedb "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	memberpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

// BR-IDN-040, schedule 10.1. Licence data lives while the person has an access
// and 90 days more. A legal hold is the only extension.
func TestDriverLicenceEndsNinetyDaysAfterTheAccess(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	org := fx.scope.OrgID().String()
	driverLicenceControl(t, fx, router, owner, true)
	change := func(employee string, revision int) {
		t.Helper()
		matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/employees/"+employee+"/driver-profile/change", driverProfileCommand(t, revision, "2099-12-31", "B"), 200, "", "", nil)
	}
	shown := func(employee string) bool {
		t.Helper()
		v := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/employees/"+employee+"/driver-profile/read", map[string]any{}, 200, "", "", nil)
		if v["recorded"] != (v["revision"] != float64(0)) || v["recorded"] != (v["licence_expiry_day"] == "2099-12-31") {
			t.Fatal("half of a profile", v)
		}
		return v["recorded"].(bool)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		tx, err := fx.f.Admin.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		for _, one := range []struct {
			sql  string
			args []any
		}{{`SELECT set_config('anpfuel.org_id',$1,true)`, []any{org}}, {`SET LOCAL session_replication_role=replica`, nil}, {sql, args}} {
			if _, err := tx.Exec(t.Context(), one.sql, one.args...); err != nil {
				t.Fatal(one.sql, err)
			}
		}
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	const day = 24 * time.Hour
	// left is a driver with a licence whose access ended that long ago.
	left := func(ago time.Duration) matrixPerson {
		t.Helper()
		p := matrixNewPerson(t, fx, router)
		change(p.employee, 0)
		if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_memberships SET state='ENDED',end_reason='OFFBOARDED',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, p.member); err != nil {
			t.Fatal(err)
		}
		end := time.Now().Add(-ago)
		exec(`UPDATE org_memberships SET created_at=$3,started_at=$3,ended_at=$4 WHERE org_id=$1 AND id=$2`, org, p.member, end.Add(-day), end)
		exec(`UPDATE org_driver_profiles SET created_at=$3 WHERE org_id=$1 AND employee_id=$2`, org, p.employee, end.Add(-day))
		return p
	}
	hold := func(target any, category string, active bool) {
		t.Helper()
		if err := unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_retention_and_holds(org_id,id,operation_id,record_kind,category,target_id,hold_active,state,reason)
 VALUES($1,$2,$3,'LEGAL_HOLD',$4,$5,$6,CASE WHEN $6 THEN 'HELD' ELSE 'RELEASED' END,'synthetic')`, org, onboardingID(t), onboardingID(t), category, target, active); err != nil {
			t.Fatal(err)
		}
	}
	purge := func(want int64) {
		t.Helper()
		if got, err := memberpg.PurgeDriverLicences(t.Context(), fx.f.RuntimePool(t, 1)); err != nil || got != want {
			t.Fatal("licences deleted", got, want, err)
		}
	}

	active, young, old := matrixNewPerson(t, fx, router), left(90*day-time.Hour), left(90*day+time.Hour)
	change(active.employee, 0)
	// Another access of the same person still runs.
	back := left(200 * day)
	_, second := teamDriver(t, fx.legalFixtureState, back.account)
	exec(`UPDATE org_memberships SET employee_id=$3 WHERE org_id=$1 AND id=$2`, org, second, back.employee)
	// Somebody in the register without any access.
	paper := onboardingID(t)
	if err := unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_employee_identities(org_id,id,state) VALUES($1,$2,'ACTIVE')`, org, paper); err != nil {
		t.Fatal(err)
	}
	change(paper, 0)
	exec(`UPDATE org_driver_profiles SET created_at=$3 WHERE org_id=$1 AND employee_id=$2`, org, paper, time.Now().Add(-400*day))
	held, heldAccess := left(100*day), left(100*day)
	hold(held.employee, "EMPLOYEES", true)
	hold(heldAccess.member, "EMPLOYEES", true)

	for name, one := range map[string]struct {
		employee string
		want     bool
	}{"active": {active.employee, true}, "young": {young.employee, true}, "old": {old.employee, false}, "back": {back.employee, true},
		"paper": {paper, true}, "held": {held.employee, true}, "held by the access": {heldAccess.employee, true}} {
		if shown(one.employee) != one.want {
			t.Error("before the purge", name, "want", one.want)
		}
	}
	// The choice of a driver for a load reads the same facts.
	if err := database.WithOrgTx(t.Context(), fx.f.Runtime, fx.scope, func(tx pgx.Tx) error {
		rows, err := intelligencedb.New(tx).CandidateCredentials(t.Context(), intelligencedb.CandidateCredentialsParams{OrgID: org, Candidates: []string{old.employee, young.employee}})
		for _, row := range rows {
			if (row.Expiry == "") != (row.Employee == old.employee) || (len(row.Categories) == 0) != (row.Employee == old.employee) {
				t.Error("credentials of a candidate", row)
			}
		}
		if len(rows) != 2 {
			t.Error("candidates", len(rows))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, employee := range []string{active.employee, young.employee, back.employee, paper, held.employee, heldAccess.employee} {
		unitSchemaCode(t, unitSchemaExec(t, fx.legalFixtureState, `DELETE FROM org_driver_profiles WHERE org_id=$1 AND employee_id=$2`, org, employee), "55000")
	}
	if _, err := fx.f.Admin.Exec(t.Context(), `TRUNCATE org_driver_profiles`); err == nil {
		t.Error("the database emptied the profiles")
	}
	// A hold of the company without an exact target keeps everybody.
	hold(nil, "FUELINGS", true)
	purge(0)
	hold(nil, "FUELINGS", false)
	purge(1)
	purge(0)
	if shown(old.employee) {
		t.Fatal("deleted licence data is shown")
	}
	// The hold of one ended; the other stays.
	hold(held.employee, "EMPLOYEES", false)
	// A company that registers the licence after the period gets a new one.
	change(held.employee, 0)
	// B-BR-EMP-693: a tab that saw the previous licence must not be able
	// to clear the replacement after the expired profile was deleted.
	matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/employees/"+held.employee+"/driver-profile/change", driverProfileCommand(t, 1, ""), 409, "CONFLICT", "", nil)
	if !shown(held.employee) {
		t.Fatal("new licence data is hidden")
	}
	purge(0)
	var left90 int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_driver_profiles WHERE org_id=$1`, org).Scan(&left90); err != nil || left90 != 6 {
		t.Fatal("profiles kept", left90, err)
	}
}
