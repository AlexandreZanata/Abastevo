//go:build integration

package adapters_test

import (
	"bytes"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	fleetapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
)

type usagePanel struct {
	read           func(map[string]any) map[string]map[string]any
	approve        func(string)
	approveExpense func(string)
}

func meterUsagePanel(t *testing.T, fx deviceFixtureState) usagePanel {
	t.Helper()
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{62}, 32), Pool: fx.f.Runtime, Accounts: &accounts}); err != nil {
		t.Fatal(err)
	}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	base := "/v1/orgs/" + fx.scope.OrgID().String()
	approve := func(path string) {
		t.Helper()
		for i, decision := range []string{"OPEN", "APPROVE"} {
			matrixCall(t, fx, router, owner, base+path+"/review/decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": i + 1, "reason": "", "decision": decision}, 200, "", "", nil)
		}
	}
	return usagePanel{
		read: func(query map[string]any) map[string]map[string]any {
			t.Helper()
			data := matrixCall(t, fx, router, owner, base+"/intelligence/kpis/overview", query, 200, "", "", nil)["overview"].(map[string]any)
			result := map[string]map[string]any{}
			for _, entry := range data["values"].([]any) {
				item := entry.(map[string]any)
				result[item["indicator_id"].(string)] = item
			}
			return result
		},
		approve:        func(id string) { approve("/fuelings/" + id) },
		approveExpense: func(id string) { approve("/expenses/" + id) },
	}
}

// BR-METER-007, BR-KPI-005. Use observed usage across discontinuities,
// including a replacement where the old final reading could not be taken.
func TestKPITracksMeterReplacementsAndGaps(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	base := time.Now().UTC().Truncate(24 * time.Hour).Add(-12*24*time.Hour + 12*time.Hour)
	fx, store, installed := segmentFixture(t, 183_000_000, base, nil)
	panel := meterUsagePanel(t, fx.deviceFixtureState)
	query := map[string]any{"dimension": "ASSET", "dimension_id": installed.AssetID}
	if k := panel.read(query)["IND-017"]; k["status"] != "INSUFFICIENT_DATA" || k["display_value"] != nil {
		t.Fatal("one anchor is not measured usage", k)
	}
	validationRecord(t, fx, store, installed, base.Add(120*time.Hour), 184_190_000, readingStateRow{state: "VALID"})
	changed, _, err := change(t, fx, store, replaceInput(t, installed, 1, base.Add(168*time.Hour), int64p(184_532_000), 0, nil))
	if err != nil {
		t.Fatal(err)
	}
	next := fleetapp.MeterInstallResult{AssetID: installed.AssetID, MeterID: changed.NewMeterID, SegmentID: changed.OpenedSegmentID}
	validationRecord(t, fx, store, next, base.Add(192*time.Hour), 412_000, readingStateRow{state: "VALID"})
	if k := panel.read(query)["IND-017"]; k["status"] != "COMPUTED" || k["display_value"] != "1944000" || k["unit"] != "m" {
		t.Fatal("meter replacement was treated as a continuous display", k)
	}
	query["period_start"] = base.Add(168 * time.Hour).Format(time.DateOnly)
	if k := panel.read(query)["IND-017"]; k["display_value"] != "412000" {
		t.Fatal("outside the observed window", k)
	}
	gap, _, err := change(t, fx, store, replaceInput(t, next, 1, base.Add(216*time.Hour), nil, 0, nil))
	if err != nil {
		t.Fatal(err)
	}
	after := fleetapp.MeterInstallResult{AssetID: next.AssetID, MeterID: gap.NewMeterID, SegmentID: gap.OpenedSegmentID}
	validationRecord(t, fx, store, after, base.Add(240*time.Hour), 100_000, readingStateRow{state: "VALID"})
	if k := panel.read(query)["IND-017"]; k["status"] != "INSUFFICIENT_DATA" || k["insufficiency_reason"] != "METER_GAP" || k["display_value"] != nil {
		t.Fatal("invented usage across a missing closing value", k)
	}
	if k := panel.read(query)["IND-009"]; k["insufficiency_reason"] != "METER_GAP" || k["display_value"] != nil {
		t.Fatal("cost rate based on a missing closing value", k)
	}
	query["period_start"] = base.Add(216 * time.Hour).Format(time.DateOnly)
	if k := panel.read(query)["IND-017"]; k["display_value"] != "100000" {
		t.Fatal("an older gap masked a new observation window", k)
	}
}

func TestKPIKeepsHoursSeparateByUnitAndApproval(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := fuelingFixture(t)
	panel := meterUsagePanel(t, x.deviceFixtureState)
	in := meterInstallInput(t, x.vehicle.AssetID, x.declaredNow(t))
	in.ExpectedAssetRevision = x.vehicleAt
	in.Kind = meter.HourMeter
	var err error
	in.Value, err = meter.NewValue(meter.HourMeter, 3600, nil)
	if err != nil {
		t.Fatal(err)
	}
	installed, _, err := meterInstall(t, x.legalFixtureState, x.meters, meterInstallCommand(t, in))
	if err != nil {
		t.Fatal(err)
	}
	purchase := func(quantity, paid, reading string) string {
		t.Helper()
		op := x.op(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) {
			p["quantity"], p["paid_total"] = quantity, paid
			r := p["reading"].(map[string]any)
			r["meter_id"], r["segment_id"], r["kind"], r["value"] = installed.MeterID, installed.SegmentID, "HOUR_METER", reading
		})
		ack, err := x.process(t, x.syncFixtureState, op)
		x.accepted(t, op, ack, err, 0, 1)
		return op.Snapshot().Entity.ID
	}
	opening := purchase("80000", "51920", "7200")
	panel.approve(opening)
	closing := purchase("20000", "12980", "14400")
	query := map[string]any{"dimension": "UNIT", "dimension_id": x.unit, "include_pending": true}
	if k := panel.read(query)["IND-005"]; k["status"] != "INSUFFICIENT_DATA" || k["display_value"] != nil {
		t.Fatal("pending closing fuel counted", k)
	}
	panel.approve(closing)
	values := panel.read(query)
	for id, want := range map[string][2]string{"IND-010": {"17307", "centavos/h"}, "IND-005": {"10.00", "L/h"}, "IND-007": {"6490", "centavos/h"}, "IND-018": {"10800", "s"}} {
		if k := values[id]; k["status"] != "COMPUTED" || k["display_value"] != want[0] || k["unit"] != want[1] {
			t.Fatal("hour basis", id, k)
		}
	}
	if values["IND-003"]["display_value"] != nil || values["IND-017"]["display_value"] != nil {
		t.Fatal("hour basis leaked into distance")
	}
	other := allocationUnit(t, x.legalFixtureState, "HOUR2")
	query["dimension_id"] = other
	otherValues := panel.read(query)
	for _, id := range []string{"IND-005", "IND-007", "IND-009", "IND-010", "IND-017", "IND-018"} {
		if k := otherValues[id]; k["status"] != "INSUFFICIENT_DATA" || k["display_value"] != nil {
			t.Fatal("organization total shown for unrelated unit", id, k)
		}
	}
}

// The approved toll one nanosecond before the last observation counts.
// The expense exactly at that instant and the closing fill belong only to
// the broader operating total. Signed submissions preserve submicroseconds.
func TestMatchedOperatingCostKeepsOnlyApprovedInsideObservedWindow(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := expenseFixture(t)
	panel := meterUsagePanel(t, x.deviceFixtureState)
	opening := x.declaredNow(t)
	closing := x.declaredNow(t)
	fill := func(at time.Time, reading string) {
		t.Helper()
		op := x.op(t, x.syncFixtureState, at, func(_, p map[string]any) {
			p["reading"].(map[string]any)["value"] = reading
			if at.Equal(closing) {
				p["quantity"], p["paid_total"] = "30000", "19470"
			}
		})
		ack, err := x.process(t, x.syncFixtureState, op)
		x.accepted(t, op, ack, err, 0, 1)
		panel.approve(op.Snapshot().Entity.ID)
	}
	fill(opening, "184190000")
	fill(closing, "184490000")
	toll := func(at time.Time, approve bool) {
		t.Helper()
		op := x.directOp(t, x.syncFixtureState, at, nil)
		ack, err := x.processDirect(t, x.syncFixtureState, op)
		x.directAccepted(t, op, ack, err)
		if approve {
			panel.approveExpense(op.Snapshot().Entity.ID)
		}
	}
	toll(opening.Add(-time.Nanosecond), true)
	toll(closing.Add(-time.Nanosecond), true)
	toll(closing, true)
	toll(opening, false)
	query := map[string]any{"dimension": "UNIT", "dimension_id": x.unit, "include_pending": true}
	values := panel.read(query)
	if k := values["IND-008"]; k["display_value"] != "121820" || k["pending_centavos"] != "1250" {
		t.Fatal("whole period cost", k)
	}
	if k := values["IND-009"]; k["status"] != "COMPUTED" || k["display_value"] != "329" || k["unit"] != "centavos/km" || k["numerator"] != float64(98600) || k["denominator"] != float64(300000) {
		t.Fatal("unmatched numerator or denominator", k)
	}
	if k := values["IND-010"]; k["insufficiency_reason"] != "NO_HOUR_BASIS" || k["display_value"] != nil {
		t.Fatal("distance was charged to hours", k)
	}
}
