package apicontract

import (
	"maps"
	"testing"
)

func TestCompanyTrackerContractProtectsEquipmentAndReceipts(t *testing.T) {
	doc := loadSpec(t)
	const id = "7b0e2a54-0000-4000-8000-000000008301"
	create := map[string]any{
		"schema_version": 1.0, "operation_id": id, "asset_id": id, "provider": "synthetic-provider",
		"device_code": "T-01", "label": "Vehicle", "expected_seconds": 3.0,
	}
	request := doc.Components.Schemas["EnterpriseTrackerSaveRequest"].Value
	if err := request.VisitJSON(create); err != nil {
		t.Fatal(err)
	}
	for key, bad := range map[string]any{
		"key_hex": "secret", "credential_ref": id, "approval_id": id, "connection_id": id,
		"device_code": "bad code", "expected_seconds": 2.0, "provider": "other.example",
		"replace_connection_revision": 2.0, "revision": 1.0, "tracker_id": id,
	} {
		input := maps.Clone(create)
		input[key] = bad
		if request.VisitJSON(input) == nil {
			t.Fatal("unexpected tracker input accepted", key)
		}
	}
	create["tracker_id"], create["revision"], create["replace_connection_revision"] = id, 1.0, 2.0
	if err := request.VisitJSON(create); err != nil {
		t.Fatal(err)
	}

	response := doc.Components.Schemas["EnterpriseTracker"].Value
	row := map[string]any{
		"id": id, "revision": 1.0, "asset_id": id, "asset_label": "Vehicle", "provider": "synthetic-provider",
		"device_code": "T-01", "label": "Device", "expected_seconds": 3.0,
		"changed_at": "2026-01-01T00:00:00Z", "last_received_at": nil, "connection": nil,
	}
	if err := response.VisitJSON(row); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"lat_e7", "trip_id", "driver_id", "credential_ref", "approval_id"} {
		value := maps.Clone(row)
		value[field] = id
		if response.VisitJSON(value) == nil {
			t.Fatal("unexpected data in tracker receipt", field)
		}
	}
}
