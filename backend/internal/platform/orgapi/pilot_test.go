package orgapi

import "testing"

func TestPilotSensitiveInputsAreDeniedBeforeDispatch(t *testing.T) {
	for _, body := range []string{`{"plate":"ABC"}`, `{"employee":{"work_email":"private"}}`, `{"invoice_document_id":"x"}`, `{"questions":[{"photo_on_not_ok":true}]}`, `{"WORK_PHONE":"x"}`, `{"serial_number":"x"}`, `{"latitude":0}`, `{"longitude":0}`, `{"licence_category":"D"}`, `{"licence_categories":["D"]}`, `{"licence_expiry_day":"2027-01-31"}`, `{"licence_enabled":true}`, `{"policy_number":"1"}`, `{"insurer_name":"x"}`, `{"is_cover_photo":true}`, `{"kind":"NATURAL_PERSON","identifier":"x"}`, `{"coordinate":{"lat":1}}`} {
		if PilotBodyOK([]byte(body)) {
			t.Errorf("unexpected access for %s", body)
		}
	}
	if !PilotBodyOK([]byte(`{"plate":"","serial_number":"","work_email":"","questions":[{"photo_on_not_ok":false}],"label":"work_phone"}`)) {
		t.Fatal("empty disabled fields blocked")
	}
	if !PilotBodyOK([]byte(`{"kind":"COMPANY","identifier":"x","registration_number":"E-7","reason":"NATURAL_PERSON"}`)) {
		t.Fatal("company facts and internal identifiers blocked")
	}
	if !excludedFromPilot("gps.track.read", "/org") || !excludedFromPilot("example", "/org/documents/uploads/create") || excludedFromPilot("org.settings.manage", "/org/organization/activate") {
		t.Fatal("pilot routes")
	}
	item := map[string]any{"name": "SYNTHETIC", "data_mode": "SYNTHETIC"}
	ProjectPilot(map[string]any{"items": []map[string]any{item}})
	if item["name"] != "SYNTHETIC" || item["data_mode"] != "PILOT" {
		t.Fatal("mode projection corrupted user data")
	}
}

func TestPilotDeniesEquipmentIdentifiersAndTrackerReceipts(t *testing.T) {
	if PilotBodyOK([]byte(`{"device_code":"T-001"}`)) || PilotBodyOK([]byte(`{"metadata":{"DEVICE_CODE":"T-001"}}`)) {
		t.Fatal("pilot accepted external device identity")
	}
	if !PilotBodyOK([]byte(`{"provider":"synthetic-provider","expected_seconds":3,"tracker_id":"internal","replace_connection_revision":1}`)) {
		t.Fatal("non-identifying internal control fields blocked")
	}
	for _, route := range []string{"list", "save"} {
		if !excludedFromPilot("integ.connection.manage", "/v1/orgs/test/integrations/trackers/"+route) {
			t.Fatal("pilot can access tracker registry", route)
		}
	}
	if excludedFromPilot("integ.connection.manage", "/v1/orgs/test/integrations/connections/list") {
		t.Fatal("registry restriction disabled unrelated connections")
	}
}

func TestPilotProtectsDriverActionsAndOperationalMetadata(t *testing.T) {
	for _, body := range []string{`{"truck":{}}`, `{"tyre":{}}`, `{"component_event":{}}`, `{"insurance_claim":{}}`, `{"comparison":{}}`, `{"qualification":{"category":"D"}}`, `{"courses":["TEST"]}`, `{"binding_token":"abc"}`, `{"alert_id":"x"}`, `{"waypoints":[{"delivery":{"reference":"x"}}]}`, `{"waypoints":[{"restriction":{"source":"x"}}]}`} {
		if PilotBodyOK([]byte(body)) {
			t.Fatal("pilot accepted sensitive operational data")
		}
	}
	for _, suffix := range []string{"integrations/trackers/quality", "tracking/alerts/cases/read", "tracking/alerts/cases/change",
		"advances/id/mine/read", "advances/id/mine/propose", "advances/id/decline", "fleet/assets/id/reservations/mine/list",
		"fleet/assets/id/reservations/mine/request", "fleet/assets/id/reservations/mine/cancel", "maintenance/requests/mine/create", "maintenance/requests/mine/status"} {
		if !excludedFromPilot("company.permission", "/v1/orgs/test/"+suffix) {
			t.Fatal("pilot can use restricted action", suffix)
		}
	}
	for _, suffix := range []string{"fleet/assets/coverage", "maintenance/requests/mine", "integrations/connections/list", "fleet/assets/list"} {
		if excludedFromPilot("company.permission", "/v1/orgs/test/"+suffix) {
			t.Fatal("ordinary route was hidden", suffix)
		}
	}
}
