package adapters

import (
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractTripStartHold(t *testing.T) {
	type in struct {
		Disposition app.Disposition
		Life        string
		DisposedAt  *int64
		At          int64
		Decision    fleet.HoldCode
		Active      bool
	}
	minute := func(n int64) time.Time {
		return time.Date(2026, 11, 14, 8, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Minute)
	}
	leancontract.Replay(t, "money/trip-start-hold", func(c in) string {
		facts := app.StartFacts{AssetState: c.Life}
		if c.DisposedAt != nil {
			at := minute(*c.DisposedAt)
			facts.DisposedAt = &at
		}
		if c.Active {
			facts.ActiveTripID = "trip"
		}
		return startHold(c.Disposition, facts, fleet.StartDecision{Admitted: c.Decision == "", Code: c.Decision},
			app.StartInput{Event: app.Event{Declared: orgtimeDeclaration(minute(c.At))}})
	})
}
