//go:build integration

package adapters_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/jackc/pgx/v5"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// inScope runs a statement as the owner of the schema inside the company.
func (x payableState) inScope(t *testing.T, statement string, args ...any) {
	t.Helper()
	if err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, x.org); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), statement, args...)
		return err
	}); err != nil {
		t.Fatal(statement, err)
	}
}

// reads adds one valid reading to the odometer in use, some days ago, and the
// projection that the database keeps of it.
func (x payableState) reads(t *testing.T, value int64, daysAgo float64) string {
	t.Helper()
	id := onboardingID(t)
	plantRow(t, x.f, `INSERT INTO org_meter_readings SELECT c.* FROM org_meter_readings a,
  jsonb_populate_record(a,jsonb_build_object('id',$3::text,'operation_id',$3::text,'value',$4::bigint,'occurred_at',clock_timestamp()-make_interval(secs=>86400*$5::float8),'occurred_submicro',0,'state','VALID')) c
  WHERE a.org_id=$1 AND a.id=(SELECT r.id FROM org_meter_readings r JOIN org_meters m ON (m.org_id,m.id)=(r.org_id,r.meter_id) AND m.removed_at IS NULL AND m.kind='ODOMETER'
   WHERE m.org_id=$1 AND m.asset_id=$2 ORDER BY r.occurred_at DESC LIMIT 1)`,
		x.org, x.vehicle.AssetID, id, value, daysAgo)
	x.projected(t)
	return id
}

func (x payableState) projected(t *testing.T) {
	t.Helper()
	x.inScope(t, `SELECT org_meter_current_rebuild($1)`, x.org)
}

// voids takes a reading out of the valid ones, as a correction does.
func (x payableState) voids(t *testing.T, reading string) {
	t.Helper()
	plantRow(t, x.f, `INSERT INTO org_meter_reading_states(org_id,meter_id,reading_id,revision,state,cause,operation_id,actor_membership_id,reason)
 SELECT org_id,meter_id,id,COALESCE((SELECT max(s.revision) FROM org_meter_reading_states s WHERE s.org_id=r.org_id AND s.reading_id=r.id),0)+1,'VOIDED','VOIDED',gen_random_uuid(),$3,'Synthetic correction' FROM org_meter_readings r WHERE org_id=$1 AND id=$2`,
		x.org, reading, x.owner.member)
	x.projected(t)
}

// since moves the history of the odometer to an opening reading long ago.
func (x payableState) since(t *testing.T, days int) { t.Helper(); x.opened(t, float64(days)) }

func (x payableState) opened(t *testing.T, daysAgo float64) {
	t.Helper()
	at := time.Now().UTC().Add(-time.Duration(daysAgo * 24 * float64(time.Hour))).Truncate(time.Microsecond)
	plantRow(t, x.f, `UPDATE org_meter_readings r SET occurred_at=$3,occurred_submicro=0 FROM org_meter_segments s WHERE (s.org_id,s.opening_reading_id)=(r.org_id,r.id) AND r.org_id=$1 AND s.meter_id IN (SELECT id FROM org_meters WHERE org_id=$1 AND asset_id=$2)`, x.org, x.vehicle.AssetID, at)
	plantRow(t, x.f, `UPDATE org_meter_segments SET opened_at=$3,opened_submicro=0 WHERE org_id=$1 AND meter_id IN (SELECT id FROM org_meters WHERE org_id=$1 AND asset_id=$2)`, x.org, x.vehicle.AssetID, at)
	plantRow(t, x.f, `UPDATE org_meters SET installed_at=$3,installed_submicro=0 WHERE org_id=$1 AND asset_id=$2`, x.org, x.vehicle.AssetID, at)
}

// swaps replaces the odometer some days ago: the old one ends at a value, which
// was read on it just before, and the new one starts at zero.
func (x payableState) swaps(t *testing.T, value int64, daysAgo float64) {
	t.Helper()
	last := x.reads(t, value, daysAgo+0.0001)
	old, fresh, opening, segment := x.value(t, `SELECT id::text FROM org_meters WHERE org_id=$1 AND asset_id=$2 AND kind='ODOMETER' AND removed_at IS NULL`, x.vehicle.AssetID), onboardingID(t), onboardingID(t), onboardingID(t)
	at := time.Now().UTC().Add(-time.Duration(daysAgo * 24 * float64(time.Hour))).Truncate(time.Microsecond)
	plantRow(t, x.f, `UPDATE org_meters SET removed_at=$3,removal_operation_id=gen_random_uuid() WHERE org_id=$1 AND id=$2`, x.org, old, at)
	plantRow(t, x.f, `INSERT INTO org_meters SELECT c.* FROM org_meters a,jsonb_populate_record(a,jsonb_build_object('id',$3::text,'installed_at',$4::timestamptz,'removed_at',NULL,'removal_operation_id',NULL)) c WHERE a.org_id=$1 AND a.id=$2`, x.org, old, fresh, at)
	plantRow(t, x.f, `INSERT INTO org_meter_readings SELECT c.* FROM org_meter_readings a,
  jsonb_populate_record(a,jsonb_build_object('id',$4::text,'operation_id',$4::text,'meter_id',$3::text,'segment_id',$5::text,'value',0,'occurred_at',$6::timestamptz,'occurred_submicro',0,'state','VALID')) c
  WHERE a.org_id=$1 AND a.id=(SELECT id FROM org_meter_readings WHERE org_id=$1 AND meter_id=$2 LIMIT 1)`, x.org, old, fresh, opening, segment, at)
	plantRow(t, x.f, `INSERT INTO org_meter_segments SELECT c.* FROM org_meter_segments a,
  jsonb_populate_record(a,jsonb_build_object('id',$5::text,'meter_id',$3::text,'opening_reading_id',$4::text,'opened_at',$6::timestamptz)) c WHERE a.org_id=$1 AND a.meter_id=$2`, x.org, old, fresh, opening, segment, at)
	plantRow(t, x.f, `UPDATE org_meter_segments SET closed_at=$3,closing_kind='REMOVAL',closing_value=$5,closing_reading_id=$4,closing_previous_reading_id=$4,closing_implied_usage=0,closing_operation_id=gen_random_uuid() WHERE org_id=$1 AND meter_id=$2`, x.org, old, at, last, value)
	x.projected(t)
}

func (x payableState) plan(t *testing.T, fields map[string]any) (plan, occurrence, state string) {
	t.Helper()
	command := map[string]any{"action": "SAVE", "asset_id": x.vehicle.AssetID, "name": "Synthetic service"}
	if fields["baseline_odometer_m"] != nil {
		command["distance_interval_m"], command["distance_lead_m"] = 10000000, 1000000
	}
	maps.Copy(command, fields)
	got := x.ask(t, x.owner, "/maintenance/plans/save", advanceCommand(t, 0, command), 200, "")["result"].(map[string]any)
	return got["plan_id"].(string), got["occurrence_id"].(string), got["state"].(string)
}

// listed is what the plan list answers about one plan.
func (x payableState) listed(t *testing.T, plan string) map[string]any {
	t.Helper()
	got := x.ask(t, x.owner, "/maintenance/plans/list", map[string]any{}, 200, "")
	for _, raw := range got["plans"].([]any) {
		if p := raw.(map[string]any); p["id"] == plan {
			return p
		}
	}
	t.Fatal("plan not listed", plan)
	return nil
}

func daysAgo(n int) string {
	return time.Now().UTC().Add(-3*time.Hour).AddDate(0, 0, -n).Format(time.DateOnly)
}

type serviceWorker struct {
	payableState
	job intelpg.ServiceEvaluator
}

func serviceEvaluation(t *testing.T, x payableState) serviceWorker {
	t.Helper()
	handlers, err := enterprisesuite.MaintenanceHandlers(enterprisesuite.Options{Enabled: true, Pool: x.f.Runtime})
	if err != nil || len(handlers) != 1 {
		t.Fatal("service evaluation handler", err)
	}
	return serviceWorker{payableState: x, job: handlers[0].(intelpg.ServiceEvaluator)}
}

func (w serviceWorker) run(t *testing.T) {
	t.Helper()
	if err := w.job.Handle(t.Context(), jobs.Job{Kind: intelpg.ServiceEvaluationKind, Payload: json.RawMessage(`{"version":1}`)}); err != nil {
		t.Fatal("service evaluation", err)
	}
}

// told renders the counts of one kind of notice that the owner received.
func (w serviceWorker) told(t *testing.T, kind string) string {
	t.Helper()
	return w.value(t, `SELECT COALESCE(string_agg(r.params->>'count',',' ORDER BY r.created_at),'') FROM org_notification_notices n JOIN org_notification_requests r ON (r.org_id,r.id)=(n.org_id,n.request_id) WHERE n.org_id=$1 AND r.kind=$2 AND n.membership_id=$3`, kind, w.owner.member)
}

func (w serviceWorker) stored(t *testing.T, occurrence string) string {
	t.Helper()
	return w.value(t, `SELECT concat_ws(' ',state,remaining_m,revision,COALESCE(previous_state,'-'),(recalculated_at IS NOT NULL)::int,(overdue_alerted_at IS NOT NULL)::int) FROM org_maintenance_occurrences WHERE org_id=$1 AND id=$2`, occurrence)
}

// BR-MAINT-003: the use comes from the meter history of the fleet. The values
// of the request decide nothing, and a replaced meter does not start again.
func TestServiceStateComesFromTheMeterHistory(t *testing.T) {
	x := payableHTTP(t)
	x.since(t, 90)
	x.reads(t, 184000000, 60)
	x.reads(t, 193100000, 2)
	plan, occurrence, state := x.plan(t, map[string]any{"baseline_day": daysAgo(60), "baseline_odometer_m": 184000000, "current_odometer_m": 184000000})
	if state != "DUE" {
		t.Fatal("the value of the request decided the state", state)
	}
	if got := x.listed(t, plan); got["occurrence_state"] != "DUE" || got["remaining_m"] != float64(900000) || got["deciding_trigger"] != "DISTANCE" || got["insufficient_triggers"] != nil {
		t.Fatal("use since the service", got)
	}
	recompute := advanceCommand(t, 1, map[string]any{"action": "RECOMPUTE", "plan_id": plan, "occurrence_id": occurrence, "current_odometer_m": 250000000, "eval_day": "2030-01-01"})
	if got := x.ask(t, x.owner, "/maintenance/plans/save", recompute, 200, "")["result"].(map[string]any); got["state"] != "DUE" {
		t.Fatal("a value of the request moved the state", got)
	}
	// The odometer breaks at 193 500 000 m yesterday and the new one starts at 0.
	x.swaps(t, 193500000, 1)
	x.reads(t, 700000, 0.01)
	if got := x.listed(t, plan); got["occurrence_state"] != "OVERDUE" || got["remaining_m"] != float64(-200000) {
		t.Fatal("use across a replaced odometer", got)
	}
}

// BR-MAINT-009: a use that nobody read is not zero. The other trigger decides
// and the list says which one has no data.
func TestUnknownUseIsNotZero(t *testing.T) {
	x := payableHTTP(t)
	x.since(t, 90)
	x.reads(t, 184000000, 60)
	plan, _, state := x.plan(t, map[string]any{"baseline_day": daysAgo(59), "baseline_odometer_m": 184000000, "current_odometer_m": 250000000, "time_interval_days": 100, "time_lead_days": 50})
	got := x.listed(t, plan)
	if state != "DUE" || got["deciding_trigger"] != "TIME" || got["remaining_m"] != nil || fmt.Sprint(got["insufficient_triggers"]) != "[DISTANCE]" || got["missing_reading"] != true {
		t.Fatal("unknown use", state, got)
	}
	x.reads(t, 184100000, 1)
	if got = x.listed(t, plan); got["remaining_m"] != float64(9900000) || got["insufficient_triggers"] != nil || got["missing_reading"] != nil {
		t.Fatal("use after the first reading", got)
	}
}

// BR-MAINT-007, BR-MAINT-008, BR-MAINT-013: a reading and a correction move the
// stored state both ways without a request, the alert follows the state and is
// told once, and the work order that came from it stays.
func TestReadingsAndCorrectionsMoveTheService(t *testing.T) {
	x := payableHTTP(t)
	w := serviceEvaluation(t, x)
	x.since(t, 90)
	x.reads(t, 184000000, 60)
	plan, occurrence, state := x.plan(t, map[string]any{"baseline_day": daysAgo(60), "baseline_odometer_m": 184000000, "current_odometer_m": 184000000})
	if state != "UPCOMING" {
		t.Fatal("first state", state)
	}
	order, _ := x.repair(t, x.vehicle.AssetID, occurrence)
	wrong := x.reads(t, 194050000, 1)
	// The list does not wait for the job (state-model §4, rule 6).
	if got := x.listed(t, plan); got["occurrence_state"] != "OVERDUE" || got["occurrence_revision"] != float64(1) {
		t.Fatal("state at the reading", got)
	}
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() { w.run(t) })
	}
	wait.Wait()
	w.run(t)
	if got := w.stored(t, occurrence) + "|" + w.told(t, "maint.service.overdue"); got != "OVERDUE -50000 2 UPCOMING 0 1|1" {
		t.Fatal("after the reading", got)
	}
	x.voids(t, wrong)
	x.reads(t, 193550000, 0.9)
	w.run(t)
	if got := w.stored(t, occurrence) + "|" + w.told(t, "maint.service.overdue"); got != "DUE 450000 3 OVERDUE 1 0|1" {
		t.Fatal("after the correction", got)
	}
	orders := x.ask(t, x.owner, "/maintenance/work-orders/list", map[string]any{}, 200, "")["work_orders"].([]any)
	kept := ""
	for _, raw := range orders {
		if o := raw.(map[string]any); o["id"] == order {
			kept = fmt.Sprint(o["state"], " ", o["occurrence_recalculated"])
		}
	}
	if kept != "APPROVED true" {
		t.Fatal("the work order was not kept and flagged", kept)
	}
	x.reads(t, 194100000, 0.1)
	w.run(t)
	if got := w.stored(t, occurrence) + "|" + w.told(t, "maint.service.overdue"); got != "OVERDUE -100000 4 DUE 1 1|1,1" {
		t.Fatal("overdue again", got)
	}
	if got := x.value(t, `SELECT string_agg(action,',' ORDER BY recorded_at) FROM org_audit_events WHERE org_id=$1 AND action LIKE 'maint.%.notified'`); strings.Count(got, "maint.overdue.notified") != 2 {
		t.Fatal("audit of the alerts", got)
	}
}

// BR-MAINT-009: thirty days without a reading is told once, and a reading ends it.
func TestThirtyDaysWithoutAReadingAreTold(t *testing.T) {
	x := payableHTTP(t)
	w := serviceEvaluation(t, x)
	x.since(t, 90)
	x.reads(t, 184000000, 29)
	x.plan(t, map[string]any{"baseline_day": daysAgo(60), "baseline_odometer_m": 183500000, "current_odometer_m": 184000000})
	w.run(t)
	if got := w.told(t, "maint.reading.missing"); got != "" {
		t.Fatal("told after 29 days", got)
	}
	plantRow(t, x.f, `UPDATE org_meter_readings SET occurred_at=occurred_at-interval '1 day' WHERE org_id=$1 AND value=184000000`, x.org)
	plantRow(t, x.f, `UPDATE org_maintenance_occurrences SET evaluated_day=evaluated_day-1,reading_day=reading_day-1 WHERE org_id=$1`, x.org)
	w.run(t)
	w.run(t)
	if got := w.told(t, "maint.reading.missing") + "|" + w.told(t, "maint.service.overdue"); got != "1|" {
		t.Fatal("told after 30 days", got)
	}
	x.reads(t, 184200000, 0.1)
	w.run(t)
	if got := x.value(t, `SELECT count(*)::text FROM org_maintenance_occurrences WHERE org_id=$1 AND reading_alerted_at IS NOT NULL`); got != "0" {
		t.Fatal("the alert outlived the reading")
	}
}

// BR-MAINT-009: the company chooses from 7 to 90 days. A client that does not
// send the limit keeps it, and a longer limit withdraws an early alert.
func TestTheCompanyChoosesTheDaysWithoutAReading(t *testing.T) {
	x := payableHTTP(t)
	w := serviceEvaluation(t, x)
	x.since(t, 90)
	x.reads(t, 184000000, 10)
	x.plan(t, map[string]any{"baseline_day": daysAgo(60), "baseline_odometer_m": 183500000, "current_odometer_m": 184000000})
	limit := func() any {
		t.Helper()
		got := x.ask(t, x.owner, "/intelligence/settings/read", map[string]any{}, 200, "")["settings"].(map[string]any)
		if err := x.schemas["EnterpriseFindingSettings"].Value.VisitJSON(got); err != nil {
			t.Fatal("the limits violate their contract", err, got)
		}
		// The server always sends every limit, so the contract promises each one.
		answer := x.schemas["EnterpriseFindingSettings"].Value
		for _, promised := range []*openapi3.Schema{answer, answer.Properties["limits"].Value} {
			for name := range promised.Properties {
				if !slices.Contains(promised.Required, name) {
					t.Fatal("the contract does not require", name)
				}
			}
		}
		return got["missing_reading_days"]
	}
	choose := func(days any, status int, code string) {
		t.Helper()
		body := advanceCommand(t, 0, map[string]any{"duplicate_window_minutes": 30, "max_speed_kmh": 150, "tank_tolerance_percent": 5, "outlier_threshold_percent": 20,
			"doc_quantity_tolerance_percent": 1, "doc_date_tolerance_days": 1, "price_threshold_percent": 5, "price_min_diff_cents": 1000})
		if days != nil {
			body["missing_reading_days"] = days
		}
		x.ask(t, x.owner, "/intelligence/settings/save", body, status, code)
	}
	silent := func() any {
		t.Helper()
		plans := x.ask(t, x.owner, "/maintenance/plans/list", map[string]any{}, 200, "")["plans"].([]any)
		return plans[0].(map[string]any)["missing_reading"]
	}
	w.run(t)
	if limit() != float64(30) || silent() != nil || w.told(t, "maint.reading.missing") != "" {
		t.Fatal("ten days are inside the initial limit", limit(), silent())
	}
	choose(6, 422, "VALIDATION_FAILED")
	choose(91, 422, "VALIDATION_FAILED")
	choose(nil, 200, "")
	if limit() != float64(30) {
		t.Fatal("the first save without the limit", limit())
	}
	nextDay := func() {
		plantRow(t, x.f, `UPDATE org_maintenance_occurrences SET evaluated_day=evaluated_day-1 WHERE org_id=$1`, x.org)
		w.run(t)
	}
	choose(10, 200, "")
	choose(nil, 200, "")
	w.run(t)
	nextDay()
	nextDay()
	if limit() != float64(10) || silent() != true || w.told(t, "maint.reading.missing") != "1" {
		t.Fatal("the limit of the company", limit(), silent(), w.told(t, "maint.reading.missing"))
	}
	choose(90, 200, "")
	nextDay()
	if got := x.value(t, `SELECT count(*)::text FROM org_maintenance_occurrences WHERE org_id=$1 AND reading_alerted_at IS NOT NULL`); got != "0" || silent() != nil {
		t.Fatal("a longer limit kept the early alert", got, silent())
	}
}

// BR-MAINT-013: an overdue service stops the asset only when the organization
// marked the plan as blocking, and only while it is overdue.
func TestOnlyABlockingPlanStopsTheVehicle(t *testing.T) {
	x := payableHTTP(t)
	available := func() string {
		got := x.ask(t, x.owner, "/fleet/assets/"+x.vehicle.AssetID+"/availability/read", map[string]any{}, 200, "")
		if err := x.schemas["EnterpriseFleetAvailability"].Value.VisitJSON(got); err != nil {
			t.Fatal("availability violates its contract", err, got)
		}
		kinds := []string{got["availability"].(string)}
		for _, c := range got["causes"].([]any) {
			kinds = append(kinds, c.(map[string]any)["kind"].(string))
		}
		return strings.Join(kinds, " ")
	}
	overdue := map[string]any{"baseline_day": daysAgo(40), "time_interval_days": 30, "time_lead_days": 5}
	if _, _, state := x.plan(t, overdue); state != "OVERDUE" || available() != "AVAILABLE" {
		t.Fatal("a plan without the mark stopped the vehicle", state, available())
	}
	overdue["blocking"] = true
	plan, occurrence, _ := x.plan(t, overdue)
	if got := available(); got != "BLOCKED MAINTENANCE_OVERDUE" {
		t.Fatal("blocking plan", got)
	}
	done := advanceCommand(t, 1, map[string]any{"action": "COMPLETE_OCCURRENCE", "plan_id": plan, "occurrence_id": occurrence, "eval_day": daysAgo(0)})
	x.ask(t, x.owner, "/maintenance/plans/save", done, 200, "")
	if got := available(); got != "AVAILABLE" {
		t.Fatal("after the service", got)
	}
}
