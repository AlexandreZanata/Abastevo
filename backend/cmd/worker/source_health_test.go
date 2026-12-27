package main

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/registrysync"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters/native"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/adapters/inmet"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

func TestTheSourceCheckRunsOnceADayAfterTheImports(t *testing.T) {
	s := sourceHealthSchedule(true)
	if s.Kind != sourcehealth.JobKind || s.Interval != 24*time.Hour || s.NotBefore != 11*time.Hour || !s.Enabled {
		t.Errorf("%+v", s)
	}
	if off := sourceHealthSchedule(config.Config{}.SourceHealthEnabled); off.Enabled || off.Reason == "" {
		t.Errorf("without the switch: %+v", off)
	}
}

// Every source of the list has a reader here, and the check asks for the address that
// the program of the source uses, so that a release which changes one changes both.
func TestTheSourceCheckAsksWhereTheImportsAsk(t *testing.T) {
	raw, err := os.ReadFile("../../../tools/station-prep/scripts/road_cost_sources.json")
	if err != nil {
		t.Fatal(err)
	}
	var tables struct {
		Sources []struct {
			URL string `json:"url"`
		} `json:"sources"`
	}
	if err := json.Unmarshal(raw, &tables); err != nil {
		t.Fatal(err)
	}
	table := map[string]bool{}
	for _, one := range tables.Sources {
		table[one.URL] = true
	}
	want := map[string]string{
		sourcehealth.Survey: source.ANPListingURL, sourcehealth.Registry: registrysync.ANPURL, sourcehealth.Cities: registrysync.IBGEURL,
		sourcehealth.Quality: pmqcListingPage, sourcehealth.Fines: native.FineListingPage, sourcehealth.Enforcement: native.EnforcementListingPage,
		sourcehealth.WeatherAlerts: inmet.DefaultURL,
	}
	readers := sourceHealth(config.Config{}, nil).Readers
	for _, one := range sourcehealth.Sources() {
		if readers[one.ID].Signal == nil {
			t.Errorf("nothing reads %s", one.ID)
		}
		delete(readers, one.ID)
		switch address, own := want[one.ID]; {
		case own && one.Ask.URL != address:
			t.Errorf("%s asks %s, and its import %s", one.ID, one.Ask.URL, address)
		case slices.Contains([]string{sourcehealth.Tolls, sourcehealth.Freight, sourcehealth.EnergyFlag, sourcehealth.Vehicles, sourcehealth.Lubricants}, one.ID) && !table[one.Ask.URL]:
			t.Errorf("%s asks %s, which is not in road_cost_sources.json", one.ID, one.Ask.URL)
		}
	}
	if len(readers) != 0 {
		t.Errorf("readers of no source: %v", slices.Collect(maps.Keys(readers)))
	}
}

// B-BR-ROAD-10: the check of the day counts the flag that the release announces, because the API changes to it by itself.
func TestTheNewestEnergyFlagOfTheReleaseCountsAsLoaded(t *testing.T) {
	var current struct {
		Flag struct {
			Month string `json:"month"`
		} `json:"flag"`
	}
	raw, err := snapshot.Files.ReadFile("energy.json")
	if err != nil || json.Unmarshal(raw, &current) != nil {
		t.Fatal("energy.json cannot be read", err)
	}
	newest := current.Flag
	if raw, err := snapshot.Files.ReadFile("energy-next.json"); err == nil && json.Unmarshal(raw, &newest) != nil {
		t.Fatal("energy-next.json cannot be read")
	}
	month, err := time.Parse("2006-01", newest.Month)
	if err != nil {
		t.Fatal(err)
	}
	signal, err := sourceHealth(config.Config{RoadCostsEnabled: true}, nil).Readers[sourcehealth.EnergyFlag].Signal(t.Context(), month)
	if err != nil {
		t.Fatal(err)
	}
	sources := sourcehealth.Sources()
	flag := sources[slices.IndexFunc(sources, func(one sourcehealth.Source) bool { return one.ID == sourcehealth.EnergyFlag })]
	for _, day := range []struct {
		on   time.Time
		want sourcehealth.State
	}{
		{month.AddDate(0, 0, 4), sourcehealth.Healthy}, // the 5th of its own month
		{month.AddDate(0, 1, 3), sourcehealth.Healthy},
		{month.AddDate(0, 1, 4), sourcehealth.Late}, // the 5th of the next one
	} {
		if got := sourcehealth.Decide(flag, day.on, signal, sourcehealth.Answered, sourcehealth.Check{}); got.State != day.want {
			t.Errorf("on %s: %s %s, want %s", day.on.Format(time.DateOnly), got.State, got.Reason, day.want)
		}
	}
}

// The edition that counts as loaded is the one that the charging catalogue is made of.
func TestTheKnownChargingEditionIsThePinnedOne(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/ev/national-source-pins-20261103-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range sourcehealth.Sources() {
		if one.Known != nil && (!strings.Contains(string(raw), one.Known.Revision) || !strings.Contains(string(raw), one.Known.On+"T")) {
			t.Errorf("%s: %+v is not in the pins", one.ID, *one.Known)
		}
	}
}
