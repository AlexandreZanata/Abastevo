package adapters

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/cloudsync/domain"
)

const (
	leanVehicle  = "11111111-1111-4111-8111-111111111111"
	leanDistance = `{"id":"` + leanVehicle + `","origin":"android","vehicle_id":"22222222-2222-4222-8222-222222222222",` +
		`"segment":"segment-a","basis":"ODOMETER","from":"2026-10-26T12:00:00Z","to":"2026-10-26T13:00:00Z",` +
		`"timezone":"America/Cuiaba","metres":500000,"complete":true,"has_gap":false,"quality":"MEASURED",` +
		`"start_odometer_metres":10000000,"end_odometer_metres":10500000}`
)

// Only the fields of the list travel: a car, or a distance, that brings a secret, a photo or a place is refused whole.
func TestLeanVehiclesOnlyListedFieldsTravel(t *testing.T) {
	for dataset, good := range map[string]string{
		"vehicles": `{"id":"` + leanVehicle + `","display_name":"Car","capacity_milli":50000,` +
			`"fuel_product":"GASOLINE_REGULAR","unit":"L","price_source":"CHEAPEST_STATION",` +
			`"price_drop_alert_enabled":false,"sort_order":0,"archived":false}`,
		"driver_distance": leanDistance,
	} {
		if _, err := NormalizePayload(dataset, leanVehicle, []byte(good)); err != nil {
			t.Fatalf("%s: %v", dataset, err)
		}
		for _, field := range []string{
			`"access_token":"synthetic"`, `"private_key":"synthetic"`, `"photo":"synthetic"`, `"plate":"synthetic"`,
			`"latitude":1`, `"points":[[1,1]]`, `"route":"synthetic"`, `"unknown":1`,
		} {
			raw := strings.TrimSuffix(good, "}") + "," + field + "}"
			if _, err := NormalizePayload(dataset, leanVehicle, []byte(raw)); err == nil {
				t.Errorf("%s with %s was accepted", dataset, field)
			}
		}
	}
}

// What an older record had in a field of the list never comes back when the new record leaves it out.
func TestLeanVehiclesADroppedFieldStaysDropped(t *testing.T) {
	stored := `{"id":"` + leanVehicle + `","display_name":"Old","specific_station_cnpj":"00000000000191","future_field":7}`
	next := `{"id":"` + leanVehicle + `","display_name":"New"}`
	raw, err := domain.PreserveUnknownVehicleFields([]byte(stored), []byte(next))
	var got map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &got) != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || string(got["display_name"]) != `"New"` || string(got["future_field"]) != "7" {
		t.Fatalf("got %s", raw)
	}
}
