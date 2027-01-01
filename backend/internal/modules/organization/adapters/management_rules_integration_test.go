//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
)

// plantRow stores a past or a state that no command reaches within a test.
func plantRow(t *testing.T, f *orgtest.Fixture, statement string, args ...any) {
	t.Helper()
	if err := pgx.BeginFunc(t.Context(), f.Admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role=replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), statement, args...)
		return err
	}); err != nil {
		t.Fatal(statement, err)
	}
}

// send answers a call whose refusal carries more than one detail, or that runs
// beside the test.
func (x payableState) send(who matrixPerson, path string, body map[string]any) (int, map[string]any) {
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+x.base+path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", deviceTestOrigin)
	r.Header.Set("X-CSRF", who.csrf)
	r.AddCookie(who.cookie)
	w := httptest.NewRecorder()
	x.router.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// anotherVehicle copies the vehicle of the fixture with its whole history.
func (x payableState) anotherVehicle(t *testing.T) string {
	t.Helper()
	id := onboardingID(t)
	plantRow(t, x.f, `INSERT INTO org_assets SELECT c.* FROM org_assets a,jsonb_populate_record(a,jsonb_build_object('id',$3::text,'plate','','plate_key','','fleet_number','SYN-'||left($3::text,8),'fleet_key','SYN'||left($3::text,8))) c WHERE a.org_id=$1 AND a.id=$2`,
		x.org, x.vehicle.AssetID, id)
	plantRow(t, x.f, `INSERT INTO org_asset_revisions SELECT c.* FROM org_asset_revisions a,jsonb_populate_record(a,jsonb_build_object('asset_id',$3::text)) c WHERE a.org_id=$1 AND a.asset_id=$2`,
		x.org, x.vehicle.AssetID, id)
	return id
}

// inServiceSince moves the whole history of a vehicle to an instant.
func (x payableState) inServiceSince(t *testing.T, asset string, days int) {
	t.Helper()
	plantRow(t, x.f, `UPDATE org_asset_revisions SET created_at=clock_timestamp()-make_interval(days=>$3)+revision*interval '1 millisecond' WHERE org_id=$1 AND asset_id=$2`, x.org, asset, days)
}

// stopped stores a work order that keeps the vehicle in the workshop.
func (x payableState) stopped(t *testing.T, asset string, from, to float64) string {
	t.Helper()
	id := onboardingID(t)
	plantRow(t, x.f, `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id,expense_id,hold_open,hold_started_at,hold_ended_at)
 VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic repair',CASE WHEN $6::float8=0 THEN 'IN_EXECUTION' ELSE 'CLOSED' END,$4,CASE WHEN $6<>0 THEN $2::uuid END,$6=0,clock_timestamp()-make_interval(secs=>86400*$5::float8),CASE WHEN $6<>0 THEN clock_timestamp()-make_interval(secs=>86400*$6) END)`,
		x.org, id, asset, x.owner.member, from, to)
	return id
}

// BR-MAINT-035, BR-KPI-003, BR-KPI-005, IND-012: the availability of the fleet
// adds up what each vehicle was in service and stopped. A company that never
// recorded a stop has no history to show.
func TestFleetAvailabilityCountsEachVehicleOnItsOwn(t *testing.T) {
	x := payableHTTP(t)
	shown := func(t *testing.T, want string) {
		t.Helper()
		v := x.amends.kpis(t, map[string]any{"dimension": "ORG"})["IND-012"]
		got := fmt.Sprint(v["status"], " ", v["display_value"])
		if v["status"] != "COMPUTED" {
			got = fmt.Sprint(v["status"], " ", v["insufficiency_reason"])
		}
		if got != want {
			t.Fatal("availability", got, "want", want, v)
		}
	}
	first, second := x.vehicle.AssetID, x.anotherVehicle(t)
	x.inServiceSince(t, first, 40)
	x.inServiceSince(t, second, 40)
	shown(t, "INSUFFICIENT_DATA NO_AVAILABILITY_HISTORY")
	// A stop that ended before the period says nothing about it.
	x.stopped(t, first, 39, 38)
	shown(t, "INSUFFICIENT_DATA NO_AVAILABILITY_HISTORY")

	clear := func() { plantRow(t, x.f, `DELETE FROM org_work_orders WHERE org_id=$1`, x.org) }
	clear()
	x.stopped(t, first, 15, 0)
	x.stopped(t, second, 15, 0)
	shown(t, "COMPUTED 50.0")
	clear()
	x.stopped(t, first, 35, 0)
	x.stopped(t, second, 35, 0)
	shown(t, "COMPUTED 0.0")

	// The second one entered service ten days ago and stopped for five.
	clear()
	x.inServiceSince(t, second, 10)
	x.stopped(t, second, 5, 0)
	shown(t, "COMPUTED 87.5")
	// Stops of one vehicle that overlap count once, a block included.
	x.stopped(t, second, 4, 3)
	plantRow(t, x.f, `INSERT INTO org_asset_blocks(org_id,id,asset_id,reason_kind,valid_from,valid_to,operation_id,blocked_by)
 VALUES($1,$2,$3,'SAFETY',clock_timestamp()-interval '6 days',clock_timestamp()-interval '4 days',$2,$4)`, x.org, onboardingID(t), second, x.owner.account)
	shown(t, "COMPUTED 85.0")
	plantRow(t, x.f, `DELETE FROM org_asset_blocks WHERE org_id=$1`, x.org)

	// It left service five days ago with the order still open.
	clear()
	plantRow(t, x.f, `INSERT INTO org_asset_revisions SELECT c.* FROM org_asset_revisions a,jsonb_populate_record(a,jsonb_build_object('revision',a.revision+1,'operation_id',$3::text,'created_at',clock_timestamp()-interval '5 days','snapshot',jsonb_set(a.snapshot,'{state}','"INACTIVE"'))) c
 WHERE a.org_id=$1 AND a.asset_id=$2 ORDER BY a.revision DESC LIMIT 1`, x.org, second, onboardingID(t))
	x.stopped(t, second, 7, 0)
	shown(t, "COMPUTED 94.3")
	// Out of service all along, it leaves the count and the first one stays.
	x.inServiceSince(t, second, 90)
	shown(t, "INSUFFICIENT_DATA NO_AVAILABILITY_HISTORY")
	x.stopped(t, first, 3, 0)
	shown(t, "COMPUTED 90.0")
}

// BR-FLEET-010, B-BR-EMP-205: a vehicle with a work order that did not end
// stays in service, and the refusal names the kind of work and nothing else.
func TestOpenWorkOrderKeepsTheVehicleInService(t *testing.T) {
	x := payableHTTP(t)
	asset := x.vehicle.AssetID
	order := x.ask(t, x.owner, "/maintenance/work-orders/save", advanceCommand(t, 0, map[string]any{"action": "CREATE", "asset_id": asset, "description": "Synthetic repair"}), 200, "")["result"].(map[string]any)["work_order_id"].(string)
	revision := func() int {
		n, err := strconv.Atoi(x.value(t, `SELECT revision::text FROM org_assets WHERE org_id=$1 AND id=$2`, asset))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	state := func(value string) {
		t.Helper()
		plantRow(t, x.f, `UPDATE org_work_orders SET state=$3::text,expense_id=CASE WHEN $3='CLOSED' THEN id END WHERE org_id=$1 AND id=$2`, x.org, order, value)
	}
	leaving := map[string]map[string]any{
		"deactivate": {"reason": "Synthetic idle"},
		"dispose":    {"reason": "Synthetic sale", "kind": "SALE", "disposed_at": time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)},
	}
	for _, open := range []string{"DRAFT", "REQUESTED", "QUOTED", "APPROVED", "SCHEDULED", "IN_EXECUTION", "COMPLETED"} {
		t.Run(open, func(t *testing.T) {
			state(open)
			for command, fields := range leaving {
				matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+"/fleet/assets/"+asset+"/"+command, advanceCommand(t, revision(), fields), 409, "ASSET_HAS_OPEN_OPERATIONS", "open_operations:WORK_ORDER", nil)
			}
		})
	}
	for _, ended := range []string{"CLOSED", "REJECTED", "CANCELLED"} {
		t.Run(ended, func(t *testing.T) {
			state(ended)
			x.ask(t, x.owner, "/fleet/assets/"+asset+"/deactivate", advanceCommand(t, revision(), leaving["deactivate"]), 200, "")
			x.ask(t, x.owner, "/fleet/assets/"+asset+"/reactivate", advanceCommand(t, revision(), nil), 200, "")
		})
	}
	t.Run("order of another vehicle", func(t *testing.T) {
		state("REQUESTED")
		plantRow(t, x.f, `UPDATE org_work_orders SET asset_id=$3 WHERE org_id=$1 AND id=$2`, x.org, order, x.anotherVehicle(t))
		x.ask(t, x.owner, "/fleet/assets/"+asset+"/deactivate", advanceCommand(t, revision(), leaving["deactivate"]), 200, "")
		x.ask(t, x.owner, "/fleet/assets/"+asset+"/reactivate", advanceCommand(t, revision(), nil), 200, "")
	})
	t.Run("order that is being stored", func(t *testing.T) {
		answer, body := make(chan int, 1), advanceCommand(t, revision(), leaving["deactivate"])
		if err := database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id) VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic repair','REQUESTED',$4)`,
				x.org, onboardingID(t), asset, x.owner.member); err != nil {
				return err
			}
			go func() {
				status, _ := x.send(x.owner, "/fleet/assets/"+asset+"/deactivate", body)
				answer <- status
			}()
			waitLockWaiters(t, missionState{tripState: tripState{selfIntakeState: x.selfIntakeState}}, 1)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if got := <-answer; got != http.StatusConflict {
			t.Fatal("the vehicle left service while its order was stored", got)
		}
	})
	t.Run("disposed vehicle is not archived", func(t *testing.T) {
		plantRow(t, x.f, `DELETE FROM org_work_orders WHERE org_id=$1`, x.org)
		x.ask(t, x.owner, "/fleet/assets/"+asset+"/dispose", advanceCommand(t, revision(), leaving["dispose"]), 200, "")
		x.stopped(t, asset, 1, 0)
		matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+"/fleet/assets/"+asset+"/archive", advanceCommand(t, revision(), nil), 409, "ASSET_HAS_OPEN_OPERATIONS", "open_operations:WORK_ORDER", nil)
		plantRow(t, x.f, `DELETE FROM org_work_orders WHERE org_id=$1`, x.org)
		x.ask(t, x.owner, "/fleet/assets/"+asset+"/archive", advanceCommand(t, revision(), nil), 200, "")
	})
}

// BR-MAINT-038, B-BR-EMP-577: the state of a document or licence is read from
// the calendar of its unit each time, and a renewal ends the older one.
func TestExpiryStateFollowsTheCalendar(t *testing.T) {
	x := payableHTTP(t)
	const plans = "/maintenance/plans/"
	// Fourteen hours ahead of UTC, the unit is often one day ahead too.
	plantRow(t, x.f, `UPDATE org_units SET time_zone='Pacific/Kiritimati' WHERE org_id=$1`, x.org)
	day := func(offset int) string {
		return x.value(t, `SELECT ((clock_timestamp() AT TIME ZONE 'Pacific/Kiritimati')::date+$2::int)::text FROM organizations WHERE org_id=$1`, offset)
	}
	store := func(t *testing.T, kind string, expires int) string {
		t.Helper()
		got := x.ask(t, x.owner, plans+"save", advanceCommand(t, 0, map[string]any{"action": "COMPLIANCE_UPSERT", "subject_kind": "ASSET", "subject_id": x.vehicle.AssetID,
			"item_kind": kind, "expiry_day": day(expires), "lead_days": 30, "eval_day": day(-90)}), 200, "")["result"].(map[string]any)
		if got["state"] != "UPCOMING" {
			t.Fatal("state on the day of the record", got)
		}
		return got["compliance_item_id"].(string)
	}
	states := func(t *testing.T) map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, raw := range x.ask(t, x.owner, plans+"list", map[string]any{}, 200, "")["compliance"].([]any) {
			item := raw.(map[string]any)
			out[item["id"].(string)] = item["state"].(string)
		}
		return out
	}
	want := map[string]string{
		store(t, "INSPECTION", -1): "OVERDUE", store(t, "INSURANCE", 0): "DUE", store(t, "LICENSING", 30): "DUE", store(t, "TACHOGRAPH", 31): "UPCOMING",
	}
	expired := store(t, "PERMIT", -5)
	want[expired] = "OVERDUE"
	compare := func(t *testing.T) {
		t.Helper()
		got := states(t)
		for id, state := range want {
			if got[id] != state {
				t.Fatal("state of an expiry", got[id], "want", state, got)
			}
		}
	}
	compare(t)
	// A shorter record is no renewal; a later expiry is.
	want[store(t, "PERMIT", -8)] = "DONE"
	compare(t)
	want[store(t, "PERMIT", 200)], want[expired] = "UPCOMING", "DONE"
	compare(t)

	// An expiry that stopped applying ends with its reason and is told no more.
	gone := store(t, "RENTAL", -3)
	want[gone] = "OVERDUE"
	compare(t)
	skip := func(item string, revision int, reason string, status int, code string) map[string]any {
		t.Helper()
		got, _ := x.ask(t, x.owner, plans+"save", advanceCommand(t, revision, map[string]any{"action": "COMPLIANCE_SKIP", "compliance_item_id": item, "reason": reason}), status, code)["result"].(map[string]any)
		return got
	}
	skip(gone, 1, " ", 422, "VALIDATION_FAILED")
	skip(gone, 2, "Synthetic vehicle returned", 409, "CONFLICT")
	skip(onboardingID(t), 1, "Synthetic vehicle returned", 404, "NOT_FOUND")
	skip(expired, 1, "Already renewed", 409, "CONFLICT")
	if got := skip(gone, 1, "Synthetic vehicle returned", 200, ""); got["state"] != "SKIPPED" || got["revision"] != float64(2) {
		t.Fatal("skip", got)
	}
	skip(gone, 2, "Synthetic vehicle returned", 409, "CONFLICT")
	want[gone] = "SKIPPED"
	compare(t)
	for _, raw := range x.ask(t, x.owner, plans+"list", map[string]any{}, 200, "")["compliance"].([]any) {
		if item := raw.(map[string]any); item["id"] == gone && item["skip_reason"] != "Synthetic vehicle returned" {
			t.Fatal("the reason was not kept", item)
		}
	}
	x.ask(t, x.owner, plans+"save", advanceCommand(t, 0, map[string]any{"action": "COMPLIANCE_UPSERT", "subject_kind": "ASSET", "subject_id": x.vehicle.AssetID,
		"item_kind": "RENTAL", "expiry_day": day(10), "lead_days": 181}), 422, "VALIDATION_FAILED")
}

// repair takes one order from its request to its completion and answers it.
func (x payableState) repair(t *testing.T, asset, occurrence string) (order string, complete func(revision int)) {
	t.Helper()
	save := func(revision int, fields map[string]any) map[string]any {
		t.Helper()
		return x.ask(t, x.owner, "/maintenance/work-orders/save", advanceCommand(t, revision, fields), 200, "")["result"].(map[string]any)
	}
	order = save(0, map[string]any{"action": "CREATE", "kind": "PREVENTIVE", "asset_id": asset, "description": "Synthetic service", "origin_kind": "PREVENTIVE_OCCURRENCE", "origin_id": occurrence})["work_order_id"].(string)
	save(1, map[string]any{"action": "QUOTE", "work_order_id": order, "selected_quote_cents": 50000})
	x.ask(t, x.finance, "/maintenance/work-orders/review/decide", advanceCommand(t, 2, map[string]any{"work_order_id": order, "decision": "APPROVE", "approved_cents": 50000, "reason": "Synthetic review"}), 200, "")
	return order, func(revision int) {
		t.Helper()
		save(revision, map[string]any{"action": "START", "work_order_id": order})
		save(revision+1, map[string]any{"action": "COMPLETE", "missing_reading_reason": "Synthetic display off", "work_order_id": order, "paid_cents": 50000, "lines": []any{map[string]any{"kind": "SERVICE", "quantity_milli": 1000, "unit_price_milli": 500000}}})
	}
}

// servicePlan saves one plan whose service is due after some metres.
func (x payableState) servicePlan(t *testing.T, name, rule string, reading, left int64) (plan, occurrence string) {
	t.Helper()
	got := x.ask(t, x.owner, "/maintenance/plans/save", advanceCommand(t, 0, map[string]any{"action": "SAVE", "asset_id": x.vehicle.AssetID, "name": name, "rebase_rule": rule,
		"distance_interval_m": 10000000, "distance_lead_m": 1000000, "time_interval_days": 100, "time_lead_days": 10, "baseline_day": time.Now().UTC().AddDate(0, 0, -50).Format(time.DateOnly),
		"baseline_odometer_m": reading + left - 10000000, "current_odometer_m": reading}), 200, "")["result"].(map[string]any)
	return got["plan_id"].(string), got["occurrence_id"].(string)
}

// occurrences lists the services of a plan as "state due_metres due_day".
func (x payableState) occurrences(t *testing.T, plan string) string {
	t.Helper()
	return x.value(t, `SELECT string_agg(concat_ws(' ',state,due_odometer_m,due_day),',' ORDER BY sequence) FROM org_maintenance_occurrences WHERE org_id=$1 AND plan_id=$2`, plan)
}

// lastReading is the latest valid odometer of the vehicle, in metres.
func (x payableState) lastReading(t *testing.T) int64 {
	t.Helper()
	n, err := strconv.ParseInt(x.value(t, `SELECT r.value::text FROM org_meter_readings r JOIN org_meters m ON (m.org_id,m.id)=(r.org_id,r.meter_id) WHERE m.org_id=$1 AND m.asset_id=$2 AND m.kind='ODOMETER' AND m.removed_at IS NULL
 AND org_meter_reading_state(r.org_id,r.meter_id,r.id)='VALID' ORDER BY r.occurred_at DESC,r.occurred_submicro DESC LIMIT 1`, x.vehicle.AssetID), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// BR-MAINT-010: the service is done when its work order is completed, and the
// next one starts from the day and the reading of that service. An order that
// goes back for rework does not open another one.
func TestCompletedWorkOrderClosesItsService(t *testing.T) {
	x := payableHTTP(t)
	x.fuel(t, "81240", "184190000", "PIX")
	reading := x.lastReading(t)
	today := x.value(t, `SELECT ((clock_timestamp() AT TIME ZONE COALESCE((SELECT u.time_zone FROM org_asset_unit_periods p JOIN org_units u ON (u.org_id,u.id)=(p.org_id,p.unit_id) WHERE p.org_id=o.org_id AND p.asset_id=$2 AND p.valid_to IS NULL),o.time_zone))::date)::text FROM organizations o WHERE o.org_id=$1`, x.vehicle.AssetID)
	base, err := time.Parse(time.DateOnly, today)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().AddDate(0, 0, 50).Format(time.DateOnly)
	plan, occurrence := x.servicePlan(t, "Synthetic oil change", "ACTUAL", reading, 500000)
	if got := x.occurrences(t, plan); got != fmt.Sprintf("DUE %d %s", reading+500000, old) {
		t.Fatal("open service", got)
	}
	order, complete := x.repair(t, x.vehicle.AssetID, occurrence)
	if got := x.occurrences(t, plan); got != fmt.Sprintf("DUE %d %s", reading+500000, old) {
		t.Fatal("an approved order ended the service", got)
	}
	complete(3)
	want := fmt.Sprintf("DONE %d %s,UPCOMING %d %s", reading+500000, old, reading+10000000, base.AddDate(0, 0, 100).Format(time.DateOnly))
	if got := x.occurrences(t, plan); got != want {
		t.Fatal("service after its order", got, "want", want)
	}
	if got := x.value(t, `SELECT concat_ws(' ',completed_day,completed_odometer_m) FROM org_maintenance_occurrences WHERE org_id=$1 AND id=$2`, occurrence); got != fmt.Sprint(today, " ", reading) {
		t.Fatal("day and reading of the service", got)
	}
	complete(5)
	if got := x.occurrences(t, plan); got != want {
		t.Fatal("rework opened another service", got)
	}
	x.ask(t, x.owner, "/maintenance/work-orders/save", advanceCommand(t, 7, map[string]any{"action": "RELEASE_HOLD", "missing_reading_reason": "Synthetic display off", "work_order_id": order}), 200, "")

	// By schedule, the next service keeps the distance and the day of the plan.
	scheduled, open := x.servicePlan(t, "Synthetic inspection", "SCHEDULED", reading, 500000)
	_, complete = x.repair(t, x.vehicle.AssetID, open)
	complete(3)
	later := time.Now().UTC().AddDate(0, 0, 150).Format(time.DateOnly)
	if got, want := x.occurrences(t, scheduled), fmt.Sprintf("DONE %d %s,UPCOMING %d %s", reading+500000, old, reading+10500000, later); got != want {
		t.Fatal("scheduled service", got, "want", want)
	}
	// An order of another vehicle does not end the service of this one.
	other, open := x.servicePlan(t, "Synthetic filter change", "ACTUAL", reading, 500000)
	_, complete = x.repair(t, x.anotherVehicle(t), open)
	complete(3)
	if got := x.occurrences(t, other); got != fmt.Sprintf("DUE %d %s", reading+500000, old) {
		t.Fatal("the order of another vehicle ended the service", got)
	}
}

// BR-MAINT-011: whatever the plan says, the next service counts from the
// moment of the skip. Without a reading in the command it is the last valid one.
func TestSkippedServiceCountsFromTheSkip(t *testing.T) {
	x := payableHTTP(t)
	x.fuel(t, "81240", "184190000", "PIX")
	reading := x.lastReading(t)
	for name, fields := range map[string]map[string]any{"reading of the command": {"current_odometer_m": reading}, "last valid reading": {}} {
		for _, rule := range []string{"SCHEDULED", "ACTUAL"} {
			t.Run(name+" "+rule, func(t *testing.T) {
				plan, _ := x.servicePlan(t, "Synthetic "+rule, rule, reading, 6000000)
				command := advanceCommand(t, 0, fields)
				command["action"], command["plan_id"], command["reason"], command["eval_day"] = "SKIP_OCCURRENCE", plan, "Synthetic skip", "2026-12-01"
				x.ask(t, x.owner, "/maintenance/plans/save", command, 200, "")
				want := fmt.Sprintf("SKIPPED %d %s,UPCOMING %d 2027-03-11", reading+6000000, time.Now().UTC().AddDate(0, 0, 50).Format(time.DateOnly), reading+10000000)
				if got := x.occurrences(t, plan); got != want {
					t.Fatal("service after the skip", got, "want", want)
				}
			})
		}
	}
}

// BR-FIND-007: neither the author of the record nor the employee it concerns
// takes or decides its finding, whatever the roles.
func TestFindingIsNotDecidedByTheEmployeeItConcerns(t *testing.T) {
	x := payableHTTP(t)
	fueling, _ := x.fuel(t, "81240", "184190000", "PIX")
	reading := x.value(t, `SELECT reading_id::text FROM org_fuelings WHERE org_id=$1 AND id=$2`, fueling)
	plantRow(t, x.f, `UPDATE org_fuelings SET responsible_employee_id=$3 WHERE org_id=$1 AND id=$2`, x.org, fueling, x.owner.employee)
	raise := func(kind, evidence, author string) string {
		id := onboardingID(t)
		plantRow(t, x.f, `INSERT INTO org_findings(org_id,id,finding_type,subject_key,asset_id,author_membership_id,severity,state,method_version,title,non_proof_note,evidence_json)
 VALUES($1,$2::uuid,$3,$2::uuid::text,$4,$5,'HIGH','OPEN','findings-v1','Synthetic difference','Synthetic note',$6::jsonb)`, x.org, id, kind, x.vehicle.AssetID, author, evidence)
		return id
	}
	decide := func(t *testing.T, who matrixPerson, finding, action string, revision, status int, code string) {
		t.Helper()
		body := map[string]any{"action": action, "finding_id": finding, "reason": "Synthetic review"}
		if action == "CONFIRM" {
			body["followup_action"] = "NONE"
		}
		x.ask(t, who, "/intelligence/findings/decide", advanceCommand(t, revision, body), status, code)
	}
	author := x.value(t, `SELECT author_membership_id::text FROM org_fuelings WHERE org_id=$1 AND id=$2`, fueling)
	for name, evidence := range map[string]string{
		"fueling": `{"source":"detector","fueling_ids":["` + onboardingID(t) + `","` + fueling + `"]}`,
		"reading": `{"source":"detector","reading_id":"` + reading + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			finding := raise(map[string]string{"fueling": "FT-001", "reading": "FT-002"}[name], evidence, author)
			for _, action := range []string{"TAKE", "CONFIRM", "EXPLAIN", "FALSE_POSITIVE"} {
				decide(t, x.owner, finding, action, 1, 409, "SELF_APPROVAL")
			}
			decide(t, x.finance, finding, "TAKE", 1, 200, "")
			decide(t, x.owner, finding, "CONFIRM", 2, 409, "SELF_APPROVAL")
			decide(t, x.finance, finding, "CONFIRM", 2, 200, "")
		})
	}
	t.Run("author", func(t *testing.T) {
		decide(t, x.owner, raise("FT-001", `{"source":"detector"}`, x.owner.member), "TAKE", 1, 409, "SELF_APPROVAL")
	})
	t.Run("finding of somebody else", func(t *testing.T) {
		decide(t, x.owner, raise("FT-001", `{"source":"detector"}`, author), "CONFIRM", 1, 200, "")
	})
}

// BR-FIND-009: the queue starts with what waits for a decision and, in it, with
// the most severe, however old it is.
func TestFindingQueueStartsWithTheMostSevere(t *testing.T) {
	x := payableHTTP(t)
	plant := func(severity, state string, count int, age string) {
		plantRow(t, x.f, `INSERT INTO org_findings(org_id,id,finding_type,subject_key,asset_id,severity,state,method_version,title,non_proof_note,evidence_json,decision_reason,created_at)
 SELECT $1,gen_random_uuid(),'FT-001',concat_ws(':',$3::text,$4::text,$6::text,n),$2,$3,$4,'findings-v1','Synthetic difference','Synthetic note','{}','Synthetic review',clock_timestamp()-$6::text::interval FROM generate_series(1,$5::int) n`,
			x.org, x.vehicle.AssetID, severity, state, count, age)
	}
	plant("HIGH", "OPEN", 1, "20 days")
	plant("MEDIUM", "IN_REVIEW", 1, "10 days")
	plant("HIGH", "CONFIRMED", 3, "1 hour")
	plant("LOW", "OPEN", 1, "1 day")
	plant("LOW", "OPEN", 200, "1 minute")
	list := x.ask(t, x.owner, "/intelligence/findings/list", map[string]any{}, 200, "")["findings"].([]any)
	order := ""
	for _, raw := range list[:3] {
		item := raw.(map[string]any)
		order += fmt.Sprint(item["severity"], " ", item["state"], ",")
	}
	if len(list) != 200 || order != "HIGH OPEN,MEDIUM IN_REVIEW,LOW OPEN," {
		t.Fatal("queue of findings", len(list), order)
	}
}

// BR-ORG-009: a unit or cost centre that a trip in progress points to is not
// archived, also after its vehicles left.
func TestUnitAndCostCentreWithATripInProgressAreNotArchived(t *testing.T) {
	x := payableHTTP(t)
	unit := x.ask(t, x.owner, "/units/create", advanceCommand(t, 0, map[string]any{"name": "Synthetic yard", "code": "Y01"}), 201, "")
	centre := x.ask(t, x.owner, "/cost-centres/create", advanceCommand(t, 0, map[string]any{"name": "Synthetic works", "code": "W01"}), 201, "")
	id := func(v map[string]any) string {
		for _, key := range []string{"id", "unit_id", "cost_centre_id"} {
			if s, ok := v[key].(string); ok {
				return s
			}
		}
		t.Fatal("created structure", v)
		return ""
	}
	trip := onboardingID(t)
	plantRow(t, x.f, `INSERT INTO org_trips(org_id,id,operation_id,payload_digest,asset_id,driver_employee_id,author_membership_id,author_employee_id,enrollment_id,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,
 missing_reading_reason,unit_id,cost_centre_id,reporting_day,reporting_zone,reporting_source,state)
 VALUES($1,$2,$2,'sha256:'||repeat('a',64),$3,$4,$5,$4,$2,clock_timestamp()-interval '1 hour',0,'UTC',0,'Synthetic reason',$6,$7,CURRENT_DATE,'UTC','unit','IN_PROGRESS')`,
		x.org, trip, x.vehicle.AssetID, x.owner.employee, x.owner.member, id(unit), id(centre))
	for path, target := range map[string]string{"/units/": id(unit), "/cost-centres/": id(centre)} {
		t.Run(path, func(t *testing.T) {
			for _, state := range []string{"IN_PROGRESS", "PAUSED"} {
				plantRow(t, x.f, `UPDATE org_trips SET state=$3 WHERE org_id=$1 AND id=$2`, x.org, trip, state)
				status, refused := x.send(x.owner, path+target+"/archive", advanceCommand(t, 1, nil))
				raw, _ := json.Marshal(refused["error"].(map[string]any)["details"])
				if status != http.StatusConflict || refused["error"].(map[string]any)["code"] != "STRUCTURE_IN_USE" || strings.Count(string(raw), `"count":"0"`) != 3 || strings.Count(string(raw), `"count":"1"`) != 1 {
					t.Fatal("use of the structure", state, status, refused)
				}
			}
			plantRow(t, x.f, `UPDATE org_trips SET state='COMPLETED' WHERE org_id=$1 AND id=$2`, x.org, trip)
			x.ask(t, x.owner, path+target+"/archive", advanceCommand(t, 1, nil), 200, "")
		})
	}
}
