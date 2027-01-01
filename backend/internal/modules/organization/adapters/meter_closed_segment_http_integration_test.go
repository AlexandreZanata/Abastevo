//go:build integration

package adapters_test

import (
	"testing"
	"time"

	fleetpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/adapters"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// resetMeter is one odometer that was reset on the fifth day and replaced on
// the ninth, with the readings that waited in both of its periods.
type resetMeter struct {
	payableState
	t            *testing.T
	asset, meter string
	opening      time.Time
	session      string
}

func (x resetMeter) at(d float64) string {
	return x.opening.Add(time.Duration(d * 24 * float64(time.Hour))).Format(time.RFC3339Nano)
}

func (x resetMeter) path(tail string) string {
	return "/fleet/assets/" + x.asset + "/meters/" + x.meter + tail
}

// seed stores one field reading in the open segment as the intake classified
// it, through the guards of the database.
func (x resetMeter) seed(value int64, day float64, state, flags string) string {
	x.t.Helper()
	id, op := onboardingID(x.t), onboardingID(x.t)
	if err := database.WithOrgTx(x.t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
		if _, err := tx.Exec(x.t.Context(), `INSERT INTO org_meter_readings(org_id,id,meter_id,segment_id,value,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,author_membership_id,capture_kind,web_session_id,operation_id,request_hash,origin,method,state)
SELECT $1,$2,$3,s.id,$4,$5::timestamptz,0,'America/Cuiaba',-14400,$6,'WEB_SESSION',$7,$8,repeat('a',64),'FUELING','TYPED',$9 FROM org_meter_segments s WHERE s.org_id=$1 AND s.meter_id=$3 AND s.closed_at IS NULL`,
			x.org, id, x.meter, value, x.at(day), x.owner.member, x.session, op, state); err != nil {
			return err
		}
		_, err := tx.Exec(x.t.Context(), `INSERT INTO org_meter_reading_states(org_id,meter_id,reading_id,revision,state,flags,cause,operation_id) VALUES($1,$2,$3,1,$4,COALESCE(string_to_array(NULLIF($5,''),'+'),'{}'),'INTAKE',$6)`, x.org, x.meter, id, state, flags, op)
		return err
	}); err != nil {
		x.t.Fatal(err)
	}
	return id
}

func (x resetMeter) decide(reading, decision string, revision int, fields map[string]any, status int, code string) map[string]any {
	x.t.Helper()
	body := advanceCommand(x.t, revision, map[string]any{"decision": decision, "reason": "Synthetic check of the closed period"})
	if decision == "SUPERSEDE" {
		body["kind"] = "ODOMETER"
	}
	for k, v := range fields {
		body[k] = v
	}
	return x.ask(x.t, x.owner, x.path("/readings/"+reading+"/decide"), body, status, code)
}

// page reads one list whole and checks it against the published contract.
func (x resetMeter) page(tail string, body map[string]any) (map[string]any, []map[string]any) {
	x.t.Helper()
	got := x.ask(x.t, x.owner, x.path(tail), body, 200, "")
	if err := x.schemas["EnterpriseMeterHistoryPage"].Value.VisitJSON(got); err != nil {
		x.t.Fatal(tail, "violates its contract", err, got)
	}
	var items []map[string]any
	for _, raw := range got["items"].([]any) {
		items = append(items, raw.(map[string]any))
	}
	return got, items
}

func (x resetMeter) waiting() []string {
	x.t.Helper()
	ids := []string{}
	_, items := x.page("/readings/suspect/list", map[string]any{})
	for _, item := range items {
		ids = append(ids, item["id"].(string))
	}
	return ids
}

func resetMeterFixture(t *testing.T) resetMeter {
	t.Helper()
	x := resetMeter{payableState: payableHTTP(t), t: t, opening: time.Now().UTC().Truncate(time.Second).Add(-12 * 24 * time.Hour)}
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM company_web_sessions WHERE account_id=$1 ORDER BY created_at DESC LIMIT 1`, x.owner.account).Scan(&x.session); err != nil {
		t.Fatal(err)
	}
	unit := x.value(t, `SELECT id::text FROM org_units WHERE org_id=$1 ORDER BY created_at LIMIT 1`)
	x.asset = x.ask(t, x.owner, "/fleet/assets/create", advanceCommand(t, 0, map[string]any{"kind": "IMPLEMENT", "name": "Synthetic reset implement", "plate": "RST1A23", "usage_basis": "DISTANCE",
		"category": map[string]any{"new_label": "Synthetic reset category"}, "unit_id": unit}), 201, "")["asset_id"].(string)
	x.meter = x.ask(t, x.owner, "/fleet/assets/"+x.asset+"/meters/install", advanceCommand(t, 1, map[string]any{"opening_reading_id": onboardingID(t), "kind": "ODOMETER", "label": "Synthetic reset odometer",
		"opening_value": "100000000", "method": "TYPED", "occurred_at": x.at(0), "entry_zone": "America/Cuiaba", "device_offset_seconds": -14400}), 201, "")["meter_id"].(string)
	x.ask(t, x.owner, "/fleet/assets/"+x.asset+"/activate", advanceCommand(t, 2, nil), 200, "")
	return x
}

func (x resetMeter) change(revision int, day float64, fields map[string]any) map[string]any {
	x.t.Helper()
	body := advanceCommand(x.t, revision, map[string]any{"kind": "ODOMETER", "occurred_at": x.at(day), "entry_zone": "America/Cuiaba", "device_offset_seconds": -14400})
	for k, v := range fields {
		body[k] = v
	}
	return x.ask(x.t, x.owner, x.path("/change"), body, 200, "")
}

func (x resetMeter) usage(from, to float64) (int64, string) {
	x.t.Helper()
	store := &fleetpg.MeterStore{Pool: x.f.Runtime}
	day := func(d float64) time.Time { return x.opening.Add(time.Duration(d * 24 * float64(time.Hour))) }
	got, err := store.UsageBetween(x.t.Context(), x.scope, x.asset, meter.Odometer, day(from), day(to))
	if err != nil {
		x.t.Fatal("the usage of the meter became unavailable", err)
	}
	return got.Usage, string(got.Reason)
}

func same(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// BR-METER-011 and BR-METER-026: a reset or a replacement closes a period of
// the meter. Its history keeps every reading, and a suspect reading of the
// closed period is still listed until somebody confirms, corrects or voids it.
func TestClosedSegmentKeepsItsHistoryAndItsSuspectReadings(t *testing.T) {
	x := resetMeterFixture(t)
	first := x.seed(100_400_000, 1, "VALID", "")
	typo := x.seed(300_000_000, 2, "SUSPECT", "IMPLAUSIBLE_RATE")
	low := x.seed(90_000_000, 2.5, "SUSPECT", "READING_BELOW_PREVIOUS")
	last := x.seed(100_900_000, 3, "VALID", "")
	over := x.seed(101_500_000, 4, "SUSPECT", "IMPLAUSIBLE_RATE")
	reset := x.change(1, 5, map[string]any{"change": "RESET", "before_value": "101000000", "after_value": "0"})
	after := x.seed(500_000, 6, "VALID", "")
	early := x.seed(500_800, 7, "SUSPECT", "FUTURE_INSTANT")

	page, items := x.page("/readings/list", map[string]any{})
	ids := []string{}
	for _, item := range items {
		ids = append(ids, item["id"].(string))
	}
	if len(ids) != 9 || !same(ids[1:6], first, typo, low, last, over) || ids[6] != reset["opening_reading_id"] || !same(ids[7:], after, early) {
		t.Fatal("the history does not show every reading of both periods", ids)
	}
	if page["meter"] != nil {
		t.Fatal("a meter in service is read from its own route", page["meter"])
	}
	old, current := items[5]["segment"].(map[string]any), items[7]["segment"].(map[string]any)
	if old["id"] != reset["closed_segment_id"] || old["closing_value"] != "101000000" || old["closed_at"] != reset["at"] || old["change"] != "RESET" ||
		current["id"] != reset["opened_segment_id"] || current["closed_at"] != nil || current["closing_value"] != nil || current["change"] != nil {
		t.Fatal("the period of a reading", old, current)
	}
	// A neighbour of another period says nothing about a reading.
	if items[5]["previous_valid"].(map[string]any)["id"] != last || items[5]["next_valid"] != nil || items[7]["previous_valid"].(map[string]any)["id"] != reset["opening_reading_id"] {
		t.Fatal("neighbours across the reset", items[5], items[7])
	}
	// The cursor crosses the reset.
	crossed, cursor := []string{}, ""
	for range 5 {
		body := map[string]any{"limit": 4}
		if cursor != "" {
			body["cursor"] = cursor
		}
		got, part := x.page("/readings/list", body)
		for _, item := range part {
			crossed = append(crossed, item["id"].(string))
		}
		if cursor = got["next_cursor"].(string); cursor == "" {
			break
		}
	}
	if !same(crossed, ids...) {
		t.Fatal("pages across the reset", crossed, ids)
	}
	if got := x.waiting(); !same(got, typo, low, over, early) {
		t.Fatal("suspect readings of the closed period", got)
	}

	// The value recorded before the reset bounds its period.
	x.decide(over, "CONFIRM", 1, nil, 422, "VALIDATION_FAILED")
	x.decide(typo, "CONFIRM", 1, nil, 422, "VALIDATION_FAILED")
	x.decide(over, "CONFIRM_ROLLOVER", 1, nil, 422, "VALIDATION_FAILED")
	corrected := x.decide(over, "SUPERSEDE", 1, map[string]any{"value": "101200000"}, 200, "")["replacement"].(map[string]any)
	if corrected["state"] != "SUSPECT" || !same(texts(corrected["flags"]), "READING_ABOVE_NEXT") {
		t.Fatal("a value above the one read before the reset", corrected)
	}
	x.decide(corrected["reading_id"].(string), "VOID", 1, nil, 200, "")
	// A correction stays in the period of the reading it corrects.
	x.decide(typo, "SUPERSEDE", 2, map[string]any{"value": "100600000", "occurred_at": x.at(6), "entry_zone": "UTC", "device_offset_seconds": 0}, 422, "VALIDATION_FAILED")
	fixed := x.decide(typo, "SUPERSEDE", 2, map[string]any{"value": "100600000"}, 200, "")
	if fixed["replacement"].(map[string]any)["state"] != "VALID" {
		t.Fatal("the corrected reading of the closed period", fixed)
	}
	x.decide(typo, "VOID", 3, nil, 409, "READING_ALREADY_SUPERSEDED")
	x.decide(low, "VOID", 2, nil, 200, "")
	// What was valid when the period closed stays as the closing counted it.
	x.decide(first, "VOID", 1, nil, 404, "NOT_FOUND")
	if got := x.waiting(); !same(got, early) {
		t.Fatal("decided readings left the list", got)
	}
	if used, reason := x.usage(0, 6); used != 1_500_000 || reason != "" {
		t.Fatal("the usage across the reset", used, reason)
	}

	replaced := x.change(2, 8, map[string]any{"change": "REPLACE", "final_value": "501000", "label": "Synthetic second odometer", "opening_value": "0"})
	listed := x.ask(t, x.owner, "/fleet/assets/"+x.asset+"/meters/list", map[string]any{}, 200, "")["items"].([]any)
	removed := map[string]any{}
	for _, raw := range listed {
		if item := raw.(map[string]any); item["id"] == x.meter {
			removed = item
		}
	}
	if len(listed) != 2 || removed["removed_at"] == nil || removed["latest"].(map[string]any)["value"] != "501000" {
		t.Fatal("a vehicle keeps the meter it had", listed)
	}
	x.ask(t, x.owner, x.path("/latest"), map[string]any{}, 404, "NOT_FOUND")
	page, items = x.page("/readings/list", map[string]any{})
	shown, ok := page["meter"].(map[string]any)
	if !ok || shown["id"] != x.meter || shown["removed_at"] == nil || len(items) != 12 || items[11]["id"] != replaced["closing_reading_id"] || items[11]["origin"] != "METER_REMOVAL" {
		t.Fatal("the history of a removed meter", page)
	}
	if got := x.waiting(); !same(got, early) {
		t.Fatal("the suspect reading of a removed meter", got)
	}
	if got := x.decide(early, "CONFIRM", 1, nil, 200, ""); got["reading"].(map[string]any)["state"] != "VALID" {
		t.Fatal("a reading of a removed meter is confirmed", got)
	}
	if used, reason := x.usage(0, 8); used != 1_501_000 || reason != "" {
		t.Fatal("the usage of both periods", used, reason)
	}
}

func texts(raw any) []string {
	out := []string{}
	for _, v := range raw.([]any) {
		out = append(out, v.(string))
	}
	return out
}
