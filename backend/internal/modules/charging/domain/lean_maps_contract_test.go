package charging

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Contract: contracts/lean/Abastevo/Rules/MapsReports.lean.
func TestLeanMapsChargerReport(t *testing.T) {
	type event struct {
		Event, Scope, Group string
		At                  int
	}
	type input struct {
		Event *event
		Place string
		Now   int
	}
	start := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	after := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	id := func(kind string) *string {
		value := "00000000-0000-4000-8000-000000000001"
		switch kind {
		case "ABSENT":
			return nil
		case "MALFORMED":
			value = "near-the-station"
		}
		return &value
	}
	leancontract.Replay(t, "maps/charger-report", func(in input) bool {
		var written *OperationalEvent
		if in.Event != nil {
			written = &OperationalEvent{Event: in.Event.Event, TargetScope: in.Event.Scope,
				ConnectionGroupID: id(in.Event.Group), ObservedAt: after(in.Event.At).Format(time.RFC3339)}
		}
		return ValidateOperationalEvent(written, id(in.Place), after(in.Now)) == nil
	})
}
