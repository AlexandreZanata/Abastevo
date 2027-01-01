package adapters

import (
	"context"
	"math"
	"slices"
	"strconv"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
)

// Each range comes from a different assignment or asset. At any instant
// at most one range per asset and meter kind can contain an expense.
type costRange struct {
	Asset   string    `json:"asset"`
	Start   time.Time `json:"first_at"`
	StartNS int       `json:"first_ns"`
	End     time.Time `json:"last_at"`
	EndNS   int       `json:"last_ns"`
}

type observedUsage struct{ distance, hours usageTotal }

type usageTotal struct {
	ranges            []costRange
	value             int64
	windows, excluded int
	gap               bool
	// missed are the vehicles with a window without usage, true for a
	// replacement without the last reading.
	missed map[string]bool
}

// covers says whether a vehicle has a usage that the ratio adds up.
func (u usageTotal) covers(asset string) bool {
	return slices.ContainsFunc(u.ranges, func(r costRange) bool { return r.Asset == asset })
}

// missing says why a vehicle has no usage: a replacement without the last
// reading, or no two readings at all.
func (u usageTotal) missing(asset string, without intel.InsufficiencyReason) string {
	if u.missed[asset] {
		return string(meter.MeterGap)
	}
	return string(without)
}

func (u *usageTotal) miss(asset string, gap bool) {
	if u.missed == nil {
		u.missed = map[string]bool{}
	}
	u.excluded++
	u.gap, u.missed[asset] = u.gap || gap, u.missed[asset] || gap
}

func (u usageTotal) indicator(kind meter.Kind) app.KPIValueView {
	v := app.KPIValueView{IndicatorID: "IND-017", NamePT: "Distância percorrida", Unit: "m", Status: "INSUFFICIENT_DATA",
		InsufficiencyReason: string(intel.ReasonNoDistanceBasis), ExcludedCount: u.excluded, ApprovedCount: u.windows, MethodVersion: intel.KPIVersion}
	if kind == meter.HourMeter {
		v.IndicatorID, v.NamePT, v.Unit, v.InsufficiencyReason = "IND-018", "Horas operadas", "s", string(intel.ReasonNoHourBasis)
	}
	if u.gap {
		v.InsufficiencyReason = string(meter.MeterGap)
	}
	if u.windows > 0 {
		v.Status, v.InsufficiencyReason = "COMPUTED", ""
		v.Numerator, v.Denominator = u.value, 1
		v.DisplayValue = strconv.FormatInt(u.value, 10)
	}
	return v
}

func (u usageTotal) rate(kind meter.Kind, cents int64) app.KPIValueView {
	v := u.indicator(kind)
	hours := kind == meter.HourMeter
	v.IndicatorID, v.NamePT, v.Unit = "IND-009", "Custo operacional por km", "centavos/km"
	if hours {
		v.IndicatorID, v.NamePT, v.Unit = "IND-010", "Custo operacional por hora", "centavos/h"
	}
	if u.windows == 0 {
		return v
	}
	text, reason := intel.OperatingRate(cents, u.value, hours)
	if reason != "" {
		v.Status, v.InsufficiencyReason, v.DisplayValue = "INSUFFICIENT_DATA", string(reason), ""
		v.Numerator, v.Denominator = 0, 0
		return v
	}
	v.DisplayValue, v.Numerator, v.Denominator = text, cents, u.value
	v.SampleSmall = u.windows < 3
	return v
}

type observedWindow struct{ first, last time.Time }

// addAsset receives one asset and one meter kind in installation order.
// Use the fleet domain's segment rules for resets, rollovers and changes
// of device. A unit that lost and later regained the same asset has two
// independent windows, even if it is the current assignment again.
func (u *usageTotal) addAsset(rows []intelligence.ObservedMeterWindowsRow, byUnit bool) error {
	var spans []meter.Span
	var anchors []meter.Anchor
	windows := map[time.Time]observedWindow{}
	for _, r := range rows {
		if len(spans) == 0 || spans[len(spans)-1].ID != r.SegmentID {
			span := meter.Span{ID: r.SegmentID, Meter: r.MeterID, Reason: meter.SegmentReason(r.SegmentKind),
				OpenedAt: r.OpenedAt.Time.UTC().Add(time.Duration(r.OpenedSubmicro)), Open: r.OpenValue, Closed: r.ClosedAt.Valid}
			if span.Closed {
				span.ClosedAt = r.ClosedAt.Time.UTC().Add(time.Duration(r.ClosedSubmicro))
				if r.ClosingValue.Valid {
					closeValue := r.ClosingValue.Int64
					span.Close = &closeValue
				}
			}
			spans = append(spans, span)
		}
		if r.ReadingID == "" {
			continue
		}
		at := r.OccurredAt.Time.UTC().Add(time.Duration(r.OccurredSubmicro))
		anchors = append(anchors, meter.Anchor{ID: r.ReadingID, Segment: r.SegmentID, Value: r.Reading, OccurredAt: at, ReceivedAt: r.ReceivedAt.Time.UTC()})
		var period time.Time
		if byUnit {
			if !r.UnitSince.Valid {
				return app.ErrUnavailable
			}
			period = r.UnitSince.Time.UTC()
		}
		observed := windows[period]
		if observed.first.IsZero() || at.Before(observed.first) {
			observed.first = at
		}
		if at.After(observed.last) {
			observed.last = at
		}
		windows[period] = observed
	}
	if len(anchors) == 0 {
		return nil
	}
	track, err := meter.NewTrack(meter.Kind(rows[0].MeterKind), spans, anchors)
	if err != nil {
		return app.ErrUnavailable
	}
	for _, obs := range windows {
		if !obs.last.After(obs.first) {
			u.miss(rows[0].AssetID, false)
			continue
		}
		usage, err := track.Between(obs.first, obs.last)
		if err != nil {
			return app.ErrUnavailable
		}
		if !usage.Known() {
			u.miss(rows[0].AssetID, usage.Reason == meter.MeterGap)
			continue
		}
		if usage.Value < 0 || u.value > math.MaxInt64-usage.Value {
			return app.ErrUnavailable
		}
		u.ranges = append(u.ranges, costRange{
			Asset: rows[0].AssetID, Start: obs.first.Truncate(time.Microsecond), StartNS: obs.first.Nanosecond() % 1000,
			End: obs.last.Truncate(time.Microsecond), EndNS: obs.last.Nanosecond() % 1000,
		})
		u.value += usage.Value
		u.windows++
	}
	return nil
}

func readObservedUsage(ctx context.Context, q *intelligence.Queries, org string, w costWindow) (observedUsage, error) {
	rows, err := q.ObservedMeterWindows(ctx, intelligence.ObservedMeterWindowsParams{OrgID: org, AssetID: w.asset, UnitID: w.unit, FirstDay: w.start, LastDay: w.end})
	if err != nil {
		return observedUsage{}, err
	}
	var usage observedUsage
	for len(rows) > 0 {
		end := 1
		for end < len(rows) && rows[end].AssetID == rows[0].AssetID && rows[end].MeterKind == rows[0].MeterKind {
			end++
		}
		group := &usage.distance
		if rows[0].MeterKind == string(meter.HourMeter) {
			group = &usage.hours
		}
		if err := group.addAsset(rows[:end], w.unit != ""); err != nil {
			return observedUsage{}, err
		}
		rows = rows[end:]
	}
	return usage, nil
}

func (u observedUsage) indicators(total expenseTotal) []app.KPIValueView {
	return []app.KPIValueView{
		u.distance.indicator(meter.Odometer), u.hours.indicator(meter.HourMeter),
		u.distance.rate(meter.Odometer, total.distanceCost), u.hours.rate(meter.HourMeter, total.hourCost),
	}
}
