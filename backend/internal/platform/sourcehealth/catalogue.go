// Package sourcehealth says once a day, in a word and a plain reason, how each
// data source of the project is (B-BR-HEALTH-01 to 09,
// docs/operations/source-health.md). It only looks: it never imports, and it
// never queues an import.
package sourcehealth

import (
	_ "embed"
	"encoding/json"
	"slices"
	"sync"
	"time"
)

//go:embed sources-v1.json
var sourcesJSON []byte

//go:embed reasons-v1.json
var reasonsJSON []byte

// The identities that the callers name; the catalogue has all of them.
const (
	Survey         = "anp-survey"
	Registry       = "anp-registry"
	Cities         = "ibge-cities"
	TradeNames     = "rfb-names"
	Quality        = "fuel-quality"
	Fines          = "anp-fines"
	Enforcement    = "anp-enforcement"
	WeatherAlerts  = "inmet-alerts"
	Tolls          = "road-tolls"
	Freight        = "freight-table"
	EnergyFlag     = "energy-flag"
	Vehicles       = "vehicle-economy"
	Lubricants     = "lubricants"
	MapData        = "map-data"
	Charging       = "charging-stations"
	Positions      = "station-positions"
	Gazette        = "official-gazette"
	ForumNews      = "forum-news"
	maxDetailBytes = 300
)

// Source is one data source of the catalogue.
type Source struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Limit says how old the data may be. Nil means that nothing of the source has
	// a date.
	Limit *Limit `json:"limit"`
	// Ask is the light request of the day. Nil means that there is none.
	Ask *Address `json:"ask"`
	// Known is the loaded edition of a source that names its editions.
	Known *Edition `json:"known_edition"`
	// NewerOnSecondDay waits one night for the import before a newer edition counts.
	NewerOnSecondDay bool `json:"newer_on_second_day"`
	// HandMade is a table that no job renews.
	HandMade bool `json:"hand_made"`
}

// Limit is the greatest age of the data: Days, or the day of the month on which the
// data of that month must be here.
type Limit struct {
	Days         int    `json:"days"`
	MonthDay     int    `json:"month_day"`
	CountedFrom  string `json:"counted_from"`
	YearEndPause bool   `json:"year_end_pause"`
	Why          string `json:"why"`
}

// Address is what one light request asks for and expects.
type Address struct {
	URL           string `json:"url"`
	MaxBytes      int64  `json:"max_bytes"`
	Marker        string `json:"marker"`
	MarkerAtStart bool   `json:"marker_at_start"`
}

// Edition names one edition of a source and its day.
type Edition struct {
	Revision string `json:"revision"`
	On       string `json:"on"`
}

// Day is the day of the edition.
func (e Edition) Day() time.Time {
	day, _ := time.Parse(time.DateOnly, e.On)
	return day
}

type reason struct {
	Code     string `json:"code"`
	State    State  `json:"state"`
	Sentence string `json:"sentence"`
}

type tables struct {
	sources []Source
	reasons map[string]reason
}

var load = sync.OnceValue(func() tables {
	var catalogue struct {
		Sources []Source `json:"sources"`
		Reasons []reason `json:"reasons"`
	}
	var survey struct {
		Holds   []reason `json:"holds"`
		Notices []reason `json:"notices"`
	}
	for table, into := range map[*[]byte]any{&sourcesJSON: &catalogue, &reasonsJSON: &survey} {
		if err := json.Unmarshal(*table, into); err != nil {
			panic("sourcehealth: " + err.Error())
		}
	}
	t := tables{sources: catalogue.Sources, reasons: map[string]reason{}}
	for _, hold := range survey.Holds {
		hold.State = Held
		t.reasons[hold.Code] = hold
	}
	for _, own := range catalogue.Reasons {
		t.reasons[own.Code] = own
	}
	return t
})

// Sources returns the catalogue in the order in which it is shown.
func Sources() []Source { return slices.Clone(load().sources) }

// Sentence turns the code of a reason into words for a person. A code of a newer
// release is returned as it is.
func Sentence(code string) string {
	if known, ok := load().reasons[code]; ok {
		return known.Sentence
	}
	return code
}
