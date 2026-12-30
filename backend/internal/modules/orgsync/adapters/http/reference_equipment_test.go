package http

import (
	"encoding/json"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
)

func TestReferenceEquipmentIsOptInAndUsesIndependentLegacyProjection(t *testing.T) {
	asset := &app.ReferenceAsset{Meters: []app.ReferenceMeter{{Latest: &app.ShiftReading{Value: 123, At: "2026-12-12T00:00:00Z"}}}, Tanks: []app.ReferenceTank{{Position: 1, Capacity: 60000}}}
	for _, opt := range []bool{false, true, false} {
		encoded, err := json.Marshal(equipmentProjection(asset, opt))
		if err != nil || strings.Contains(string(encoded), "latest") != opt || strings.Contains(string(encoded), "tanks") != opt {
			t.Fatalf("equipment opt-in %v", opt)
		}
	}
}
