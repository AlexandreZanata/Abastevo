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
