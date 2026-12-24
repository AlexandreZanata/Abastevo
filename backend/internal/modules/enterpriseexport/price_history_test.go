package enterpriseexport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	officialapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

type fakeHistory struct {
	weeks  []officialapp.SeriesWeek
	points []officialapp.SeriesPoint
	to     string
	err    error
}

func (f *fakeHistory) SeriesWeeks(_ context.Context, to string, _ int) ([]officialapp.SeriesWeek, error) {
	f.to = to
	return f.weeks, nil
}

func (f *fakeHistory) CityWeekSeries(_ context.Context, _ string, _ int, yield func(officialapp.SeriesPoint) error) error {
	for _, p := range f.points {
		if err := yield(p); err != nil {
			return err
		}
	}
	return f.err
}

func historyFixture() *fakeHistory {
	starts := []string{"2026-10-04", "2026-10-11", "2026-10-18"}
	ends := []string{"2026-10-10", "2026-10-17", "2026-10-24"}
	history := &fakeHistory{}
	for i := range starts {
		history.weeks = append(history.weeks, officialapp.SeriesWeek{SurveyStart: starts[i], SurveyEnd: ends[i], RevisionID: "r" + starts[i]})
	}
	point := func(level officialapp.SeriesLevel, area string, week int, stations int64) officialapp.SeriesPoint {
		return officialapp.SeriesPoint{Level: level, Area: area, FuelProduct: "ETHANOL", Unit: "L",
			SurveyStart: starts[week], SurveyEnd: ends[week], Stations: stations,
			SumMilli: stations * 4000, MinMilli: 3900, MaxMilli: 4100}
	}
	history.points = []officialapp.SeriesPoint{
		point(officialapp.SeriesCountry, "", 0, 9), point(officialapp.SeriesCountry, "", 2, 11),
		point(officialapp.SeriesState, "51", 0, 5),
		point(officialapp.SeriesCity, "5103403", 0, 5), point(officialapp.SeriesCity, "5103403", 1, 4),
		point(officialapp.SeriesCity, "5103403", 2, 6),
		// Never five sellers: no line at all.
		point(officialapp.SeriesCity, "5107909", 0, 4),
	}
	return history
}

func buildWithHistory(t *testing.T, history PriceHistorySource) (string, Manifest, error) {
	t.Helper()
	stations, prices := fixtureSources()
	output := filepath.Join(t.TempDir(), "snapshot")
	builder := Builder{
		Stations: stations, Prices: prices, History: history, PageSize: 2,
		Now: func() time.Time { return time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC) },
	}
	manifest, err := builder.Build(context.Background(), Options{
		FromSurvey: "2026-10-01", ToSurvey: "2026-10-31", OutputDir: output, DatabaseSnapshot: "test-snapshot",
	})
	return output, manifest, err
}

func readHistory(dir string, manifest Manifest) ([]PriceHistorySeries, error) {
	var series []PriceHistorySeries
	err := ReadPriceHistory(context.Background(), dir, manifest, func(s PriceHistorySeries) error {
		series = append(series, s)
		return nil
	})
	return series, err
}

func TestExportCarriesThePriceHistory(t *testing.T) {
	history := historyFixture()
	output, manifest, err := buildWithHistory(t, history)
	if err != nil {
		t.Fatal(err)
	}
	if history.to != "2026-10-31" {
		t.Errorf("asked up to %s", history.to)
	}
	pin := manifest.Sources.PriceHistory
	if pin == nil || pin.Kind != PriceHistoryKind || pin.Series != 3 || pin.Points != 5 || len(pin.Weeks) != 3 ||
		pin.Weeks[2] != (PriceHistoryWeek{SurveyStart: "2026-10-18", SurveyEnd: "2026-10-24"}) {
		t.Fatalf("pin = %+v", pin)
	}
	if len(manifest.Files) != 4 || manifest.Files[3].Name != PriceHistoryFile || manifest.Files[3].Rows != 3 {
		t.Fatalf("files = %+v", manifest.Files)
	}
	series, err := readHistory(output, manifest)
	if err != nil {
		t.Fatal(err)
	}
	want := []PriceHistorySeries{
		{Level: officialapp.SeriesCountry, Fuel: "ETHANOL", Unit: "L", Points: []PriceHistoryPoint{
			{0, 9, 36000, 3900, 4100}, {2, 11, 44000, 3900, 4100}}},
		{Level: officialapp.SeriesState, Area: "51", Fuel: "ETHANOL", Unit: "L", Points: []PriceHistoryPoint{{0, 5, 20000, 3900, 4100}}},
		{Level: officialapp.SeriesCity, Area: "5103403", Fuel: "ETHANOL", Unit: "L", Points: []PriceHistoryPoint{
			{0, 5, 20000, 3900, 4100}, {2, 6, 24000, 3900, 4100}}},
	}
	if !reflect.DeepEqual(series, want) {
		t.Errorf("series = %+v", series)
	}
	// The series is part of the identity of the content.
	plain := buildFixture(t, filepath.Join(t.TempDir(), "plain"), time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC))
	if plain.ContentSHA256 == manifest.ContentSHA256 {
		t.Error("the series did not change the content digest")
	}
	history = historyFixture()
	history.points[0].SumMilli++
	_, corrected, err := buildWithHistory(t, history)
	if err != nil || corrected.ContentSHA256 == manifest.ContentSHA256 {
		t.Errorf("a corrected week kept the digest: %v", err)
	}
	_, same, err := buildWithHistory(t, historyFixture())
	if err != nil || same.ContentSHA256 != manifest.ContentSHA256 {
		t.Errorf("equal input changed the digest: %v", err)
	}
	// The other readers of a snapshot are not concerned.
	if _, err := ReadSnapshot(output); err != nil {
		t.Error(err)
	}
	if _, _, err := ReadVerifiedCore(context.Background(), output, manifest.ContentSHA256, func(Manifest) error { return nil }); !errors.Is(err, ErrUnverifiedSnapshot) || !errors.Is(err, ErrSnapshotHasExtraSection) {
		t.Errorf("verified core accepted an extra section: %v", err)
	}
}

func TestExportWithoutCityFiguresKeepsItsBytes(t *testing.T) {
	output, manifest, err := buildWithHistory(t, &fakeHistory{})
	if err != nil {
		t.Fatal(err)
	}
	assertExportWithoutHistory(t, output)
	if series, err := readHistory(output, manifest); err != nil || series != nil {
		t.Errorf("absent section = %+v, %v", series, err)
	}
}

func TestExportRefusesABrokenPriceHistory(t *testing.T) {
	failing := historyFixture()
	failing.err = errors.New("connection lost")
	unknownWeek := historyFixture()
	unknownWeek.weeks = unknownWeek.weeks[:2]
	for name, history := range map[string]*fakeHistory{"read error": failing, "week outside the calendar": unknownWeek} {
		output, _, err := buildWithHistory(t, history)
		if err == nil {
			t.Errorf("%s accepted", name)
		}
		if _, err := os.Stat(output); !os.IsNotExist(err) {
			t.Errorf("%s left a snapshot", name)
		}
	}
}

func TestExportBoundsThePriceHistory(t *testing.T) {
	stations, prices := fixtureSources()
	builder := Builder{Stations: stations, Prices: prices, History: historyFixture(), MaxHistoryPoints: 4}
	_, err := builder.Build(context.Background(), Options{
		FromSurvey: "2026-10-01", ToSurvey: "2026-10-31", OutputDir: filepath.Join(t.TempDir(), "snapshot"),
	})
	if err == nil || !strings.Contains(err.Error(), "budget") {
		t.Errorf("err = %v", err)
	}
}

func TestPriceHistoryReaderVerifiesTheFile(t *testing.T) {
	output, manifest, err := buildWithHistory(t, historyFixture())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(output, PriceHistoryFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"changed figure": strings.Replace(string(raw), "36000", "36001", 1),
		"cut":            string(raw[:len(raw)/2]),
		"longer":         string(raw) + string(raw),
		"unknown field":  strings.Replace(string(raw), `"fuel"`, `"gas":1,"fuel"`, 1),
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readHistory(output, manifest); !errors.Is(err, ErrUnverifiedSnapshot) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := readHistory(output, manifest); !errors.Is(err, ErrUnverifiedSnapshot) {
		t.Errorf("missing file: %v", err)
	}
}
