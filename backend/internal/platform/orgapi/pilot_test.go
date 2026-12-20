package orgapi

import "testing"

func TestPilotSensitiveInputsAreDeniedBeforeDispatch(t *testing.T) {
	for _, body := range []string{`{"plate":"ABC"}`, `{"employee":{"work_email":"private"}}`, `{"invoice_document_id":"x"}`, `{"questions":[{"photo_on_not_ok":true}]}`, `{"WORK_PHONE":"x"}`, `{"serial_number":"x"}`, `{"latitude":0}`, `{"longitude":0}`, `{"coordinate":{"lat":1}}`} {
		if PilotBodyOK([]byte(body)) {
			t.Errorf("unexpected access for %s", body)
		}
	}
	if !PilotBodyOK([]byte(`{"plate":"","serial_number":"","work_email":"","questions":[{"photo_on_not_ok":false}],"label":"work_phone"}`)) {
		t.Fatal("empty disabled fields blocked")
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
