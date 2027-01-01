//go:build integration

package adapters_test

import (
	"testing"
	"time"

	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
)

func (x *detectionState) placeFueling(t *testing.T, fueling string, at time.Time) {
	t.Helper()
	plantRow(t, x.f, `UPDATE org_fuelings SET occurred_at=$3 WHERE org_id=$1 AND id=$2`, x.scope.OrgID().String(), fueling, at)
}

// insertTrip plants a completed trip from the given start reading to finish
// reading, touching the interval between the two instants.
func (x *detectionState) insertTrip(t *testing.T, assetFueling, finishFueling, finishReading string, started, finished time.Time) string {
	t.Helper()
	trip := onboardingID(t)
	org := x.scope.OrgID().String()
	plantRow(t, x.f, `INSERT INTO org_trips(org_id,id,operation_id,payload_digest,asset_id,driver_employee_id,author_membership_id,author_employee_id,enrollment_id,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,meter_id,segment_id,reading_id,reporting_day,reporting_zone,reporting_source,state,unit_id,cost_centre_id)
	 SELECT f.org_id,$2::uuid,gen_random_uuid(),f.payload_digest,f.asset_id,f.responsible_employee_id,f.author_membership_id,f.author_employee_id,f.enrollment_id,$3,0,f.entry_zone,f.device_offset_seconds,f.meter_id,f.segment_id,f.reading_id,current_date,'UTC','organization','COMPLETED',f.unit_id,f.cost_centre_id
	 FROM org_fuelings f WHERE f.org_id=$1 AND f.id=$4`, org, trip, started, assetFueling)
	plantRow(t, x.f, `INSERT INTO org_trip_finishes(org_id,trip_id,operation_id,payload_digest,author_membership_id,enrollment_id,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,meter_id,segment_id,reading_id,end_day)
	 SELECT f.org_id,$2::uuid,gen_random_uuid(),f.payload_digest,f.author_membership_id,f.enrollment_id,$3,0,f.entry_zone,f.device_offset_seconds,f.meter_id,f.segment_id,$4,current_date
	 FROM org_fuelings f WHERE f.org_id=$1 AND f.id=$5`, org, trip, finished, finishReading, finishFueling)
	return trip
}

// intermediateReading copies an existing reading with another id, value and
// instant so a trip can consume only part of a computed interval.
func (x *detectionState) intermediateReading(t *testing.T, sourceReading string, value int64, at time.Time) string {
	t.Helper()
	id := onboardingID(t)
	org := x.scope.OrgID().String()
	plantRow(t, x.f, `INSERT INTO org_meter_readings(org_id,id,meter_id,segment_id,value,occurred_at,occurred_submicro,received_at,entry_zone,device_offset_seconds,author_membership_id,capture_kind,enrollment_id,web_session_id,operation_id,request_hash,origin,method,state)
	 SELECT org_id,$2::uuid,meter_id,segment_id,$3,$4,0,clock_timestamp(),entry_zone,device_offset_seconds,author_membership_id,capture_kind,enrollment_id,web_session_id,gen_random_uuid(),repeat('a',64),'STANDALONE','TYPED','VALID'
	 FROM org_meter_readings WHERE org_id=$1 AND id=$5`, org, id, value, at, sourceReading)
	return id
}

func consumptionSpans(t *testing.T, x *detectionState, asset string) []map[string]any {
	t.Helper()
	view := x.post(t, "/intelligence/consumption/read", map[string]any{"asset_id": asset}, 200, "")
	consumption := view["consumption"].(map[string]any)
	raw := consumption["spans"].([]any)
	out := make([]map[string]any, len(raw))
	for i, v := range raw {
		out[i] = v.(map[string]any)
	}
	return out
}

// BR-FUEL-037 / SCR-FUEL-08 on real PostGIS: an interval divides its quantity
// and cost among the touching trip and the unassigned remainder with "alocado",
// never measured.
func TestConsumptionTripAllocationLargestRemainderOnPostGIS(t *testing.T) {
	x := detectionFixture(t)
	f1 := x.buy(t, "20000", "184200000")
	f2 := x.buy(t, "20001", "184300000")
	t1 := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Microsecond)
	t2 := t1.Add(time.Hour)
	x.placeFueling(t, f1, t1)
	x.placeFueling(t, f2, t2)
	spans := consumptionSpans(t, x, x.vehicle.AssetID)
	if len(spans) != 1 {
		t.Fatalf("spans before allocation: %v", spans)
	}
	span := spans[0]
	usage := int64(span["usage"].(float64))
	quantity := int64(span["quantity_milli"].(float64))
	cost := int64(span["cost_centavos"].(float64))
	if usage != 100000 {
		t.Fatal("unexpected interval usage", usage)
	}
	r1 := x.readingOf(t, f1)
	mid := x.intermediateReading(t, r1, 184260000, t1.Add(30*time.Minute))
	trip := x.insertTrip(t, f1, f2, mid, t1, t1.Add(45*time.Minute))
	spans = consumptionSpans(t, x, x.vehicle.AssetID)
	span = spans[0]
	allocations, _ := span["trip_allocations"].([]any)
	unassigned, _ := span["unassigned_allocation"].(map[string]any)
	if len(allocations) != 1 || unassigned == nil {
		t.Fatalf("allocation shape: %v", span)
	}
	part := allocations[0].(map[string]any)
	wantParts, wantRest, err := intel.AllocateIntervalToTrips(quantity, cost, usage, []intel.TripShareInput{{TripID: trip, DistanceM: 60000}})
	if err != nil {
		t.Fatal(err)
	}
	if part["trip_id"] != trip || part["label"] != "alocado" || part["status"] != "ALLOCATED" || part["usage"] != float64(60000) ||
		int64(part["quantity_milli"].(float64)) != wantParts[0].QuantityMilli || int64(part["cost_centavos"].(float64)) != wantParts[0].CostCentavos {
		t.Fatalf("trip allocation %v want %+v", part, wantParts[0])
	}
	if unassigned["trip_id"] != nil || unassigned["label"] != "alocado" || unassigned["status"] != "ALLOCATED" || unassigned["usage"] != float64(40000) ||
		int64(unassigned["quantity_milli"].(float64)) != wantRest.QuantityMilli || int64(unassigned["cost_centavos"].(float64)) != wantRest.CostCentavos {
		t.Fatalf("unassigned allocation %v want %+v", unassigned, wantRest)
	}
	for _, value := range []any{part["label"], part["status"], unassigned["label"], unassigned["status"]} {
		if value == "medido" || value == "MEDIDO" {
			t.Fatal("allocation used measured label")
		}
	}
}

// A trip touching an INSUFFICIENT_DATA interval shows that state and reason
// with zero figures.
func TestConsumptionTripAllocationInsufficientIntervalOnPostGIS(t *testing.T) {
	x := detectionFixture(t)
	f1 := x.buy(t, "20000", "184200000")
	f2 := x.buy(t, "20001", "184300000")
	f3 := x.buy(t, "20002", "184400000")
	t1 := time.Now().UTC().Add(-4 * time.Hour).Truncate(time.Microsecond)
	t2 := t1.Add(time.Hour)
	t3 := t2.Add(time.Hour)
	x.placeFueling(t, f1, t1)
	x.placeFueling(t, f2, t2)
	x.placeFueling(t, f3, t3)
	plantRow(t, x.f, `UPDATE org_meter_readings SET state='SUSPECT' WHERE org_id=$1 AND id=$2`, x.scope.OrgID().String(), x.readingOf(t, f2))
	spans := consumptionSpans(t, x, x.vehicle.AssetID)
	if len(spans) == 0 || spans[0]["reason"] != "READING_SUSPECT" {
		t.Fatalf("insufficient span missing: %v", spans)
	}
	r1 := x.readingOf(t, f1)
	mid := x.intermediateReading(t, r1, 184260000, t1.Add(30*time.Minute))
	trip := x.insertTrip(t, f1, f2, mid, t1, t1.Add(45*time.Minute))
	spans = consumptionSpans(t, x, x.vehicle.AssetID)
	var found map[string]any
	for _, span := range spans {
		if span["reason"] == "READING_SUSPECT" {
			found = span
			break
		}
	}
	if found == nil {
		t.Fatalf("insufficient span vanished: %v", spans)
	}
	allocations, _ := found["trip_allocations"].([]any)
	if len(allocations) != 1 {
		t.Fatalf("insufficient allocations: %v", found)
	}
	part := allocations[0].(map[string]any)
	if part["trip_id"] != trip || part["status"] != "INSUFFICIENT_DATA" || part["reason"] != "READING_SUSPECT" || part["label"] != "" ||
		part["usage"] != float64(0) || part["quantity_milli"] != float64(0) || part["cost_centavos"] != float64(0) {
		t.Fatalf("insufficient trip allocation: %v", part)
	}
}
