//go:build integration

package adapters_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// lines writes each entry of a list of the overview as its named fields.
func lines(entry map[string]any, list string, fields ...string) []string {
	var out []string
	rows, _ := entry[list].([]any)
	for _, raw := range rows {
		row, parts := raw.(map[string]any), []string{}
		for _, field := range fields {
			if v, ok := row[field]; ok {
				parts = append(parts, fmt.Sprint(v))
			} else {
				parts = append(parts, "-")
			}
		}
		out = append(out, strings.Join(parts, " "))
	}
	return out
}

func sameLines(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s\n got %q\nwant %q", what, got, want)
	}
}

// BR-KPI-004, BR-KPI-006, IND-002: each product has its own volume and its own
// consumption, and no figure adds two of them. The additive is bought by
// volume and is never fuel of a consumption.
func TestOverviewHasOneLineForEachProduct(t *testing.T) {
	x := payableHTTP(t)
	reading := 184_190_000
	fill := func(product, unit, quantity string, km int) string {
		t.Helper()
		reading += km * 1000
		millilitres, err := strconv.Atoi(quantity)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := x.amends.buy(t, quantity, fmt.Sprint(millilitres*649/1000), fmt.Sprint(reading), nil)
		if product != "DIESEL_S10" {
			plantRow(t, x.f, `UPDATE org_fuelings SET product=$3,unit=$4 WHERE org_id=$1 AND id=$2`, x.org, id, product, unit)
		}
		return id
	}
	read := func() map[string]map[string]any { return x.amends.kpis(t, map[string]any{"dimension": "ORG"}) }
	fill("DIESEL_S10", "L", "80000", 0)
	fill("DIESEL_S10", "L", "30000", 300)
	fill("ARLA_32", "L", "10000", 0)
	values := read()
	if v := values["IND-002"]; v["display_value"] != "110000" || v["status"] != "COMPUTED" || v["approved_count"] != 2.0 {
		t.Fatal("the additive entered the volume of the fuel", v)
	}
	if v := values["IND-003"]; v["display_value"] != "10.00" || v["excluded_count"] != 0.0 {
		t.Fatal("the additive broke the consumption", v)
	}
	fill("ETHANOL", "L", "40000", 100)
	fill("ETHANOL", "L", "25000", 150)
	fill("CNG", "M3", "12000", 50)
	op := x.op(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) { p["reading"].(map[string]any)["value"] = fmt.Sprint(reading + 1000) })
	if ack, err := x.process(t, x.syncFixtureState, op); err != nil || ack.Result() != protocol.Accepted {
		t.Fatal("fueling not accepted", err, ack.Code())
	}
	values = read()
	for _, id := range []string{"IND-002", "IND-003", "IND-004", "IND-006"} {
		if v := values[id]; v["status"] != "INSUFFICIENT_DATA" || v["display_value"] != nil {
			t.Fatal("one figure over two products", v)
		}
	}
	sameLines(t, "volume", lines(values["IND-002"], "products", "product", "display_value", "unit", "approved_count", "pending_count"),
		"ARLA_32 10000 mL 1 0", "CNG 12000 milli_m3 1 0", "DIESEL_S10 110000 mL 2 1", "ETHANOL 65000 mL 2 0")
	// The span that changes the product has no figure. It is counted on the
	// product that opened it, with what it misses.
	sameLines(t, "km/L", lines(values["IND-003"], "products", "product", "display_value", "unit", "approved_count", "excluded_by", "insufficiency_reason"),
		"CNG - km/L 0 - METHOD_UNSUPPORTED", "DIESEL_S10 10.00 km/L 1 map[MIXED_PRODUCTS:1] -", "ETHANOL 6.00 km/L 1 - -")
	sameLines(t, "L/100 km", lines(values["IND-004"], "products", "product", "display_value"), "CNG -", "DIESEL_S10 10.00", "ETHANOL 16.67")
	sameLines(t, "cost per km", lines(values["IND-006"], "products", "product", "display_value"), "CNG -", "DIESEL_S10 65", "ETHANOL 108")
	if len(lines(values["IND-005"], "products", "product")) != 0 {
		t.Fatal("distance shown as hours", values["IND-005"])
	}
}

// IND-013, IND-014, IND-015, IND-019: a count of what waits says what it is
// made of and how long the oldest waits, and only of what the person reads.
func TestOverviewDividesWhatWaits(t *testing.T) {
	x := payableHTTP(t)
	const day = 86400
	read := func(who matrixPerson) map[string]map[string]any {
		t.Helper()
		out := map[string]map[string]any{}
		for _, raw := range x.ask(t, who, "/intelligence/kpis/overview", map[string]any{"dimension": "ORG"}, 200, "")["overview"].(map[string]any)["values"].([]any) {
			out[raw.(map[string]any)["indicator_id"].(string)] = raw.(map[string]any)
		}
		return out
	}
	groups := func(v map[string]any) []string {
		rows, _ := v["groups"].([]any)
		for _, raw := range rows {
			row := raw.(map[string]any)
			row["days"] = int(row["oldest_seconds"].(float64)) / day
		}
		return lines(v, "groups", "kind", "severity", "returned", "count", "days")
	}
	oldest := func(v map[string]any) any {
		if v["oldest_seconds"] == nil {
			return nil
		}
		return int(v["oldest_seconds"].(float64)) / day
	}
	for id, v := range read(x.owner) {
		if (id == "IND-013" || id == "IND-014" || id == "IND-019") && (v["display_value"] != "0" || v["groups"] != nil || v["oldest_seconds"] != nil) {
			t.Fatal("nothing waits", v)
		}
	}

	// Records. What was returned waits for its author, and what was sent again
	// waits since it was sent again.
	submit := func(fuel bool) string {
		t.Helper()
		if fuel {
			op := x.op(t, x.syncFixtureState, x.declaredNow(t), nil)
			if ack, err := x.process(t, x.syncFixtureState, op); err != nil || ack.Result() != protocol.Accepted {
				t.Fatal("fueling not accepted", err)
			}
			return op.Snapshot().Entity.ID
		}
		return x.cost(t, "COMPANY", "1250", false)
	}
	entry := func(id string, sequence int, kind, state string, days int) {
		t.Helper()
		plantRow(t, x.f, `INSERT INTO org_fueling_review_entries SELECT c.* FROM (SELECT * FROM org_fueling_review_entries WHERE org_id=$1 ORDER BY sequence LIMIT 1) a,
 jsonb_populate_record(NULL::org_fueling_review_entries,to_jsonb(a)||jsonb_build_object('fueling_id',$2::text,'sequence',$3::int,'kind',$4::text,'state',$5::text,'operation_id',$6::text,
 'reason',CASE WHEN $4='RETURN' THEN 'Synthetic reason' ELSE '' END,'recorded_at',clock_timestamp()-make_interval(days=>$7))||
 CASE WHEN $4='RESUBMIT' THEN '{"revision":2,"corrected_quantity":80000,"corrected_paid_centavos":51920,"corrected_fill":"FULL"}'::jsonb ELSE '{}' END) c`,
			x.org, id, sequence, kind, state, onboardingID(t), days)
	}
	waits, opened, returned, again := submit(true), submit(true), submit(true), submit(true)
	for id, days := range map[string]int{waits: 3, opened: 5, returned: 9, again: 12} {
		plantRow(t, x.f, `UPDATE org_fueling_review_entries SET recorded_at=clock_timestamp()-make_interval(days=>$3) WHERE org_id=$1 AND fueling_id=$2`, x.org, id, days)
	}
	entry(opened, 2, "OPEN", "IN_REVIEW", 1)
	entry(returned, 2, "OPEN", "IN_REVIEW", 8)
	entry(returned, 3, "RETURN", "RETURNED", 7)
	entry(again, 2, "OPEN", "IN_REVIEW", 11)
	entry(again, 3, "RETURN", "RETURNED", 10)
	entry(again, 4, "RESUBMIT", "SUBMITTED", 4)
	expense := submit(false)
	plantRow(t, x.f, `UPDATE org_expenses SET received_at=clock_timestamp()-interval '2 days' WHERE org_id=$1 AND id=$2`, x.org, expense)
	for state, days := range map[string]int{"REQUESTED": 6, "QUOTED": 1, "APPROVED": 30} {
		id := onboardingID(t)
		plantRow(t, x.f, `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id,created_at)
 VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic repair',$4,$5,clock_timestamp()-make_interval(days=>$6))`, x.org, id, x.vehicle.AssetID, state, x.owner.member, days)
	}

	for i, state := range []string{"UNALLOCATED", "UNALLOCATED", "PARTIALLY_ALLOCATED", "OVER_ALLOCATED", "RECONCILED", "UNALLOCATED"} {
		storage := "STORED"
		if i == 5 {
			storage = "DELETED"
		}
		id := onboardingID(t)
		plantRow(t, x.f, `INSERT INTO org_documents(org_id,id,kind,data_mode,operation_id,created_by,original_sha256,original_bytes,original_type,storage_state,storage_revision,extraction_state,extraction_revision,
 structure_state,structure_revision,conference_state,conference_revision,reconciliation_state,fiscal_state,fiscal_revision,created_at)
 VALUES($1,$2,'RECEIPT','SYNTHETIC',$2,$3,repeat('ab',32),1024,'image/jpeg',$4,1,'NONE',1,'NOT_APPLICABLE',1,'UNCONFERRED',1,$5,'NOT_CONSULTED',1,clock_timestamp()-make_interval(days=>$6))`,
			x.org, id, x.owner.account, storage, state, i+1)
	}

	held := func(operation, code string, days int, resolved bool) {
		t.Helper()
		id, item := onboardingID(t), onboardingID(t)
		plantRow(t, x.f, `INSERT INTO org_sync_operations SELECT c.* FROM (SELECT * FROM org_sync_operations WHERE org_id=$1 LIMIT 1) o,jsonb_populate_record(NULL::org_sync_operations,to_jsonb(o)||jsonb_build_object('operation_id',$2::text,'operation_type',$3::text)) c`, x.org, id, operation)
		plantRow(t, x.f, `INSERT INTO org_sync_acknowledgements SELECT c.* FROM (SELECT * FROM org_sync_acknowledgements WHERE org_id=$1 AND result='ACCEPTED' LIMIT 1) a,
 jsonb_populate_record(NULL::org_sync_acknowledgements,to_jsonb(a)||jsonb_build_object('operation_id',$2::text,'result','ACCEPTED_FOR_REVIEW','code',$3::text,'entity_revision',NULL,'review_item_id',$4::text,'review_proof_version',1,'received_at',clock_timestamp()-make_interval(days=>$5))) c`, x.org, id, code, item, days)
		plantRow(t, x.f, `INSERT INTO org_sync_review_items(org_id,id,operation_id,operation_type,operation_schema,payload_digest,code,author_employee_id) VALUES($1,$2,$3,$4,1,'sha256:'||repeat('0',64),$5,$6)`, x.org, item, id, operation, code, x.owner.employee)
		if resolved {
			plantRow(t, x.f, `INSERT INTO org_sync_review_resolutions(org_id,id,review_item_id,expected_revision,outcome,reason,reviewer_account_id,reviewer_membership_id,reviewer_employee_id,reviewer_session_id,request_hash,resolved_at,canonical_resolution)
 VALUES($1,$2,$3,1,'REFUSED','Synthetic reason',$2,$2,$2,$2,repeat('0',64),clock_timestamp(),'x')`, x.org, id, item)
		}
	}
	held("trip.finish", "ORPHAN_REFERENCE", 2, false)
	held("meter.reading.record", "ORPHAN_REFERENCE", 8, false)
	held("meter.reading.record", "STALE_REVISION", 1, false)
	held("meter.reading.record", "PERIOD_LOCKED", 20, true)
	held("trip.track.points", "ASSET_BUSY", 20, false)
	held("fueling.submit", "ASSET_UNAVAILABLE", 3, false)
	held("fueling.correct", "PERIOD_LOCKED", 5, false)
	held("fueling.cancel", "STALE_REVISION", 4, false)
	held("expense.submit", "PERMISSION_CHANGED", 6, false)

	finding := func(kind, severity, state string, days int) {
		t.Helper()
		id := onboardingID(t)
		plantRow(t, x.f, `INSERT INTO org_findings(org_id,id,finding_type,subject_key,severity,state,title,non_proof_note,decision_reason,created_at)
 VALUES($1,$2::uuid,$3,$2::uuid::text,$4,$5,'Synthetic finding','Synthetic note','Synthetic reason',clock_timestamp()-make_interval(days=>$6))`, x.org, id, kind, severity, state, days)
	}
	finding("FT-001", "MEDIUM", "OPEN", 4)
	finding("FT-001", "MEDIUM", "IN_REVIEW", 6)
	finding("FT-001", "HIGH", "OPEN", 1)
	finding("FT-002", "LOW", "OPEN", 9)
	finding("FT-004", "HIGH", "OPEN", 50)
	finding("FT-002", "LOW", "CONFIRMED", 90)
	plantRow(t, x.f, `INSERT INTO org_finding_settings(org_id,enabled_types_json) VALUES($1,'["FT-001","FT-002"]')`, x.org)

	values := read(x.owner)
	for id, want := range map[string]struct {
		count  string
		oldest int
		groups []string
	}{
		"IND-013": {"6", 6, []string{"EXPENSE - - 1 2", "FUELING - - 3 5", "FUELING - true 1 7", "WORK_ORDER - - 2 6"}},
		"IND-014": {"4", 4, []string{"OVER_ALLOCATED - - 1 4", "PARTIALLY_ALLOCATED - - 1 3", "UNALLOCATED - - 2 2"}},
		"IND-015": {"7", 8, []string{"ASSET_UNAVAILABLE - - 1 3", "ORPHAN_REFERENCE - - 2 8", "PERIOD_LOCKED - - 1 5", "PERMISSION_CHANGED - - 1 6", "STALE_REVISION - - 2 4"}},
		"IND-019": {"4", 9, []string{"FT-001 HIGH - 1 1", "FT-001 MEDIUM - 2 6", "FT-002 LOW - 1 9"}},
	} {
		v := values[id]
		sameLines(t, id, groups(v), want.groups...)
		if v["display_value"] != want.count || oldest(v) != want.oldest {
			t.Fatal("total of", id, v)
		}
	}

	// Each queue counts only what its own list would show the person: a
	// supervisor reads no work order, document or finding, and decides the held
	// trips and readings; finance decides the held fuelings and expenses.
	as := func(role string) map[string]map[string]any {
		t.Helper()
		person := matrixNewPerson(t, x.deviceFixtureState, x.router)
		matrixAssign(t, x.deviceFixtureState, person, role, "ORG", "ACTIVE")
		return read(person)
	}
	supervisor, finance := as("SUPERVISOR"), as("FINANCE")
	sameLines(t, "records of a supervisor", groups(supervisor["IND-013"]), "EXPENSE - - 1 2", "FUELING - - 3 5", "FUELING - true 1 7")
	sameLines(t, "held records of a supervisor", groups(supervisor["IND-015"]), "ORPHAN_REFERENCE - - 2 8", "STALE_REVISION - - 1 1")
	sameLines(t, "held records of finance", groups(finance["IND-015"]), "ASSET_UNAVAILABLE - - 1 3", "PERIOD_LOCKED - - 1 5", "PERMISSION_CHANGED - - 1 6", "STALE_REVISION - - 1 4")
	if supervisor["IND-013"]["display_value"] != "4" || supervisor["IND-015"]["display_value"] != "3" || finance["IND-015"]["display_value"] != "4" {
		t.Fatal("totals", supervisor["IND-013"], supervisor["IND-015"], finance["IND-015"])
	}
	for _, id := range []string{"IND-014", "IND-019"} {
		if v := supervisor[id]; v["status"] != "INSUFFICIENT_DATA" || v["display_value"] != nil || v["groups"] != nil || v["oldest_seconds"] != nil || v["numerator"] != float64(0) {
			t.Error("a queue that the supervisor does not read", v)
		}
		if v, all := finance[id], values[id]; v["display_value"] != all["display_value"] || !slices.Equal(groups(v), groups(all)) {
			t.Error("a queue that finance reads", v)
		}
	}
}

// IND-009, IND-010, BR-KPI-007: the vehicles without a usage are named with
// what each one misses, one without any reading among them, and the answer
// says which days it covers, in which zone, and when it was computed.
func TestOverviewNamesTheVehiclesLeftOutAndItsBasis(t *testing.T) {
	x := payableHTTP(t)
	never, machine := x.anotherVehicle(t), x.anotherVehicle(t)
	plantRow(t, x.f, `UPDATE org_assets SET usage_basis='HOURS' WHERE org_id=$1 AND id=$2`, x.org, machine)
	plantRow(t, x.f, `UPDATE org_assets SET name='Synthetic spare' WHERE org_id=$1 AND id=$2`, x.org, never)
	left := func(query map[string]any, id string) []string {
		t.Helper()
		v := x.amends.kpis(t, query)[id]
		got := lines(v, "left_out", "asset_id", "reason")
		if n, _ := v["left_out_count"].(float64); int(n) != len(got) {
			t.Fatal("count of the vehicles left out", v)
		}
		return got
	}
	all, one := map[string]any{"dimension": "ORG"}, map[string]any{"dimension": "ASSET", "dimension_id": x.vehicle.AssetID}
	if got := left(all, "IND-009"); len(got) < 2 || !slices.Contains(got, never+" NO_DISTANCE_BASIS") || !slices.Contains(got, x.vehicle.AssetID+" NO_DISTANCE_BASIS") {
		t.Fatal("before any usage", got)
	}
	if km, hours := left(all, "IND-009"), left(all, "IND-010"); slices.Contains(km, machine+" NO_DISTANCE_BASIS") || !slices.Contains(hours, machine+" NO_HOUR_BASIS") || slices.Contains(hours, never+" NO_HOUR_BASIS") {
		t.Fatal("a machine that works by the hour", km, hours)
	}
	x.amends.buy(t, "80000", "51920", "184190000", nil)
	x.amends.buy(t, "30000", "19470", "184490000", nil)
	if got := left(all, "IND-009"); !slices.Contains(got, never+" NO_DISTANCE_BASIS") || slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, x.vehicle.AssetID) }) {
		t.Fatal("after the usage of one vehicle", got)
	}
	sameLines(t, "the vehicle alone", left(one, "IND-009"))
	sameLines(t, "by hours", left(one, "IND-010"))
	old := map[string]any{"dimension": "ASSET", "dimension_id": x.vehicle.AssetID, "period_start": "2001-01-01", "period_end": "2001-12-31"}
	sameLines(t, "a period without readings", left(old, "IND-009"), x.vehicle.AssetID+" NO_DISTANCE_BASIS")
	plantRow(t, x.f, `UPDATE org_assets SET state='INACTIVE' WHERE org_id=$1 AND id=$2`, x.org, never)
	if got := left(all, "IND-009"); slices.Contains(got, never+" NO_DISTANCE_BASIS") {
		t.Fatal("a vehicle out of service and without a cost", got)
	}

	plantRow(t, x.f, `UPDATE org_units SET time_zone='Pacific/Kiritimati' WHERE org_id=$1 AND id=$2`, x.org, x.unit)
	basis := func(query map[string]any) map[string]any {
		t.Helper()
		b := x.ask(t, x.owner, "/intelligence/kpis/overview", query, 200, "")["overview"].(map[string]any)["basis"].(map[string]any)
		at, err := time.Parse(time.RFC3339Nano, b["computed_at"].(string))
		if err != nil || time.Since(at).Abs() > time.Hour {
			t.Fatal("instant of the computation", b, err)
		}
		return b
	}
	if b := basis(all); b["time_zone"] != x.value(t, `SELECT time_zone FROM organizations WHERE org_id=$1`) || b["period_start"] != nil || b["period_end"] != nil {
		t.Fatal("basis of the company", b)
	}
	if b := basis(map[string]any{"dimension": "UNIT", "dimension_id": x.unit, "period_start": "2026-12-01", "period_end": "2026-12-31"}); b["time_zone"] != "Pacific/Kiritimati" || b["period_start"] != "2026-12-01" || b["period_end"] != "2026-12-31" {
		t.Fatal("basis of a unit", b)
	}
}

// IND-020: with both ends the overview compares the period with the days right
// before it, in the same scope. Without the request nothing is compared.
func TestOverviewComparesWithThePreviousPeriod(t *testing.T) {
	x := payableHTTP(t)
	dated := func(paid, day string) {
		t.Helper()
		id := x.cost(t, "COMPANY", paid, true)
		plantRow(t, x.f, `UPDATE org_expenses SET reporting_day=$3 WHERE org_id=$1 AND id=$2`, x.org, id, day)
	}
	dated("3000", "2026-11-10")
	dated("1000", "2026-11-09")
	dated("2000", "2026-11-03")
	dated("7777", "2026-11-02")
	query := map[string]any{"dimension": "UNIT", "dimension_id": x.unit, "period_start": "2026-11-10", "period_end": "2026-11-16"}
	ask := func() map[string]any {
		t.Helper()
		return x.ask(t, x.owner, "/intelligence/kpis/overview", query, 200, "")["overview"].(map[string]any)
	}
	change := func(overview map[string]any) map[string]any {
		t.Helper()
		for _, raw := range overview["values"].([]any) {
			if v := raw.(map[string]any); v["indicator_id"] == "IND-020" {
				return v
			}
		}
		t.Fatal("IND-020 is missing")
		return nil
	}
	if v := change(ask()); v["changes"] != nil {
		t.Fatal("compared without a request", v)
	}
	query["compare_previous"] = true
	overview := ask()
	if b := overview["basis"].(map[string]any); b["previous_start"] != "2026-11-03" || b["previous_end"] != "2026-11-09" {
		t.Fatal("days of the comparison", b)
	}
	if got := lines(change(overview), "changes", "indicator_id", "percent", "current_value", "previous_value"); !slices.Contains(got, "IND-008 0.0 3000 3000") {
		t.Fatal("cost against the days before", got)
	}
	dated("1500", "2026-11-12")
	if got := lines(change(ask()), "changes", "indicator_id", "percent", "current_value", "previous_value"); !slices.Contains(got, "IND-008 50.0 4500 3000") {
		t.Fatal("cost against the days before", got)
	}
	delete(query, "period_end")
	x.ask(t, x.owner, "/intelligence/kpis/overview", query, 422, "VALIDATION_FAILED")
}

// BR-KPI-010: a cost stays with the unit that its record names after the
// vehicle moves to another one, and the vehicle keeps both.
func TestFiguresStayWithTheUnitOfTheRecord(t *testing.T) {
	x := payableHTTP(t)
	other := allocationUnit(t, x.legalFixtureState, "MOVED")
	x.amends.buy(t, "80000", "51920", "184190000", nil)
	x.cost(t, "COMPANY", "1250", true)
	moved := lifecycleDBNow(t, x.legalFixtureState)
	plantRow(t, x.f, `UPDATE org_asset_unit_periods SET valid_to=$3 WHERE org_id=$1 AND asset_id=$2 AND valid_to IS NULL`, x.org, x.vehicle.AssetID, moved)
	plantRow(t, x.f, `INSERT INTO org_asset_unit_periods(org_id,asset_id,unit_id,valid_from) VALUES($1,$2,$3,$4)`, x.org, x.vehicle.AssetID, other, moved)
	plantRow(t, x.f, `UPDATE org_assets SET unit_id=$3 WHERE org_id=$1 AND id=$2`, x.org, x.vehicle.AssetID, other)
	x.amends.buy(t, "30000", "19470", "184490000", nil)
	for name, c := range map[string]struct {
		query        map[string]any
		cost, volume string
	}{
		"the unit of the records": {map[string]any{"dimension": "UNIT", "dimension_id": x.unit}, "53170", "80000"},
		"the unit of today":       {map[string]any{"dimension": "UNIT", "dimension_id": other}, "19470", "30000"},
		"the vehicle":             {map[string]any{"dimension": "ASSET", "dimension_id": x.vehicle.AssetID}, "72640", "110000"},
	} {
		values := x.amends.kpis(t, c.query)
		if values["IND-008"]["display_value"] != c.cost || values["IND-002"]["display_value"] != c.volume {
			t.Errorf("%s: cost %v, volume %v", name, values["IND-008"]["display_value"], values["IND-002"]["display_value"])
		}
	}
}

// BR-KPI-014: the whole answer calls a price difference a difference, whoever
// paid more.
func TestPriceDifferenceIsNeverCalledALoss(t *testing.T) {
	x := payableHTTP(t)
	id, _ := x.amends.buy(t, "80000", "51920", "184190000", nil)
	for _, cents := range []int{4000, -900} {
		plantRow(t, x.f, `INSERT INTO org_price_comparisons(org_id,id,fueling_id,reference_source,status,product,unit,price_condition,coverage_stations,quantity_milli,paid_cents,effective_unit_price_milli,reference_unit_price_milli,reference_cents,difference_cents,difference_per_unit_milli)
 VALUES($1,$2,$3,'OFFICIAL','COMPUTED','DIESEL_S10','L','STANDARD',12,80000,51920,6490,5990,51920-$4::bigint,$4::bigint,500)`, x.org, onboardingID(t), id, cents)
	}
	answer := x.ask(t, x.owner, "/intelligence/kpis/overview", map[string]any{"dimension": "ORG"}, 200, "")
	raw, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ToLower(string(raw))
	if strings.Count(text, "diferença em relação à referência") < 3 {
		t.Fatal("the difference has no name", text)
	}
	for _, word := range []string{"perda", "perdeu", "prejuízo", "economi", "desperd", "sobrepre", "pago a mais", "pagou a mais"} {
		if strings.Contains(text, word) {
			t.Errorf("the overview says %q", word)
		}
	}
}
