package adapters

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/jackc/pgx/v5"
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

// leanPeriods answers the query of the availability with given periods.
type leanPeriods struct {
	intelligence.DBTX
	pgx.Rows
	rows []intelligence.AvailabilityPeriodsRow
	next int
}

func (p *leanPeriods) Query(context.Context, string, ...any) (pgx.Rows, error) { return p, nil }
func (p *leanPeriods) Close()                                                  {}
func (p *leanPeriods) Err() error                                              { return nil }
func (p *leanPeriods) Next() bool                                              { p.next++; return p.next <= len(p.rows) }
func (p *leanPeriods) Scan(to ...any) error {
	r := p.rows[p.next-1]
	*to[0].(*string), *to[1].(*bool) = r.AssetID, r.Service
	for i, at := range []pgtype.Timestamptz{r.StartsAt, r.EndsAt, r.Since, r.Until} {
		*to[i+2].(*pgtype.Timestamptz) = at
	}
	return nil
}

// The periods of each vehicle, their sum and what a company without history
// reads. That the query brings the right periods needs a database.
func TestLeanReportsFleetAvailability(t *testing.T) {
	type in struct {
		From, To int64
		Vehicles []struct{ Service, Stops [][2]int64 }
	}
	type out struct{ Shown, Reason string }
	at := func(second int64) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: time.Unix(1_780_000_000+second, 0).UTC(), Valid: true}
	}
	leancontract.Replay(t, "reports/fleet-availability", func(c in) out {
		periods := &leanPeriods{}
		for v, one := range c.Vehicles {
			for i, windows := range [][][2]int64{one.Service, one.Stops} {
				for _, w := range windows {
					periods.rows = append(periods.rows, intelligence.AvailabilityPeriodsRow{AssetID: fmt.Sprint("asset", v), Service: i == 0,
						StartsAt: at(w[0]), EndsAt: at(w[1]), Since: at(c.From), Until: at(c.To)})
				}
			}
		}
		got, _, err := fleetAvailability(t.Context(), intelligence.New(periods), "org")
		if err != nil || (got.Status == "COMPUTED") != (got.Reason == "") {
			t.Fatalf("%+v: %+v %v", c, got, err)
		}
		return out{got.Percent1DP, string(got.Reason)}
	})
}

// The state of an expiry on a day (contracts/lean/Abastevo/Rules/Emp5Maintenance.lean).
func TestLeanEmp5ExpiryState(t *testing.T) {
	type in struct {
		Stored  string
		Renewed bool
		Lead    int32
		Left    int
	}
	today := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	leancontract.Replay(t, "emp5/expiry-state", func(c in) string {
		got, err := expiryState(intelligence.VisibleComplianceRow{State: c.Stored, Renewed: c.Renewed, LeadDays: c.Lead,
			Today: today.Format(time.DateOnly), ExpiryDay: today.AddDate(0, 0, c.Left).Format(time.DateOnly)})
		if err != nil {
			t.Fatal(err)
		}
		return got
	})
}
