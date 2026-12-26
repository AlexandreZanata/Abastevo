package sourcehealth

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

const contracts = "../../../../contracts/testdata/anp-source/"

func TestTheEmbeddedTablesAreTheContract(t *testing.T) {
	for name, embedded := range map[string][]byte{"sources-v1.json": sourcesJSON, "reasons-v1.json": reasonsJSON} {
		contract, err := os.ReadFile(contracts + name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(contract, embedded) {
			t.Errorf("%s: copy the contract file over the one beside this test", name)
		}
	}
}

// Every limit has a reason, every request has its bounds, and no source is asked
// more than the plan of one light request allows.
func TestEverySourceIsComplete(t *testing.T) {
	ids := []string{
		Survey, Registry, Cities, TradeNames, Quality, Fines, Enforcement, WeatherAlerts, Tolls, Freight,
		EnergyFlag, Vehicles, Lubricants, MapData, Charging, Positions, Gazette, ForumNews,
	}
	sources := Sources()
	if len(sources) != len(ids) {
		t.Fatalf("%d sources, want %d", len(sources), len(ids))
	}
	larger := map[string]int64{Survey: 1 << 20, WeatherAlerts: 1 << 20}
	for i, source := range sources {
		if source.ID != ids[i] || source.Name == "" {
			t.Errorf("source %d is %q (%q), want %q", i, source.ID, source.Name, ids[i])
		}
		if limit := source.Limit; limit != nil && ((limit.Days > 0) == (limit.MonthDay > 0) || limit.Why == "" || limit.CountedFrom == "") {
			t.Errorf("%s: the limit needs days or a day of the month, where it counts from and why", source.ID)
		}
		if source.Ask == nil {
			continue
		}
		address, err := url.Parse(source.Ask.URL)
		if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil || address.Port() != "" {
			t.Errorf("%s: %q is not a plain address", source.ID, source.Ask.URL)
		}
		want := int64(64 << 10)
		if larger[source.ID] > 0 {
			want = larger[source.ID]
		}
		if source.Ask.MaxBytes != want {
			t.Errorf("%s reads %d bytes, want %d", source.ID, source.Ask.MaxBytes, want)
		}
		if source.Ask.MarkerAtStart && source.Ask.Marker == "" {
			t.Errorf("%s: a marker at the start without a marker", source.ID)
		}
	}
	for _, source := range sources {
		if source.Known != nil && (source.Known.Day().IsZero() || source.Known.Revision == "") {
			t.Errorf("%s: the known edition has no name or no day", source.ID)
		}
	}
}

func TestEveryReasonHasOneSentenceAndAState(t *testing.T) {
	var own struct{ Reasons []reason }
	var survey struct{ Holds, Notices []reason }
	if err := json.Unmarshal(sourcesJSON, &own); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(reasonsJSON, &survey); err != nil {
		t.Fatal(err)
	}
	said := map[string]string{}
	for _, hold := range append(survey.Holds, survey.Notices...) {
		said[hold.Code] = hold.Sentence
	}
	states := map[string]State{}
	for _, r := range own.Reasons {
		if states[r.Code] != "" || r.State == "" || r.Sentence == "" {
			t.Errorf("%s: repeated, or without a state or a sentence", r.Code)
		}
		if other, both := said[r.Code]; both && other != r.Sentence {
			t.Errorf("%s says %q here and %q in reasons-v1.json", r.Code, r.Sentence, other)
		}
		states[r.Code] = r.State
	}
	for code, state := range map[string]State{
		ReasonNotRecorded: Held, ReasonOff: Off, ReasonImportOff: Late, ReasonNever: Late, ReasonOld: Late, ReasonNotChecked: Late, ReasonDiesel: Late,
		ReasonNewer: Late, ReasonSecond: Healthy, ReasonMoved: Changed, ReasonForm: Changed, ReasonNoWeeks: Changed,
		ReasonUnknownPlace: Changed, ReasonAlerts: Changed, ReasonGone: Unreachable, ReasonSilent: Unreachable,
		// Of the programs that write source_reports.
		"unreadable-csv": Held, "stations-changed": Held, "column-emptied": Held, "city-conflicts": Held, "kept-cities": Healthy,
		"cities-missing": Held, "stored-list": Healthy, "names-emptied": Held,
	} {
		if states[code] != state {
			t.Errorf("%s leads to %q, want %q", code, states[code], state)
		}
		delete(states, code)
	}
	if len(states) != 0 {
		t.Errorf("reasons without a constant: %v", states)
	}
	if got := Sentence("price-jump"); !strings.Contains(got, "25%") {
		t.Errorf("a reason that holds a file reads %q", got)
	}
	if got := Sentence("of-a-newer-release"); got != "of-a-newer-release" {
		t.Errorf("an unknown reason reads %q", got)
	}
}

func byID(t *testing.T, id string) Source {
	t.Helper()
	for _, source := range Sources() {
		if source.ID == id {
			return source
		}
	}
	t.Fatalf("no source %q", id)
	return Source{}
}

func date(text string) time.Time {
	day, err := time.Parse(time.DateOnly, text)
	if err != nil {
		panic(err)
	}
	return day
}
