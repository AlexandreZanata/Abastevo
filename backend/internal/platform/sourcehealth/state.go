package sourcehealth

import "time"

// State is how a source is on one day.
type State string

// The states, from the one that a person must see first. Off stands apart.
const (
	Held        State = "HELD"
	Changed     State = "CHANGED"
	Unreachable State = "UNREACHABLE"
	Late        State = "LATE"
	Healthy     State = "HEALTHY"
	Off         State = "OFF"
)

// Codes of the reasons that the rule gives by itself.
const (
	ReasonOff          = "switched-off"
	ReasonImportOff    = "import-off"
	ReasonNever        = "never-loaded"
	ReasonOld          = "older-than-limit"
	ReasonNotChecked   = "not-checked"
	ReasonDiesel       = "diesel-moved"
	ReasonNewer        = "newer-edition"
	ReasonSecond       = "known-second-address"
	ReasonMoved        = "moved-away"
	ReasonForm         = "other-form"
	ReasonNoWeeks      = "no-week-links"
	ReasonUnknownPlace = "unknown-address"
	ReasonAlerts       = "unreadable-alerts"
	ReasonGone         = "address-gone"
	ReasonSilent       = "not-answering"
	ReasonNotRecorded  = "not-recorded"
	// Answered says that the source answered as expected.
	Answered = "ok"
)

// Signal is what the database and the files of this release say about a source.
type Signal struct {
	// Off says that nothing renews the source, because its switch is off.
	Off bool
	// Served says that people see something of the source.
	Served bool
	// Held has the codes of what waits for a decision.
	Held []string
	// Edition names the newest good edition, and EditionOn is the day from which its
	// age is counted. Zero means that nothing was ever loaded.
	Edition   string
	EditionOn time.Time
	// Old is a reason to call the data old before its limit.
	Old string
	// Note is a reason worth showing although the source is healthy.
	Note string
	// Detail is what a person needs beside the reason: codes, days and counts only.
	Detail string
	// At are the known addresses of a source that has more than one, the likeliest
	// first. A day after one without an answer asks the next.
	At []string
}

// Check is the row of one source and one day.
type Check struct {
	Source    string
	On        time.Time
	State     State
	Reason    string
	Since     time.Time
	Edition   string
	EditionOn time.Time
	Detail    string
	// Answer is the last answer that said something: Answered or a code. A request
	// without an answer keeps it, so one bad day does not end or repeat an alert.
	Answer string
	// Failure is why the request of this day got no answer, and FailedDays counts
	// the checks in a row without one.
	Failure    string
	FailedDays int
	CheckedAt  time.Time
}

// NeedsPerson tells whether somebody has to act on a source: the alert and the
// count of the first screen agree on it (B-BR-HEALTH-09 and 10). What somebody
// switched off is a decision, not a problem.
func NeedsPerson(check Check) bool {
	return check.State != Healthy && check.State != Off && check.Reason != ReasonImportOff
}

// silentDays is how many checks in a row may stay without an answer before
// somebody hears about it.
const silentDays = 3

// Decide gives the state of a source on a day (B-BR-HEALTH-02 to 05). answer is what
// the request of the day said, empty when none was made, and before is the newest
// check of an earlier day.
func Decide(source Source, day time.Time, signal Signal, answer string, before Check) Check {
	check := Check{Source: source.ID, On: day, Edition: signal.Edition, EditionOn: signal.EditionOn, Detail: signal.Detail}
	switch {
	case signal.Off:
		// Nothing was asked, and what was answered before says nothing about today.
	case load().reasons[answer].State == Unreachable:
		check.Failure, check.FailedDays, check.Answer = answer, before.FailedDays+1, before.Answer
	default:
		check.Answer = answer
	}
	check.State, check.Reason = judge(source, day, signal, check, before)
	check.Since = day
	if before.State == check.State && before.Reason == check.Reason {
		check.Since = before.Since
	}
	return check
}

func judge(source Source, day time.Time, signal Signal, check, before Check) (State, string) {
	old := source.Limit != nil && source.Limit.passed(signal.EditionOn, day)
	switch {
	case len(signal.Held) > 0:
		return Held, signal.Held[0]
	case signal.Off && !signal.Served:
		return Off, ReasonOff
	case signal.Off && old:
		return Late, ReasonImportOff
	case signal.Off:
		return Healthy, ReasonImportOff
	case load().reasons[check.Answer].State == Changed:
		return Changed, check.Answer
	case check.FailedDays >= silentDays:
		return Unreachable, check.Failure
	case source.Limit != nil && signal.EditionOn.IsZero():
		return Late, ReasonNever
	case old:
		return Late, ReasonOld
	case signal.Old != "":
		return Late, signal.Old
	case check.Answer == ReasonNewer && newerCounts(source, signal, check, before):
		return Late, ReasonNewer
	}
	return Healthy, signal.Note
}

// newerCounts tells whether a newer edition is more than the news of this morning. On
// a day without an answer only what was told before goes on, while nothing was loaded.
func newerCounts(source Source, signal Signal, check, before Check) bool {
	if check.FailedDays > 0 {
		return before.Reason == ReasonNewer && signal.EditionOn.Equal(before.EditionOn)
	}
	return !source.NewerOnSecondDay || before.Answer == ReasonNewer
}

// passed tells whether data of a day is too old. Data without a day always is.
func (l Limit) passed(from, day time.Time) bool {
	if l.MonthDay > 0 {
		month := day.AddDate(0, 0, 1-day.Day())
		if day.Day() < l.MonthDay {
			month = month.AddDate(0, -1, 0)
		}
		return from.Before(month)
	}
	age := 0
	for next := from.AddDate(0, 0, 1); !next.After(day); next = next.AddDate(0, 0, 1) {
		if l.YearEndPause && yearEnd(next) {
			continue
		}
		if age++; age > l.Days {
			return true
		}
	}
	return false
}

// yearEnd are the days from Christmas Eve to New Year.
func yearEnd(day time.Time) bool {
	return day.Month() == time.December && day.Day() >= 24 || day.YearDay() == 1
}
