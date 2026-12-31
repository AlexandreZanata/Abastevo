//go:build integration

package adapters_test

import (
	"fmt"
	"testing"
)

// The agreement picker must reach the 1,001st homonym in one search even
// though browsing the same directory requires more than twenty pages.
func TestEmployeeSearchBeyondTwentyPagesThroughCompanyHTTP(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	org := fx.scope.OrgID().String()
	path := "/v1/orgs/" + org + "/employees/list"
	const name = "Synthetic Homônimo"
	const prefix = "e1000000-0000-4000-8000-"
	const target = "SYN-DIR-1001"
	south := onboardingID(t)
	if err := unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_units(org_id,id,name,code,time_zone,state)
 VALUES($1,$2,'Synthetic search branch','DIR','UTC','ACTIVE')`, org, south); err != nil {
		t.Fatal(err)
	}
	// Seed only the directory. All reads go through authenticated requests
	// against the composed router with the ordinary runtime database role.
	if err := unitSchemaExec(t, fx.legalFixtureState, `WITH people AS (
 INSERT INTO org_employee_identities(org_id,id,state)
 SELECT $1,($2::text || lpad(n::text,12,'0'))::uuid,'ACTIVE' FROM generate_series(1,1001) n
 RETURNING org_id,id)
 INSERT INTO org_employee_profiles(org_id,employee_id,display_name,registration_number,home_unit_id)
 SELECT org_id,id,$3,'SYN-DIR-' || right(id::text,4),
 CASE WHEN right(id::text,4)='1001' THEN $4::uuid ELSE $5::uuid END FROM people`, org, prefix, name, south, x.unit); err != nil {
		t.Fatal(err)
	}

	// The same name and registration are valid in a second company.
	other := devicesFixtureOn(t, legalFixtureFor(t, fx.f, fx.onboarding, fx.actor, fx.flags))
	// The router validates both companies against the first fixture's frozen
	// clock. A later fixture must not issue a session in its future.
	other.accounts.Clock = fx.accounts.Clock
	peer := matrixNewPerson(t, other, router)
	matrixAssign(t, other, peer, "OWNER", "ORG", "ACTIVE")
	base := "/v1/orgs/" + other.scope.OrgID().String() + "/employees/"
	created := matrixCall(t, other, router, peer, base+"create", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "display_name": name, "registration_number": target,
	}, 201, "", "", nil)
	query := func(search, unit, cursor string) map[string]any {
		body := map[string]any{"state": "ACTIVE", "limit": 50, "search": search}
		if unit != "" {
			body["home_unit_id"] = unit
		}
		if cursor != "" {
			body["cursor"] = cursor
		}
		return body
	}
	direct := func(f deviceFixtureState, actor matrixPerson, route, unit, want string) {
		t.Helper()
		page := matrixCall(t, f, router, actor, route, query("syn-dir-1001", unit, ""), 200, "", "", nil)
		rows := page["items"].([]any)
		if page["next_cursor"] != "" || len(rows) != 1 {
			t.Fatalf("direct registration search returned %d rows or an unexpected cursor", len(rows))
		}
		item := rows[0].(map[string]any)
		if item["id"] != want || item["display_name"] != name || item["registration_number"] != target {
			t.Fatal("registration resolved to the wrong homonym or company")
		}
	}
	last := prefix + "000000001001"
	direct(fx, owner, path, "", last)
	direct(fx, owner, path, south, last)
	direct(other, peer, base+"list", "", created["employee_id"].(string))
	if rows := matrixCall(t, fx, router, owner, path, query(target, x.unit, ""), 200, "", "", nil)["items"].([]any); len(rows) != 0 {
		t.Fatal("home unit filter returned another unit's employee")
	}

	const search = "homonimo"
	cursor := ""
	seen := 0
	for page := 1; page <= 21; page++ {
		response := matrixCall(t, fx, router, owner, path, query(search, "", cursor), 200, "", "", nil)
		rows := response["items"].([]any)
		if len(rows) != min(50, 1001-seen) {
			t.Fatalf("page %d contains %d homonyms", page, len(rows))
		}
		for _, raw := range rows {
			seen++
			item := raw.(map[string]any)
			if item["id"] != fmt.Sprintf("%s%012d", prefix, seen) || item["registration_number"] != fmt.Sprintf("SYN-DIR-%04d", seen) || item["display_name"] != name {
				t.Fatalf("unexpected homonym, duplicate or omission at row %d", seen)
			}
		}
		cursor = response["next_cursor"].(string)
		if (cursor != "") != (page < 21) {
			t.Fatalf("unexpected continuation on page %d", page)
		}
		if page == 1 {
			matrixCall(t, fx, router, owner, path, query(target, "", cursor), 400, "MALFORMED", "", nil)
			matrixCall(t, fx, router, owner, path, query(search, south, cursor), 400, "MALFORMED", "", nil)
			matrixCall(t, other, router, peer, base+"list", query(search, "", cursor), 400, "MALFORMED", "", nil)
		}
	}
	// A query filter cannot turn a unit-scoped grant into directory access.
	manager := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, manager, "FLEET_MANAGER", "UNIT", "ACTIVE")
	matrixCall(t, fx, router, manager, path, query(target, south, ""), 403, "FORBIDDEN", "idn.employee.read", nil)
	matrixCall(t, other, router, owner, base+"list", query(target, "", ""), 404, "NOT_FOUND", "", nil)
	t.Logf("homonyms=%d pages=21 pageSize=50 directSearchRequests=1 companies=2 units=2 refusedCursorChanges=3", seen)
}
