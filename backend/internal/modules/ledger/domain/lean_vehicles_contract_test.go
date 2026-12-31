package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Rules/VehiclesLedger.lean: which private charge is kept, and that it is kept
// exactly as the owner sent it.
func TestLeanVehiclesChargeRecord(t *testing.T) {
	type charge struct {
		Energy   *int64 `json:"energy_wh"`
		Total    *int64 `json:"total_centavos"`
		SocStart *int   `json:"soc_start"`
		SocEnd   *int   `json:"soc_end"`
		Odometer *int64 `json:"odometer_metres"`
		Fees     *int64 `json:"fees_centavos"`
		Tariff   string `json:"tariff_id"`
		Edition  string `json:"tariff_revision"`
	}
	const id = "00000000-0000-4000-8000-000000000001"
	leancontract.Replay(t, "vehicles/charge-record", func(c charge) *charge {
		kept, err := NormalizeCharge(Charge{
			ID: id, VehicleID: id, OccurredAt: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC), Timezone: "UTC",
			EnergyWh: c.Energy, TotalCentavos: c.Total, SocStart: c.SocStart, SocEnd: c.SocEnd,
			OdometerMetres: c.Odometer, FeesCentavos: c.Fees, TariffID: c.Tariff, TariffRevision: c.Edition,
		})
		if err != nil {
			return nil
		}
		return &charge{kept.EnergyWh, kept.TotalCentavos, kept.SocStart, kept.SocEnd, kept.OdometerMetres,
			kept.FeesCentavos, kept.TariffID, kept.TariffRevision}
	})
}
