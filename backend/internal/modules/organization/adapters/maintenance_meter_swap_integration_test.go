//go:build integration

package adapters_test

import (
	"fmt"
	"testing"
	"time"
)

// ago is how many days passed since an hour of the local day n days ago.
func ago(t *testing.T, n int, hour float64) float64 {
	t.Helper()
	zone, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(zone)
	y, m, d := now.Date()
	return now.Sub(time.Date(y, m, d-n, 0, int(hour*60), 0, 0, zone)).Hours() / 24
}

func seen(p map[string]any) string {
	return fmt.Sprint(p["occurrence_state"], " ", p["remaining_m"], " ", p["insufficient_triggers"])
}

// BR-MAINT-003: the odometer is replaced on the day of the service. The value
// of the service is of the old one when the service came first, and of the new
// one when the workshop replaced it before.
func TestAnOdometerReplacedOnTheDayOfTheService(t *testing.T) {
	for name, c := range map[string]struct {
		service int64
		gap     bool
		first   bool
		want    string
	}{
		"after the service":                         {193480000, false, false, "OVERDUE -5.02e+06 <nil>"},
		"before the service":                        {20000, false, false, "OVERDUE -4.98e+06 <nil>"},
		"after the service and nobody read the old": {193480000, true, false, "UPCOMING <nil> [DISTANCE]"},
		"before the service and nobody read it":     {20000, true, false, "OVERDUE -4.98e+06 <nil>"},
		"after the service on the first day":        {193480000, false, true, "OVERDUE -5.02e+06 <nil>"},
		"before the service on the first day":       {20000, false, true, "OVERDUE -4.98e+06 <nil>"},
	} {
		t.Run(name, func(t *testing.T) {
			x := payableHTTP(t)
			if c.first {
				x.opened(t, ago(t, 20, 8))
			} else {
				x.since(t, 90)
				x.reads(t, 193000000, 22)
			}
			x.reads(t, 193480000, ago(t, 20, 9))
			x.swaps(t, 193500000, ago(t, 20, 15))
			if c.gap {
				plantRow(t, x.f, `UPDATE org_meter_segments SET closing_value=NULL,closing_reading_id=NULL,closing_implied_usage=NULL WHERE org_id=$1 AND closing_kind='REMOVAL'`, x.org)
			}
			x.reads(t, 30000, ago(t, 20, 18))
			x.reads(t, 15000000, 0.01)
			plan, _, _ := x.plan(t, map[string]any{"baseline_day": daysAgo(20), "baseline_odometer_m": c.service})
			if got := seen(x.listed(t, plan)); got != c.want {
				t.Fatal("use since the service:", got, "want", c.want)
			}
		})
	}
}

// BR-MAINT-003, BR-MAINT-010: a fixed schedule goes on after the odometer was
// replaced. The next service keeps the distance of the plan, counted on the
// odometer that is in the vehicle at the service.
func TestAFixedScheduleGoesOnAfterAReplacedOdometer(t *testing.T) {
	for rule, c := range map[string]struct {
		due  float64
		want string
	}{"SCHEDULED": {10500000, "OVERDUE -4.5e+06 <nil>"}, "ACTUAL": {10600000, "OVERDUE -4.4e+06 <nil>"}} {
		t.Run(rule, func(t *testing.T) {
			x := payableHTTP(t)
			x.since(t, 90)
			x.reads(t, 184000000, 60)
			plan, occurrence, _ := x.plan(t, map[string]any{"baseline_day": daysAgo(60), "baseline_odometer_m": 184000000, "rebase_rule": rule})
			x.swaps(t, 193500000, 10)
			x.reads(t, 600000, 2)
			if got := seen(x.listed(t, plan)); got != "OVERDUE -100000 <nil>" {
				t.Fatal("before the service:", got)
			}
			x.ask(t, x.owner, "/maintenance/plans/save", advanceCommand(t, 1, map[string]any{"action": "COMPLETE_OCCURRENCE", "plan_id": plan, "occurrence_id": occurrence,
				"eval_day": daysAgo(1), "current_odometer_m": 600000}), 200, "")
			x.reads(t, 15000000, 0.01)
			if got := x.listed(t, plan); got["due_odometer_m"] != c.due || seen(got) != c.want {
				t.Fatal("after the service:", got["due_odometer_m"], seen(got), "want", c.due, c.want)
			}
		})
	}
}

// BR-MAINT-010: a service that is recorded after the odometer was replaced, with
// its moment before that, counts from the odometer that the vehicle had then.
func TestAServiceRecordedAfterTheOdometerWasReplaced(t *testing.T) {
	for _, rule := range []string{"SCHEDULED", "ACTUAL"} {
		for _, by := range []string{"order", "record"} {
			t.Run(rule+" by "+by, func(t *testing.T) {
				x := payableHTTP(t)
				x.since(t, 90)
				x.reads(t, 184000000, 60)
				plan, occurrence, _ := x.plan(t, map[string]any{"baseline_day": daysAgo(60), "baseline_odometer_m": 184000000, "rebase_rule": rule})
				x.reads(t, 192000000, 20)
				x.swaps(t, 193500000, 10)
				x.reads(t, 9000000, 0.01)
				if by == "order" {
					order := x.ask(t, x.owner, "/maintenance/work-orders/save", advanceCommand(t, 0, map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic service",
						"kind": "PREVENTIVE", "origin_kind": "PREVENTIVE_OCCURRENCE", "origin_id": occurrence, "after_the_fact": true}), 200, "")["result"].(map[string]any)["work_order_id"].(string)
					plantRow(t, x.f, `UPDATE org_work_orders SET state='APPROVED',revision=revision+1 WHERE org_id=$1 AND id=$2`, x.org, order)
					at := func(days int) string {
						return time.Now().UTC().AddDate(0, 0, -days).Truncate(time.Second).Format(time.RFC3339)
					}
					x.step(t, order, 2, "START", map[string]any{"occurred_at": at(16)}, 200, "")
					x.step(t, order, 3, "COMPLETE", map[string]any{"occurred_at": at(15), "paid_cents": 10000, "missing_reading_reason": "Synthetic display off",
						"lines": []any{map[string]any{"kind": "SERVICE", "quantity_milli": 1000, "unit_price_milli": 100000}}}, 200, "")
				} else {
					x.ask(t, x.owner, "/maintenance/plans/save", advanceCommand(t, 1, map[string]any{"action": "COMPLETE_OCCURRENCE", "plan_id": plan, "occurrence_id": occurrence, "eval_day": daysAgo(15)}), 200, "")
				}
				if got := x.value(t, `SELECT COALESCE(completed_odometer_m::text,'none') FROM org_maintenance_occurrences WHERE org_id=$1 AND id=$2`, occurrence); got != "192000000" {
					t.Error("odometer at the service:", got)
				}
				// 1 500 km on the old odometer and 9 000 km on the new one.
				due, want := 202000000.0, "OVERDUE -500000 <nil>"
				if rule == "SCHEDULED" {
					due, want = 204000000, "UPCOMING 1.5e+06 <nil>"
				}
				if got := x.listed(t, plan); got["due_odometer_m"] != due || seen(got) != want {
					t.Fatal("after the service:", got["due_odometer_m"], seen(got), "want", due, want)
				}
			})
		}
	}
}

// A fixed schedule may already be late when the new odometer starts at zero. Its
// due value is then below zero on that odometer: the panel refuses such a value
// and, with it, the plans of the company.
func TestALateFixedScheduleAnswersNoValueBelowZero(t *testing.T) {
	x := payableHTTP(t)
	x.since(t, 90)
	x.reads(t, 184000000, 60)
	plan, occurrence, _ := x.plan(t, map[string]any{"baseline_day": daysAgo(60), "baseline_odometer_m": 184000000, "distance_interval_m": 2000000, "distance_lead_m": 200000, "rebase_rule": "SCHEDULED"})
	x.swaps(t, 193500000, 10)
	x.reads(t, 600000, 2)
	// The first service was due at 186 000 km and the second is due at 188 000 km,
	// where the vehicle was before the new odometer.
	answer := x.ask(t, x.owner, "/maintenance/plans/save", advanceCommand(t, 1, map[string]any{"action": "COMPLETE_OCCURRENCE", "plan_id": plan, "occurrence_id": occurrence,
		"eval_day": daysAgo(1), "current_odometer_m": 600000}), 200, "")["result"].(map[string]any)
	x.reads(t, 700000, 0.01)
	if got := x.listed(t, plan); seen(got) != "OVERDUE -6.2e+06 <nil>" || got["due_odometer_m"] != 0.0 || answer["next_due_odometer_m"] != 0.0 {
		t.Fatal("after the service:", got["due_odometer_m"], answer["next_due_odometer_m"], seen(got))
	}
}
