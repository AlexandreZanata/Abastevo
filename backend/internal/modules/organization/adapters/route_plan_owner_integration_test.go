//go:build integration

package adapters_test

import (
	"testing"
	"time"
)

// TestRoutePlanBelongsToItsOwnCompany holds BR-ROUTE-001: a plan names one trip
// or one mission of the company that saves it. An owner of a second company, with
// every permission there, reaches neither record of the first.
func TestRoutePlanBelongsToItsOwnCompany(t *testing.T) {
	x := trackingFixture(t)
	fx := x.deviceFixtureState
	grantMissionTables(t, fx.legalFixtureState)
	router := trackRouter(t, x)
	org := x.scope.OrgID().String()
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	starts := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	mission := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/missions/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "unit_id": x.unit,
		"title": "Entrega sintética", "starts_at": starts.Format(time.RFC3339Nano), "ends_at": starts.Add(time.Hour).Format(time.RFC3339Nano)}, 201, "", "", nil)["mission_id"].(string)

	second := fx
	second.legalFixtureState = legalFixtureFor(t, fx.f, fx.onboarding, fx.actor, fx.flags)
	otherOrg := second.scope.OrgID().String()
	stranger := matrixNewPerson(t, second, router)
	matrixAssign(t, second, stranger, "OWNER", "ORG", "ACTIVE")
	trip := x.trip
	const waypoints = `[{"sequence":1,"label":"Origem","source":"COORDINATES","lat_e7":-100000000,"lon_e7":-500000000},{"sequence":2,"label":"Destino","source":"COORDINATES","lat_e7":-101000000,"lon_e7":-501000000}]`
	save := func(person matrixPerson, company, kind, id string, revision any, status int, code string) {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "owner_kind": kind, "owner_id": id,
			"waypoints": []map[string]any{{"sequence": 1, "label": "Origem", "source": "COORDINATES", "lat_e7": -100000000, "lon_e7": -500000000}, {"sequence": 2, "label": "Destino", "source": "COORDINATES", "lat_e7": -101000000, "lon_e7": -501000000}},
			"options":   map[string]any{"avoid_toll": false, "avoid_motorway": false, "avoid_ferry": false, "avoid_unpaved": false}}
		if revision != nil {
			body["revision"] = revision
		}
		matrixCall(t, fx, router, person, "/v1/orgs/"+company+"/routes/plans/save", body, status, code, "", nil)
	}
	for _, record := range []struct{ kind, id string }{{"TRIP", trip}, {"MISSION", mission}} {
		save(stranger, otherOrg, record.kind, record.id, nil, 404, "NOT_FOUND")
		save(owner, org, record.kind, record.id, nil, 200, "")
		// Also once the plan exists, and through the address of the first company.
		save(stranger, otherOrg, record.kind, record.id, 1, 404, "NOT_FOUND")
		save(stranger, org, record.kind, record.id, 1, 404, "NOT_FOUND")
		matrixCall(t, fx, router, stranger, "/v1/orgs/"+otherOrg+"/routes/plans/read", map[string]any{"owner_kind": record.kind, "owner_id": record.id}, 404, "NOT_FOUND", "", nil)
		// The table holds the rule without the code above it.
		unitSchemaCode(t, unitSchemaExec(t, second.legalFixtureState, `INSERT INTO org_route_plans(org_id,id,owner_kind,owner_id,revision,waypoints) VALUES($1,$2,$3,$4,1,$5)`, otherOrg, onboardingID(t), record.kind, record.id, waypoints), "23503")
	}
	// A trip is no mission, and no record is no owner.
	save(owner, org, "MISSION", trip, nil, 404, "NOT_FOUND")
	save(owner, org, "TRIP", mission, nil, 404, "NOT_FOUND")
	save(owner, org, "TRIP", onboardingID(t), nil, 404, "NOT_FOUND")
	var plans, companies, owners int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*),count(DISTINCT org_id),count(DISTINCT (owner_kind,owner_id)) FROM org_route_plans`).Scan(&plans, &companies, &owners); err != nil || plans != 2 || companies != 1 || owners != 2 {
		t.Fatal("route plans", plans, companies, owners, err)
	}
	unitSchemaCode(t, unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_route_plans(org_id,id,owner_kind,owner_id,revision,waypoints) VALUES($1,$2,'ROUTE',$3,1,$4)`, org, onboardingID(t), trip, waypoints), "23514")
}
