package modulehealth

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

// IsBlind reports whether a look itself failed and left the check blind
// (B-BR-MODULE-10).
func IsBlind(look Level) bool {
	return look == Unknown
}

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
)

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
