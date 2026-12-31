package adapters

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/jackc/pgx/v5/pgtype"
)

// The model is in contracts/lean/Abastevo/Rules/ReportsFigures.lean: the
// windows of each vehicle, their sum and the cost over it.
func TestLeanReportsObservedUsage(t *testing.T) {
	type reading struct {
		Stay, Span      int
		Value, Occurred int64
	}
	type asset struct {
		Spans []struct {
			Open  int64
			Close *int64
		}
		Readings []reading
	}
	type in struct {
		Meter  meter.Kind
		ByUnit bool
		Cents  int64
		Assets []asset
	}
	type shown struct {
		Value  int64
		Reason string
	}
	type out struct {
		Windows, Excluded int
		Usage, Rate       shown
	}
	day := func(n int64) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(n)), Valid: true}
	}
	show := func(v app.KPIValueView) shown {
		if (v.Status == "COMPUTED") != (v.InsufficiencyReason == "") || (v.Status == "COMPUTED") != (v.DisplayValue != "") {
			t.Errorf("a figure and a reason at once, or none: %+v", v)
		}
		value, _ := strconv.ParseInt(v.DisplayValue, 10, 64)
		return shown{value, v.InsufficiencyReason}
	}
	leancontract.Replay(t, "reports/observed-usage", func(c in) out {
		var total usageTotal
		for a, one := range c.Assets {
			var rows []intelligence.ObservedMeterWindowsRow
			for s, span := range one.Spans {
				base := intelligence.ObservedMeterWindowsRow{AssetID: fmt.Sprint("asset", a), MeterKind: string(c.Meter),
					SegmentID: fmt.Sprint("segment", s), MeterID: fmt.Sprint("meter", s), SegmentKind: string(meter.SegmentInstallation),
					OpenedAt: day(int64(100 * s)), OpenValue: span.Open}
				if s < len(one.Spans)-1 {
					base.ClosedAt = day(int64(100 * (s + 1)))
				}
				if span.Close != nil {
					base.ClosingValue = pgtype.Int8{Int64: *span.Close, Valid: true}
				}
				empty := true
				for r, read := range one.Readings {
					if read.Span != s {
						continue
					}
					row := base
					row.ReadingID, row.Reading, row.OccurredAt, row.ReceivedAt = fmt.Sprint("reading", r), read.Value, day(read.Occurred), day(read.Occurred)
					row.UnitSince = day(int64(read.Stay))
					rows, empty = append(rows, row), false
				}
				if empty {
					rows = append(rows, base)
				}
			}
			if err := total.addAsset(rows, c.ByUnit); err != nil {
				t.Fatalf("%+v: %v", c, err)
			}
		}
		return out{total.windows, total.excluded, show(total.indicator(c.Meter)), show(total.rate(c.Meter, c.Cents))}
	})
}
