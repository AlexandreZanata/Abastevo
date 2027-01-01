package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractReportingDay(t *testing.T) {
	type in struct {
		Organization string
		Unit         *string
		At           int64
	}
	type out struct {
		Day          int64
		Zone, Source string
	}
	leancontract.Replay(t, "money/reporting-day", func(c in) out {
		got, err := AttributeReportingDay(time.Unix(c.At, 0), ReportingZones{Organization: c.Organization, Unit: c.Unit})
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		day, err := time.Parse(time.DateOnly, got.Day)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		return out{Day: day.Unix() / 86400, Zone: got.Zone, Source: got.Source}
	})
}
