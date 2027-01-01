//go:build integration

package adapters_test

import (
	"strings"
	"testing"
)

const maintenancePlanSave = "/maintenance/plans/save"

// BR-MAINT-002: a plan asks only for what the vehicle can measure. The vehicle
// of the fixture has an odometer and no hour meter.
func TestAPlanNeedsTheMeterOfEachTrigger(t *testing.T) {
	x := payableHTTP(t)
	stored := func() string {
		return x.value(t, `SELECT (SELECT count(*) FROM org_maintenance_plans WHERE org_id=$1)||'/'||(SELECT count(*) FROM org_maintenance_occurrences WHERE org_id=$1)`)
	}
	save := func(asset string, fields map[string]any, status int, code string) {
		t.Helper()
		body := map[string]any{"action": "SAVE", "asset_id": asset, "name": "Synthetic service", "baseline_day": daysAgo(10)}
		for key, value := range fields {
			body[key] = value
		}
		x.ask(t, x.owner, maintenancePlanSave, advanceCommand(t, 0, body), status, code)
	}
	reading := x.lastReading(t)
	distance := map[string]any{"distance_interval_m": 10000000, "distance_lead_m": 1000000, "baseline_odometer_m": reading, "current_odometer_m": reading}
	hours := map[string]any{"hour_interval_s": 900000, "hour_lead_s": 90000, "baseline_hour_s": 0, "current_hour_s": 0}
	days := map[string]any{"time_interval_days": 100, "time_lead_days": 10}
	unmetered := matrixAssignableAsset(t, x.deviceFixtureState, x.router, x.owner)

	save(x.vehicle.AssetID, hours, 422, "METER_REQUIRED")
	save(unmetered, distance, 422, "METER_REQUIRED")
	save(unmetered, hours, 422, "METER_REQUIRED")
	// One trigger that the vehicle measures does not carry the other one.
	both := map[string]any{}
	for _, fields := range []map[string]any{distance, hours} {
		for key, value := range fields {
			both[key] = value
		}
	}
	save(x.vehicle.AssetID, both, 422, "METER_REQUIRED")
	if got := stored(); got != "0/0" {
		t.Fatal("a refused plan left a record", got)
	}
	save(x.vehicle.AssetID, distance, 200, "")
	save(unmetered, days, 200, "")
	// A meter that left the vehicle measures nothing.
	plantRow(t, x.f, `UPDATE org_meters SET removed_at=clock_timestamp(),removal_operation_id=id WHERE org_id=$1 AND asset_id=$2`, x.org, x.vehicle.AssetID)
	save(x.vehicle.AssetID, distance, 422, "METER_REQUIRED")
	if got := stored(); got != "2/2" {
		t.Fatal("stored plans", got)
	}
}

// BR-MAINT-006: a plan has one open occurrence, whatever state it is in, and
// any number of ended ones.
func TestAPlanHasOneOpenOccurrence(t *testing.T) {
	x := payableHTTP(t)
	plan, first, _ := x.plan(t, map[string]any{"time_interval_days": 100, "time_lead_days": 10, "baseline_day": daysAgo(10)})
	copied := func(state string) error {
		return supplierAdminExec(t, x.f.Admin, x.org, `INSERT INTO org_maintenance_occurrences
 SELECT (jsonb_populate_record(o,jsonb_build_object('id',gen_random_uuid(),'sequence',(SELECT max(sequence)+1 FROM org_maintenance_occurrences WHERE org_id=o.org_id AND plan_id=o.plan_id),'state',$3::text,'revision',1))).*
 FROM org_maintenance_occurrences o WHERE o.org_id=$1 AND o.id=$2`, x.org, first, state)
	}
	for _, state := range []string{"UPCOMING", "DUE", "OVERDUE"} {
		if err := copied(state); err == nil || !strings.Contains(err.Error(), "org_maint_occ_one_open") {
			t.Fatal("a second open occurrence", state, err)
		}
	}
	for _, state := range []string{"DONE", "SKIPPED"} {
		if err := copied(state); err != nil {
			t.Fatal("an ended occurrence", state, err)
		}
	}
	// The end of a service opens the next one in the same step.
	_, complete := x.repair(t, x.vehicle.AssetID, first)
	complete(3)
	if got := x.value(t, `SELECT count(*) FILTER(WHERE state IN('UPCOMING','DUE','OVERDUE'))||'/'||count(*) FROM org_maintenance_occurrences WHERE org_id=$1 AND plan_id=$2`, plan); got != "1/4" {
		t.Fatal("open and stored occurrences", got)
	}
}

// BR-MAINT-042: an insurance policy and its claim take no amount and no detail
// of another person, and they never become a cost.
func TestInsuranceKeepsNoMoneyAndNoThirdParty(t *testing.T) {
	x := payableHTTP(t)
	policy := func(more map[string]any) map[string]any {
		body := map[string]any{"action": "INSURANCE_SAVE", "policy_number": "Synthetic 7", "insurer_name": "Synthetic insurer", "valid_from": daysAgo(10), "expiry_day": daysAgo(-300), "asset_ids": []string{x.vehicle.AssetID}}
		for key, value := range more {
			body[key] = value
		}
		return advanceCommand(t, 0, body)
	}
	for _, field := range []string{"premium_cents", "deductible_cents", "indemnity_cents", "paid_cents", "third_party_name", "third_party_document"} {
		x.ask(t, x.owner, maintenancePlanSave, policy(map[string]any{field: 1000}), 400, "MALFORMED")
	}
	costs := x.costs(t)
	id := x.ask(t, x.owner, maintenancePlanSave, policy(nil), 200, "")["result"].(map[string]any)["policy_id"].(string)
	x.ask(t, x.owner, maintenancePlanSave, advanceCommand(t, 0, map[string]any{"action": "INSURANCE_CLAIM", "policy_id": id, "claim_state": "SETTLED"}), 200, "")
	if got := x.costs(t); got != costs {
		t.Fatal("a policy or a claim became a cost", got, costs)
	}
	if got := x.value(t, `SELECT COALESCE(string_agg(column_name,','),'') FROM information_schema.columns WHERE $1::text<>'' AND table_name='org_insurance_policies' AND column_name ~ '(cent|amount|value|premium|deduct|indemn|third|name|person|document)' AND column_name<>'insurer_name'`); got != "" {
		t.Fatal("the policy stores", got)
	}
}
