package domain

import (
	"slices"
	"testing"

	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
)

func moment(t *testing.T, day, clock string) Moment {
	t.Helper()
	m, err := NewMoment(day, clock)
	if err != nil {
		t.Fatalf("moment %s %s: %v", day, clock, err)
	}
	return m
}

func TestMomentRefusesWhatIsNotOneMinuteOfOneDay(t *testing.T) {
	for _, bad := range [][2]string{{"2026-02-30", ""}, {"2026-2-3", ""}, {"", ""}, {"2026-01-01", "24:00"}, {"2026-01-01", "8:00"}, {"2026-01-01", "08:00:01"}} {
		if _, err := NewMoment(bad[0], bad[1]); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if m := moment(t, "2026-01-31", "23:59"); !m.Timed() || m.Month() != "2026-01" || moment(t, "2026-01-31", "").Timed() {
		t.Fatalf("moment %+v", m)
	}
}

func TestReadingFollowsTheUnitOfTheVehicle(t *testing.T) {
	for _, c := range []struct {
		kind meter.Kind
		text string
		want int64
		ok   bool
	}{
		{meter.Odometer, "125300.5", 125300500, true},
		{meter.Odometer, "0", 0, true},
		{meter.Odometer, "125300.5001", 0, false},
		{meter.Odometer, "1250:30", 0, false},
		{meter.HourMeter, "1250:05", 4500300, true},
		{meter.HourMeter, "1250.25", 4500900, true},
		{meter.HourMeter, "1250.255", 0, false},
		{meter.HourMeter, "1250:60", 0, false},
		{meter.Odometer, "-1", 0, false},
		{meter.Odometer, "1e3", 0, false},
	} {
		got, err := HistoryReading(c.kind, c.text)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("%s %q: %d %v", c.kind, c.text, got, err)
		}
	}
}

func TestSimilarSuppliesOfTheSameVehicle(t *testing.T) {
	supply := func(day, clock string, quantity, paid int64) Supply {
		return Supply{AssetID: "a", Product: DieselS10, At: moment(t, day, clock), Quantity: quantity, Paid: paid}
	}
	base := supply("2026-03-10", "08:00", 100, 500)
	for name, c := range map[string]struct {
		other Supply
		want  bool
	}{
		"inside the window with the same total":   {supply("2026-03-10", "08:30", 101, 500), true},
		"inside the window with the same litres":  {supply("2026-03-10", "07:30", 100, 501), true},
		"inside the window and different":         {supply("2026-03-10", "08:05", 101, 501), false},
		"later that day with the same total only": {supply("2026-03-10", "08:31", 101, 500), false},
		"later that day with both":                {supply("2026-03-10", "20:00", 100, 500), true},
		"another day with both":                   {supply("2026-03-11", "08:00", 100, 500), false},
		"no time and the same total":              {supply("2026-03-10", "", 101, 500), true},
		"no time and different":                   {supply("2026-03-10", "", 101, 501), false},
		"no time on the next day":                 {supply("2026-03-11", "", 100, 500), false},
	} {
		if got := base.Similar(c.other, 30); got != c.want || c.other.Similar(base, 30) != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	other := base
	other.Product = Ethanol
	if base.Similar(other, 30) {
		t.Error("another fuel is another supply")
	}
	other = base
	other.AssetID = "b"
	if base.Similar(other, 30) {
		t.Error("another vehicle is another supply")
	}
	late, early := supply("2026-03-10", "23:50", 100, 500), supply("2026-03-11", "00:10", 100, 900)
	if !late.Similar(early, 30) {
		t.Error("the window crosses midnight")
	}
}

func TestTrustedReadings(t *testing.T) {
	type point struct {
		day, clock string
		value      int64
	}
	for name, c := range map[string]struct {
		points []point
		want   []bool
	}{
		"nothing to compare":              {[]point{{"2026-01-01", "", 5}}, []bool{true}},
		"advances in any order of lines":  {[]point{{"2026-01-03", "", 9}, {"2026-01-01", "", 5}, {"2026-01-02", "", 5}}, []bool{true, true, true}},
		"one typing error above":          {[]point{{"2026-01-01", "", 1}, {"2026-01-02", "", 2}, {"2026-01-03", "", 910}, {"2026-01-04", "", 4}, {"2026-01-05", "", 5}}, []bool{true, true, false, true, true}},
		"one typing error below":          {[]point{{"2026-01-01", "", 10}, {"2026-01-02", "", 11}, {"2026-01-03", "", 2}, {"2026-01-04", "", 14}}, []bool{true, true, false, true}},
		"either of the first two":         {[]point{{"2026-01-01", "", 10}, {"2026-01-02", "", 2}, {"2026-01-03", "", 12}}, []bool{false, false, true}},
		"two that contradict each other":  {[]point{{"2026-01-01", "", 100}, {"2026-01-02", "", 50}}, []bool{false, false}},
		"a meter that started again":      {[]point{{"2026-01-01", "", 90}, {"2026-01-02", "", 91}, {"2026-01-03", "", 1}, {"2026-01-04", "", 2}}, []bool{false, false, false, false}},
		"doubt only where it is":          {[]point{{"2026-01-01", "", 1}, {"2026-01-02", "", 100}, {"2026-01-03", "", 50}, {"2026-01-04", "", 200}}, []bool{true, false, false, true}},
		"one day without times":           {[]point{{"2026-01-01", "", 9}, {"2026-01-01", "10:00", 7}}, []bool{true, true}},
		"one day with times that go back": {[]point{{"2026-01-01", "09:00", 9}, {"2026-01-01", "10:00", 7}}, []bool{false, false}},
	} {
		points := make([]ReadingPoint, len(c.points))
		for i, p := range c.points {
			points[i] = ReadingPoint{At: moment(t, p.day, p.clock), Value: p.value}
		}
		if got := TrustedReadings(points); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if got := TrustedReadings(nil); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}
