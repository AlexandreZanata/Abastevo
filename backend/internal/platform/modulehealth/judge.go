package modulehealth

import "time"

// Level is how bad a look at a module was. The rules below are proved in
// contracts/lean/Abastevo/Rules/ModuleHealth.lean and replayed by a test.
type Level string

// The levels, from the best to the worst.
const (
	Healthy  Level = "HEALTHY"
	Degraded Level = "DEGRADED"
	Broken   Level = "BROKEN"
	// Unknown says that the look itself failed: it neither opens nor closes.
	Unknown Level = "UNKNOWN"
)

func (l Level) rank() int {
	switch l {
	case Broken:
		return 2
	case Degraded:
		return 1
	default:
		return 0
	}
}

// Answers is what a module answered in a window. Answered includes the failed
// and the slow ones; a deliberate refusal is not in it.
type Answers struct {
	Answered int64 `json:"answered"`
	Failed   int64 `json:"failed"`
	Slow     int64 `json:"slow"`
}

// JudgeAnswers tells a broken module from bad luck (B-BR-MODULE-03). Few people
// use some modules, so three failures out of three are enough, and one or two
// never are.
func JudgeAnswers(a Answers) Level {
	switch {
	case a.Failed >= 3 && a.Failed == a.Answered, a.Failed >= 5 && a.Answered <= a.Failed*5:
		return Broken
	case a.Failed >= 3 && a.Answered <= a.Failed*50, a.Slow >= 5 && a.Answered <= a.Slow*4:
		return Degraded
	default:
		return Healthy
	}
}

// Event is what a look changed.
type Event string

// The events of an incident.
const (
	Nothing Event = ""
	Opened  Event = "OPENED"
	Worse   Event = "WORSE"
	Closed  Event = "CLOSED"
)

const (
	cleanToClose = 3
	streakCap    = 1000
	// blindToTell is how many looks in a row must fail before a person hears of it.
	blindToTell = 3
	// blindPace is the longest wait of a check that a person knows is blind. Its own
	// interval counts when that is shorter: the urgent ones stay urgent. A daily
	// question that always runs out of time must not run every five minutes
	// (B-BR-MODULE-05).
	blindPace = time.Hour
)

// nextBlind counts the looks in a row that failed (B-BR-MODULE-10).
func nextBlind(blind int32, look Level) int32 {
	if look != Unknown {
		return 0
	}
	return min(blind+1, streakCap)
}

// pace is the time until the next look: short while something is wrong or was
// not answered, to confirm it or to see it end, and up to an hour again once the
// blind check was told.
func pace(every time.Duration, bad int32, open bool, blind int32) time.Duration {
	switch {
	case blind >= blindToTell:
		return min(every, blindPace)
	case blind > 0, bad > 0, open:
		return min(every, Interval)
	default:
		return every
	}
}

// Watch is the memory of one signal of one module between two looks.
type Watch struct {
	Open  bool  `json:"open"`
	Level Level `json:"level"`
	Bad   int32 `json:"bad"`
	Clean int32 `json:"clean"`
}

// Next takes one look (B-BR-MODULE-04). An incident opens after confirm bad looks
// in a row, is told once, only gets worse while it is open and ends after three
// clean looks.
func (w Watch) Next(look Level, confirm int32) (Watch, Event) {
	switch look {
	case Healthy:
		clean := min(w.Clean+1, streakCap)
		if w.Open && clean >= cleanToClose {
			return Watch{Level: Healthy, Clean: clean}, Closed
		}
		return Watch{Open: w.Open, Level: w.Level, Clean: clean}, Nothing
	case Degraded, Broken:
		bad := min(w.Bad+1, streakCap)
		switch {
		case w.Open && w.Level.rank() < look.rank():
			return Watch{Open: true, Level: look, Bad: bad}, Worse
		case w.Open:
			return Watch{Open: true, Level: w.Level, Bad: bad}, Nothing
		case bad >= confirm:
			return Watch{Open: true, Level: look, Bad: bad}, Opened
		default:
			return Watch{Level: Healthy, Bad: bad}, Nothing
		}
	default:
		return w, Nothing
	}
}
