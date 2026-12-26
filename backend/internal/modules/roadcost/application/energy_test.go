package application

import (
	"encoding/json"
	"reflect"
	"testing"
	"testing/fstest"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
)

type energyEdition struct {
	Flag         energyFlag       `json:"flag"`
	Distributors []map[string]any `json:"distributors"`
}

func readEdition(t *testing.T, d Document) energyEdition {
	t.Helper()
	var e energyEdition
	if err := json.Unmarshal(d.Body, &e); err != nil {
		t.Fatal(err)
	}
	if _, err := time.Parse("2006-01", e.Flag.Month); err != nil ||
		e.Flag.Name == "" || e.Flag.Surcharge == nil || *e.Flag.Surcharge < 0 || len(e.Distributors) == 0 {
		t.Fatal("incomplete energy edition")
	}
	return e
}

func TestReviewedFlagAtBrasiliaMidnight(t *testing.T) {
	current := document([]byte(`{"flag":{"month":"2026-12","name":"Verde","surcharge_e4":0},"distributors":[{"id":"example","kwh_e4":8123}]}`))
	s := &Service{documents: map[string]Document{CatalogEnergy: current}}
	if err := s.prepareEnergy([]byte(`{"month":"2027-01","name":"Verde","surcharge_e4":0}`)); err != nil {
		t.Fatal(err)
	}
	edge := time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	var beforeTag string
	for _, tc := range []struct {
		at    time.Time
		month string
	}{{edge.Add(-time.Nanosecond), "2026-12"}, {edge, "2027-01"}} {
		d := s.energyAt(tc.at)
		e := readEdition(t, d)
		if e.Flag.Month != tc.month || e.Flag.Name != "Verde" || *e.Flag.Surcharge != 0 ||
			!reflect.DeepEqual(e.Distributors, readEdition(t, current).Distributors) || d.ETag == beforeTag {
			t.Errorf("invalid energy edition for %s", tc.month)
		}
		beforeTag = d.ETag
	}
	for _, raw := range []string{
		`{"month":"2027-02","name":"Verde","surcharge_e4":0}`,
		`{"month":"2027-01","name":"Verde"}`,
		`{"month":"2027-01","name":"Verde","surcharge_e4":-1}`,
	} {
		if err := s.prepareEnergy([]byte(raw)); err == nil {
			t.Errorf("accepted an invalid announcement: %s", raw)
		}
	}
}

func TestEnergySnapshotCoversReviewedMonth(t *testing.T) {
	s, err := New(snapshot.Files)
	if err != nil {
		t.Fatal(err)
	}
	current := readEdition(t, s.documents[CatalogEnergy])
	// Keep January covered when the announcement becomes the base catalog.
	edge := time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	before := readEdition(t, s.energyAt(edge.Add(-time.Nanosecond)))
	if !reflect.DeepEqual(before, current) {
		t.Fatal("energy announcement applied before midnight")
	}
	if before.Flag.Month == "2026-12" && (before.Flag.Name != "Verde" || *before.Flag.Surcharge != 0) {
		t.Fatal("December must retain its green flag")
	}
	got := readEdition(t, s.energyAt(edge))
	if got.Flag.Month != max("2027-01", current.Flag.Month) ||
		!reflect.DeepEqual(got.Distributors, current.Distributors) {
		t.Fatal("missing January edition or changed distributor tariffs")
	}
	if got.Flag.Month == "2027-01" && (got.Flag.Name != "Verde" || *got.Flag.Surcharge != 0) {
		t.Fatal("January must carry the announced green flag")
	}
}

func TestEnergyAnnouncementRequiresMatchingDigest(t *testing.T) {
	files := fstest.MapFS{}
	entries, err := snapshot.Files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		body, err := snapshot.Files.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = &fstest.MapFile{Data: body}
	}
	if _, err := New(files); err != nil {
		t.Fatal(err)
	}
	if file, ok := files["energy-next.json"]; ok {
		// Whitespace preserves the JSON value and changes only its digest.
		file.Data = append(file.Data, ' ')
	} else {
		file := files["energy.json"]
		file.Data = append(file.Data, ' ')
	}
	if _, err := New(files); err == nil {
		t.Fatal("a changed energy file was accepted")
	}
}
