package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Rules/VehiclesPhoto.lean: which reasons exist and how long an account waits.
func TestLeanVehiclesPhotoReport(t *testing.T) {
	type in struct {
		Reason string
		Recent int
		Age    int64
	}
	type out struct {
		Known bool
		Wait  int
	}
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	leancontract.Replay(t, "vehicles/photo-report", func(c in) out {
		oldest := now.Add(-time.Duration(c.Age) * time.Millisecond)
		return out{ValidReportReason(c.Reason), ReportRetryAfter(c.Recent, oldest, now)}
	})
}
