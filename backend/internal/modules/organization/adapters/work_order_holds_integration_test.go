//go:build integration

package adapters_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"
)

// step sends one action of an order and answers the new revision.
func (x payableState) step(t *testing.T, order string, revision int, action string, fields map[string]any, status int, code string) map[string]any {
	t.Helper()
	body := map[string]any{"action": action, "work_order_id": order}
	maps.Copy(body, fields)
	got, _ := x.ask(t, x.owner, "/maintenance/work-orders/save", advanceCommand(t, revision, body), status, code)["result"].(map[string]any)
	return got
}

func (x payableState) availability(t *testing.T) string {
	t.Helper()
	return x.ask(t, x.owner, "/fleet/assets/"+x.vehicle.AssetID+"/availability/read", map[string]any{}, 200, "")["availability"].(string)
}

// BR-MAINT-032, BR-MAINT-033, BR-MAINT-034: the vehicle is out of service from
// the hand over, also before the execution and again after a release, until a
// person returns it with the instant and the meter.
func TestTheVehicleLeavesServiceAndReturnsMoreThanOnce(t *testing.T) {
	x := payableHTTP(t)
	now, meter := time.Now().UTC().Truncate(time.Second), x.lastReading(t)
	at := func(minutes int) string { return now.Add(time.Duration(-minutes) * time.Minute).Format(time.RFC3339) }
	order := x.ask(t, x.owner, "/maintenance/work-orders/save", advanceCommand(t, 0, map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic repair", "after_the_fact": true}), 200, "")["result"].(map[string]any)["work_order_id"].(string)
	x.step(t, order, 1, "START_HOLD", map[string]any{"occurred_at": at(90)}, 200, "")
	if got := x.availability(t); got != "IN_MAINTENANCE" {
		t.Fatal("handed over before the execution", got)
	}
	x.step(t, order, 2, "START_HOLD", nil, 409, "CONFLICT")
	// An asset in the workshop takes no reservation until it returns. An open hold
	// has no end, so a window months ahead is inside it too.
	const day = 24 * 60
	reserve := func(want int, window string) {
		for _, ahead := range []int{0, 1, 150} {
			status, got := x.send(x.owner, "/fleet/assets/"+x.vehicle.AssetID+"/reservations/request", map[string]any{"schema_version": 1, "operation_id": onboardingID(t),
				"purpose": "Synthetic round", "starts_at": at(-60 - ahead*day), "ends_at": at(-120 - ahead*day)})
			refusal, _ := got["error"].(map[string]any)
			if status != want || want == 409 && fmt.Sprint(refusal["code"], refusal["details"]) != window {
				t.Fatal("reservation", ahead, status, got)
			}
		}
	}
	reserve(409, "RESERVATION_CONFLICT[map[code:STARTS_AT field:conflict_window instant:"+at(90)+"]]")
	// The return needs the instant inside the hold and the meter.
	for _, c := range []struct {
		fields map[string]any
		code   string
	}{
		{map[string]any{"occurred_at": at(60)}, "READING_REQUIRED"},
		{map[string]any{"occurred_at": at(91), "reading_odometer_m": meter + 10000}, "VALIDATION_FAILED"},
		{map[string]any{"occurred_at": at(-5), "reading_odometer_m": meter + 10000}, "VALIDATION_FAILED"},
		{map[string]any{"reading_hour_s": 3600}, "METER_REQUIRED"},
		{map[string]any{"reading_odometer_m": meter + 10000, "missing_reading_reason": "Synthetic"}, "VALIDATION_FAILED"},
	} {
		x.step(t, order, 2, "RELEASE_HOLD", c.fields, 422, c.code)
	}
	if got := x.step(t, order, 2, "RELEASE_HOLD", map[string]any{"occurred_at": at(60), "reading_odometer_m": meter + 10000}, 200, ""); got["readings"].(map[string]any)["ODOMETER"] != "VALID" {
		t.Fatal("reading of the return", got)
	}
	if got := x.availability(t); got != "AVAILABLE" {
		t.Fatal("after the return", got)
	}
	if got := x.value(t, `SELECT count(*)::text FROM org_meter_readings r JOIN org_meters m ON m.org_id=r.org_id AND m.id=r.meter_id WHERE r.org_id=$1 AND m.asset_id=$2 AND r.origin='MAINTENANCE' AND r.value=$3 AND r.occurred_at=$4`, x.vehicle.AssetID, meter+10000, at(60)); got != "1" {
		t.Fatal("the reading did not reach the history of the meter", got)
	}
	// The part arrives and the vehicle comes back, now with the execution.
	plantRow(t, x.f, `UPDATE org_work_orders SET state='APPROVED',revision=revision+1 WHERE org_id=$1 AND id=$2`, x.org, order)
	x.step(t, order, 4, "START", map[string]any{"occurred_at": at(61)}, 422, "VALIDATION_FAILED")
	x.step(t, order, 4, "START", map[string]any{"occurred_at": at(50)}, 200, "")
	if got := x.availability(t); got != "IN_MAINTENANCE" {
		t.Fatal("the execution after a return left the vehicle available", got)
	}
	// A broken display is told, never skipped.
	x.step(t, order, 5, "RELEASE_HOLD", map[string]any{"occurred_at": at(40), "missing_reading_reason": "Synthetic display off"}, 200, "")
	x.step(t, order, 6, "START_HOLD", map[string]any{"occurred_at": at(30)}, 200, "")
	holds := x.value(t, `SELECT string_agg(h.position||':'||(extract(epoch FROM h.ended_at-h.started_at)/60)::int||':'||COALESCE(h.reading_missing,''),' ' ORDER BY h.position) FROM org_work_order_past_holds h WHERE h.org_id=$1 AND h.work_order_id=$2`, order)
	if holds != "1:30: 2:10:Synthetic display off" {
		t.Fatal("past holds", holds)
	}
	// An order with an open hold is not closed.
	line := []any{map[string]any{"kind": "SERVICE", "quantity_milli": 3600, "unit_price_milli": 100000}}
	x.step(t, order, 7, "COMPLETE", map[string]any{"lines": line, "paid_cents": 36000}, 422, "READING_REQUIRED")
	// BR-MAINT-026: the completion needs the executed lines and the paid total,
	// which the closing posts as the cost.
	done := map[string]any{"lines": line, "paid_cents": 36000, "occurred_at": at(20), "reading_odometer_m": meter + 50000}
	for _, missing := range []string{"lines", "paid_cents"} {
		less := maps.Clone(done)
		delete(less, missing)
		x.step(t, order, 7, "COMPLETE", less, 422, "VALIDATION_FAILED")
	}
	x.step(t, order, 7, "COMPLETE", map[string]any{"lines": []any{}, "paid_cents": 36000, "occurred_at": at(20), "reading_odometer_m": meter + 50000}, 422, "VALIDATION_FAILED")
	x.step(t, order, 7, "COMPLETE", done, 200, "")
	if got := x.value(t, `SELECT (completed_at=$3::timestamptz AND hold_open AND hold_ended_at IS NULL)::text FROM org_work_orders WHERE org_id=$1 AND id=$2`, order, at(20)); got != "true" {
		t.Fatal("completion instant", got)
	}
	x.step(t, order, 8, "CLOSE", nil, 409, "HOLD_OPEN")
	x.step(t, order, 8, "RELEASE_HOLD", map[string]any{"occurred_at": at(10), "reading_odometer_m": meter + 50000}, 200, "")
	if got := x.step(t, order, 9, "CLOSE", nil, 200, ""); got["recognized_expense_cents"] != float64(36000) {
		t.Fatal("the cost of the order", got)
	}
	if got := x.availability(t); got != "AVAILABLE" {
		t.Fatal("after the last return", got)
	}
	reserve(201, "")
}

// BR-MAINT-025, BR-MAINT-026, BR-MAINT-033: a repair that was already done takes
// its real moments, and the service of the plan ends on the day of the
// completion. An order that is rejected returns a vehicle handed over early.
func TestARepairAlreadyDoneKeepsItsRealMoments(t *testing.T) {
	x := payableHTTP(t)
	x.since(t, 40)
	_, occurrence, _ := x.plan(t, map[string]any{"name": "Synthetic oil", "time_interval_days": 100, "time_lead_days": 10, "baseline_day": daysAgo(50)})
	at := func(days int) string {
		return time.Now().UTC().AddDate(0, 0, -days).Truncate(time.Second).Format(time.RFC3339)
	}
	create := func(fields map[string]any) string {
		body := map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic repair"}
		maps.Copy(body, fields)
		return x.ask(t, x.owner, "/maintenance/work-orders/save", advanceCommand(t, 0, body), 200, "")["result"].(map[string]any)["work_order_id"].(string)
	}
	order := create(map[string]any{"kind": "PREVENTIVE", "origin_kind": "PREVENTIVE_OCCURRENCE", "origin_id": occurrence, "after_the_fact": true})
	plantRow(t, x.f, `UPDATE org_work_orders SET state='APPROVED',revision=revision+1 WHERE org_id=$1 AND id=$2`, x.org, order)
	x.step(t, order, 2, "START", map[string]any{"occurred_at": at(6)}, 200, "")
	done := map[string]any{"lines": []any{map[string]any{"kind": "SERVICE", "quantity_milli": 1000, "unit_price_milli": 100000}}, "paid_cents": 10000, "missing_reading_reason": "Synthetic display off"}
	for _, moment := range []string{at(7), at(-1), "yesterday"} {
		done["occurred_at"] = moment
		x.step(t, order, 3, "COMPLETE", done, 422, "VALIDATION_FAILED")
	}
	done["occurred_at"] = at(5)
	x.step(t, order, 3, "COMPLETE", done, 200, "")
	day := x.value(t, `SELECT (($3::timestamptz AT TIME ZONE COALESCE((SELECT u.time_zone FROM org_asset_unit_periods p JOIN org_units u ON (u.org_id,u.id)=(p.org_id,p.unit_id) WHERE p.org_id=o.org_id AND p.asset_id=$2 AND p.valid_to IS NULL),o.time_zone))::date)::text FROM organizations o WHERE o.org_id=$1`, x.vehicle.AssetID, at(5))
	if got := x.value(t, `SELECT completed_day::text FROM org_maintenance_occurrences WHERE org_id=$1 AND id=$2`, occurrence); got != day {
		t.Fatal("the service ended on", got, "want", day)
	}
	x.step(t, order, 4, "RELEASE_HOLD", map[string]any{"occurred_at": at(4), "missing_reading_reason": "Synthetic display off"}, 200, "")
	// A later order cannot state a moment before it existed.
	rejected := create(nil)
	x.step(t, rejected, 1, "START_HOLD", map[string]any{"occurred_at": at(1)}, 422, "VALIDATION_FAILED")
	x.step(t, rejected, 1, "QUOTE", map[string]any{"selected_quote_cents": 10000, "occurred_at": at(0)}, 422, "VALIDATION_FAILED")
	x.step(t, rejected, 1, "QUOTE", map[string]any{"selected_quote_cents": 10000}, 200, "")
	x.step(t, rejected, 2, "START_HOLD", nil, 200, "")
	if got := x.availability(t); got != "IN_MAINTENANCE" {
		t.Fatal("handed over for a quote", got)
	}
	// The hold moves the revision and keeps who selected the quote.
	x.step(t, rejected, 3, "RELEASE_HOLD", map[string]any{"missing_reading_reason": "Synthetic display off"}, 200, "")
	x.step(t, rejected, 4, "START_HOLD", nil, 200, "")
	for _, order := range x.ask(t, x.finance, "/maintenance/work-orders/review/list", map[string]any{}, 200, "")["work_orders"].([]any) {
		if o := order.(map[string]any); o["id"] == rejected && (o["quote_required"] != false || o["selector_membership_id"] != x.owner.member) {
			t.Fatal("the hold lost who selected the quote", o)
		}
	}
	x.ask(t, x.finance, "/maintenance/work-orders/review/decide", advanceCommand(t, 5, map[string]any{"work_order_id": rejected, "decision": "REJECT", "reason": "Synthetic refusal"}), 200, "")
	if got := x.availability(t); got != "AVAILABLE" {
		t.Fatal("a rejected order kept the vehicle", got)
	}
}

// BR-MAINT-035: every hold of one order counts as time out of service.
func TestEveryHoldOfAnOrderCountsInTheAvailability(t *testing.T) {
	x := payableHTTP(t)
	x.inServiceSince(t, x.vehicle.AssetID, 40)
	order := x.stopped(t, x.vehicle.AssetID, 6, 3)
	shown := func(want string) {
		t.Helper()
		if v := x.amends.kpis(t, map[string]any{"dimension": "ORG"})["IND-012"]; fmt.Sprint(v["display_value"]) != want {
			t.Fatal("availability", v["display_value"], "want", want)
		}
	}
	shown("90.0")
	plantRow(t, x.f, `INSERT INTO org_work_order_past_holds(org_id,work_order_id,position,asset_id,started_at,ended_at)
 VALUES($1,$2,1,$3,clock_timestamp()-interval '15 days',clock_timestamp()-interval '9 days')`, x.org, order, x.vehicle.AssetID)
	shown("70.0")
	if err := supplierAdminExec(t, x.f.Admin, x.org, `DELETE FROM org_work_order_past_holds WHERE org_id=$1`, x.org); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Fatal("a past hold was erased", err)
	}
	// The earlier server left the end of the first hold on an order that started again.
	if got := x.availability(t); got != "AVAILABLE" {
		t.Fatal("after the holds", got)
	}
	plantRow(t, x.f, `UPDATE org_work_orders SET state='IN_EXECUTION',expense_id=NULL,hold_open=true,revision=revision+1 WHERE org_id=$1 AND id=$2`, x.org, order)
	if got := x.availability(t); got != "IN_MAINTENANCE" {
		t.Fatal("an order that the earlier server started again", got)
	}
}
