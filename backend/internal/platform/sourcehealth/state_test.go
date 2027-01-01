package sourcehealth

import (
	"testing"
	"time"
)

// The age of each source on the last good day and on the first late one.
func TestEachSourceIsLateAfterItsLimit(t *testing.T) {
	for _, tc := range []struct {
		source, loaded, healthy, late string
	}{
		// The week that ended on Saturday 14 November is 11 days old on the 25th.
		{Survey, "2026-11-14", "2026-11-25", "2026-11-26"},
		{Registry, "2026-11-10", "2026-11-20", "2026-11-21"},
		{TradeNames, "2026-11-12", "2026-12-27", "2026-12-28"},
		{Quality, "2026-08-31", "2026-11-14", "2026-11-15"},
		{Fines, "2026-01-01", "2027-02-05", "2027-02-06"},
		{Enforcement, "2026-09-21", "2026-11-20", "2026-11-21"},
		{Tolls, "2026-12-21", "2027-06-19", "2027-06-20"},
		{Freight, "2026-09-28", "2027-04-06", "2027-04-07"},
		{EnergyFlag, "2026-12-01", "2027-01-04", "2027-01-05"},
		{Vehicles, "2026-01-01", "2027-02-05", "2027-02-06"},
		{Lubricants, "2026-12-21", "2027-04-20", "2027-04-21"},
		{MapData, "2026-12-21", "2027-04-20", "2027-04-21"},
		{Charging, "2026-11-10", "2027-03-10", "2027-03-11"},
		{Positions, "2026-10-27", "2027-04-25", "2027-04-26"},
	} {
		source := byID(t, tc.source)
		signal := Signal{Served: true, EditionOn: date(tc.loaded)}
		if got := Decide(source, date(tc.healthy), signal, "", Check{}); got.State != Healthy || got.Reason != "" {
			t.Errorf("%s on %s, loaded %s: %s %s, want HEALTHY", tc.source, tc.healthy, tc.loaded, got.State, got.Reason)
		}
		if got := Decide(source, date(tc.late), signal, "", Check{}); got.State != Late || got.Reason != ReasonOld {
			t.Errorf("%s on %s, loaded %s: %s %s, want LATE %s", tc.source, tc.late, tc.loaded, got.State, got.Reason, ReasonOld)
		}
	}
	covered := 14
	for _, source := range Sources() {
		if source.Limit != nil {
			covered--
		}
	}
	if covered != 0 {
		t.Errorf("%d sources with a limit are not in this table", -covered)
	}
}

func TestTheDecemberFlagIsLateInJanuary(t *testing.T) {
	signal := Signal{Served: true, Edition: "2026-12", EditionOn: date("2026-12-01")}
	for day, want := range map[string]State{"2026-12-31": Healthy, "2027-01-04": Healthy, "2027-01-05": Late, "2027-01-06": Late} {
		if got := Decide(byID(t, EnergyFlag), date(day), signal, Answered, Check{}); got.State != want {
			t.Errorf("on %s: %s %s, want %s", day, got.State, got.Reason, want)
		}
	}
	// Two months behind is late from the first day.
	if got := Decide(byID(t, EnergyFlag), date("2027-02-01"), signal, Answered, Check{}); got.State != Late {
		t.Errorf("two months behind: %s", got.State)
	}
	// The flag of the next month is loaded before the month starts.
	signal.EditionOn = date("2027-01-01")
	if got := Decide(byID(t, EnergyFlag), date("2026-12-30"), signal, Answered, Check{}); got.State != Healthy {
		t.Errorf("the flag of the next month: %s", got.State)
	}
}

// Around a holiday ANP publishes on the next Tuesday, and between Christmas and New
// Year nobody has to publish anything.
func TestHolidaysAreNotAProblemOfTheSource(t *testing.T) {
	survey, registry := byID(t, Survey), byID(t, Registry)
	for _, tc := range []struct {
		name   string
		source Source
		loaded string
		day    string
		want   State
	}{
		{"the Tuesday after a holiday", survey, "2026-10-31", "2026-11-10", Healthy},
		{"the week of 19 December until New Year", survey, "2026-12-19", "2027-01-01", Healthy},
		{"and the four working days before Christmas plus seven", survey, "2026-12-19", "2027-01-08", Healthy},
		{"and not for ever", survey, "2026-12-19", "2027-01-09", Late},
		{"a file that did not change since before Christmas", registry, "2026-12-23", "2027-01-11", Healthy},
		{"nor since then", registry, "2026-12-23", "2027-01-12", Late},
		{"carnival, from Saturday to Ash Wednesday", registry, "2027-02-05", "2027-02-11", Healthy},
		{"the pause of a year ago does not count twice", registry, "2027-01-02", "2027-01-12", Healthy},
		{"thirty days without a new week", survey, "2026-10-24", "2026-11-23", Late},
	} {
		if got := Decide(tc.source, date(tc.day), Signal{Served: true, EditionOn: date(tc.loaded)}, Answered, Check{}); got.State != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got.State, tc.want)
		}
	}
	// The energy flag and the other sources have no such pause.
	if got := Decide(byID(t, Enforcement), date("2027-01-10"), Signal{Served: true, EditionOn: date("2026-11-10")}, Answered, Check{}); got.State != Late {
		t.Errorf("a pause for a source without one: %s", got.State)
	}
}

func TestTheFirstReasonThatAppliesDecides(t *testing.T) {
	source, day := byID(t, Survey), date("2026-11-26")
	old := Signal{Served: true, EditionOn: date("2026-10-10"), Held: []string{"price-jump", "row-drop"}}
	silent := Check{On: date("2026-11-25"), FailedDays: 2, Failure: ReasonSilent}
	for _, tc := range []struct {
		name   string
		signal Signal
		answer string
		before Check
		state  State
		reason string
	}{
		{"held before everything", old, ReasonNoWeeks, silent, Held, "price-jump"},
		{"changed before late", Signal{Served: true, EditionOn: old.EditionOn}, ReasonNoWeeks, Check{}, Changed, ReasonNoWeeks},
		{"unreachable before late", Signal{Served: true, EditionOn: old.EditionOn}, ReasonSilent, silent, Unreachable, ReasonSilent},
		{"late before a note", Signal{Served: true, EditionOn: old.EditionOn, Note: ReasonSecond}, Answered, Check{}, Late, ReasonOld},
		{"the age before another reason to be late", Signal{Served: true, EditionOn: old.EditionOn, Old: ReasonNotChecked}, Answered, Check{}, Late, ReasonOld},
		{"a note alone", Signal{Served: true, EditionOn: day, Note: ReasonSecond}, Answered, Check{}, Healthy, ReasonSecond},
		{"nothing at all", Signal{Served: true, EditionOn: day}, Answered, Check{}, Healthy, ""},
		{"never loaded", Signal{}, Answered, Check{}, Late, ReasonNever},
	} {
		got := Decide(source, day, tc.signal, tc.answer, tc.before)
		if got.State != tc.state || got.Reason != tc.reason {
			t.Errorf("%s: %s %q, want %s %q", tc.name, got.State, got.Reason, tc.state, tc.reason)
		}
	}
}

func TestASourceThatIsOffSaysSo(t *testing.T) {
	quality, day := byID(t, Quality), date("2026-12-25")
	for _, tc := range []struct {
		name   string
		signal Signal
		state  State
		reason string
	}{
		{"off with nothing shown", Signal{Off: true}, Off, ReasonOff},
		{"off with old data shown", Signal{Off: true, Served: true, EditionOn: date("2026-08-31")}, Late, ReasonImportOff},
		{"off with data that is still young", Signal{Off: true, Served: true, EditionOn: date("2026-11-30")}, Healthy, ReasonImportOff},
		{"off with data without a date", Signal{Off: true, Served: true}, Late, ReasonImportOff},
		{"on with old data", Signal{Served: true, EditionOn: date("2026-08-31")}, Late, ReasonOld},
		{"on and never loaded", Signal{}, Late, ReasonNever},
	} {
		// What was answered before the switch went off does not count any more.
		before := Check{On: date("2026-12-24"), Answer: ReasonForm, FailedDays: 5, Failure: ReasonSilent}
		if !tc.signal.Off {
			before = Check{}
		}
		if got := Decide(quality, day, tc.signal, "", before); got.State != tc.state || got.Reason != tc.reason || got.FailedDays != 0 {
			t.Errorf("%s: %s %q with %d failed days, want %s %q", tc.name, got.State, got.Reason, got.FailedDays, tc.state, tc.reason)
		}
	}
	for _, id := range []string{Gazette, ForumNews} {
		if got := Decide(byID(t, id), day, Signal{Off: true}, "", Check{}); got.State != Off {
			t.Errorf("%s: %s, want OFF", id, got.State)
		}
	}
}

// One bad day is not told, and it neither ends nor starts another reason.
func TestOnlyTheThirdDayWithoutAnAnswerCounts(t *testing.T) {
	source := byID(t, Tolls)
	signal := Signal{Served: true, EditionOn: date("2026-12-21")}
	before := Decide(source, date("2026-12-26"), signal, Answered, Check{})
	for i, tc := range []struct {
		answer string
		state  State
		reason string
		failed int
		since  string
	}{
		{ReasonSilent, Healthy, "", 1, "2026-12-26"},
		{ReasonGone, Healthy, "", 2, "2026-12-26"},
		{ReasonGone, Unreachable, ReasonGone, 3, "2026-12-29"},
		{ReasonGone, Unreachable, ReasonGone, 4, "2026-12-29"},
		{Answered, Healthy, "", 0, "2026-12-31"},
		{ReasonForm, Changed, ReasonForm, 0, "2027-01-01"},
		{ReasonSilent, Changed, ReasonForm, 1, "2027-01-01"},
		{Answered, Healthy, "", 0, "2027-01-03"},
	} {
		day := date("2026-12-27").AddDate(0, 0, i)
		got := Decide(source, day, signal, tc.answer, before)
		if got.State != tc.state || got.Reason != tc.reason || got.FailedDays != tc.failed || !got.Since.Equal(date(tc.since)) {
			t.Errorf("%s: %s %q, %d failed, since %s; want %s %q, %d, %s", day.Format(time.DateOnly), got.State, got.Reason,
				got.FailedDays, got.Since.Format(time.DateOnly), tc.state, tc.reason, tc.failed, tc.since)
		}
		before = got
	}
}

func TestANewerEditionIsLate(t *testing.T) {
	charging := byID(t, Charging)
	if got := Decide(charging, date("2026-12-25"), Signal{Served: true, EditionOn: date("2026-11-10")}, ReasonNewer, Check{}); got.State != Late || got.Reason != ReasonNewer {
		t.Errorf("charging: %s %q, want LATE newer-edition", got.State, got.Reason)
	}
	// ANP publishes in the morning and the import runs at night, so a week that the
	// page lists counts on the second day.
	survey, signal := byID(t, Survey), Signal{Served: true, EditionOn: date("2026-11-14")}
	first := Decide(survey, date("2026-11-20"), signal, ReasonNewer, Check{On: date("2026-11-19"), Answer: Answered})
	if first.State != Healthy {
		t.Errorf("the day of the publication: %s %q", first.State, first.Reason)
	}
	if second := Decide(survey, date("2026-11-21"), signal, ReasonNewer, first); second.State != Late || second.Reason != ReasonNewer {
		t.Errorf("the day after: %s %q", second.State, second.Reason)
	}
}

func TestAReasonToBeLateBeforeTheLimit(t *testing.T) {
	signal := Signal{Served: true, EditionOn: date("2026-09-28"), Old: ReasonDiesel}
	if got := Decide(byID(t, Freight), date("2026-12-25"), signal, Answered, Check{}); got.State != Late || got.Reason != ReasonDiesel {
		t.Errorf("%s %q, want LATE diesel-moved", got.State, got.Reason)
	}
}

// Everything but a healthy source and what somebody switched off.
func TestWhichSourcesNeedAPerson(t *testing.T) {
	for _, tc := range []struct {
		state  State
		reason string
		want   bool
	}{
		{Held, "price-jump", true}, {Changed, ReasonForm, true}, {Unreachable, ReasonGone, true},
		{Late, ReasonOld, true}, {Late, ReasonNever, true},
		{Late, ReasonImportOff, false}, {Healthy, ReasonImportOff, false},
		{Healthy, "", false}, {Healthy, ReasonSecond, false}, {Off, ReasonOff, false},
	} {
		if got := NeedsPerson(Check{State: tc.state, Reason: tc.reason}); got != tc.want {
			t.Errorf("%s %q needs a person: %v, want %v", tc.state, tc.reason, got, tc.want)
		}
	}
}
