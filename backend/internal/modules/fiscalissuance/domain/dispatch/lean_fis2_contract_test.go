package dispatch

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The order is the one of the model, so the lists compare directly.
var leanStages = []State{Reserved, Signing, Signed, Sending, Checking, Uncertain, Matched, Rejected, Review, Abandoned}

func TestLeanFis2JournalStep(t *testing.T) {
	type in struct {
		From   State
		Checks int
	}
	type out struct {
		To           []State
		Closed, Sent bool
	}
	leancontract.Replay(t, "fis2/journal-step", func(c in) out {
		got := out{To: []State{}, Closed: c.From.Closed(), Sent: c.From.Sent()}
		for _, to := range leanStages {
			if CanAppend(c.From, to, c.Checks) {
				got.To = append(got.To, to)
			}
		}
		return got
	})
}

func TestLeanFis2JournalNext(t *testing.T) {
	type in struct {
		Stage   State
		Checks  int
		At, Now int64
	}
	leancontract.Replay(t, "fis2/journal-next", func(c in) Action {
		action, err := Next(c.Stage, c.Checks, time.Unix(c.At, 0), time.Unix(c.Now, 0))
		if err != nil {
			return ""
		}
		return action
	})
}
