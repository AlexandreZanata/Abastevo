package application

import (
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
)

// The files of this release say from when they are, and the small copy for the
// worker is the same as the one that the API serves.
func TestEveryHandMadeTableSaysItsDate(t *testing.T) {
	editions, err := ReadEditions(snapshot.Dated)
	if err != nil {
		t.Fatal(err)
	}
	for name, day := range map[string]time.Time{
		"tolls": editions.Tolls, "lubricants": editions.Lubricants, "map": editions.Map, "energy flag": editions.EnergyFlag,
		"freight": editions.Freight, "vehicles": editions.Vehicles,
	} {
		if day.Before(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("%s: %s", name, day)
		}
	}
	if editions.FreightAct == "" || editions.DieselMilli < 1000 || editions.DieselMilli > 20000 {
		t.Errorf("freight table of %q at %d", editions.FreightAct, editions.DieselMilli)
	}
	served, err := ReadEditions(snapshot.Files)
	if err != nil || served != editions {
		t.Errorf("the API serves %+v (%v), want %+v", served, err, editions)
	}
}

// B-BR-ROAD-10: the reviewed announcement is the newest flag of the release, and the API changes to it by itself.
func TestTheAnnouncedEnergyFlagIsTheOneOfTheRelease(t *testing.T) {
	files := func(next string) fstest.MapFS {
		out := fstest.MapFS{}
		for _, name := range []string{"manifest.json", "tolls.json", "motor-oils.json", "freight-floor.json", "vehicles.json"} {
			body, err := snapshot.Dated.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			out[name] = &fstest.MapFile{Data: body}
		}
		out["energy.json"] = &fstest.MapFile{Data: []byte(`{"flag":{"month":"2026-12"}}`)}
		if next != "" {
			out["energy-next.json"] = &fstest.MapFile{Data: []byte(next)}
		}
		return out
	}
	for next, want := range map[string]time.Month{"": time.December, `{"month":"2027-01"}`: time.January} {
		if got, err := ReadEditions(files(next)); err != nil || got.EnergyFlag.Month() != want {
			t.Errorf("with %q: %s (%v), want %s", next, got.EnergyFlag, err, want)
		}
	}
	for _, broken := range []string{"{}", "not json", `{"month":"January"}`} {
		if _, err := ReadEditions(files(broken)); err == nil {
			t.Errorf("the announcement %s has a date", broken)
		}
	}
}

func TestATableWithoutItsDateIsRefused(t *testing.T) {
	files := func() fstest.MapFS {
		return fstest.MapFS{
			"manifest.json":      {Data: []byte(`{"openstreetmap":{"snapshot":"brazil-261221"}}`)},
			"tolls.json":         {Data: []byte(`{"generated_on":"2026-12-22"}`)},
			"motor-oils.json":    {Data: []byte(`{"generated_on":"2026-12-23"}`)},
			"energy.json":        {Data: []byte(`{"flag":{"month":"2026-12"}}`)},
			"freight-floor.json": {Data: []byte(`{"act":"Portaria 1/2026","act_date":"2026-07-20","diesel_reference_milli":6000}`)},
			"vehicles.json":      {Data: []byte(`{"edition":"2026"}`)},
		}
	}
	day := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	}
	want := Editions{
		Tolls: day(2026, 12, 22), Lubricants: day(2026, 12, 23), Map: day(2026, 12, 21), EnergyFlag: day(2026, 12, 1),
		Freight: day(2026, 7, 20), FreightAct: "Portaria 1/2026", DieselMilli: 6000, Vehicles: day(2026, 1, 1),
	}
	if got, err := ReadEditions(files()); err != nil || got != want {
		t.Fatalf("got %+v (%v)", got, err)
	}
	names, err := fs.Glob(files(), "*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		for _, body := range []string{"{}", "not json"} {
			broken := files()
			broken[name] = &fstest.MapFile{Data: []byte(body)}
			if _, err := ReadEditions(broken); err == nil {
				t.Errorf("%s with %s has a date", name, body)
			}
		}
		broken := files()
		delete(broken, name)
		if _, err := ReadEditions(broken); err == nil {
			t.Errorf("without %s there are dates", name)
		}
	}
}
