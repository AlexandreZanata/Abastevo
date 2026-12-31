package dispatch

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Replays contracts/lean Fis4Operations.lean: what is left to do after a submission.
func TestLeanFis4LookupOnly(t *testing.T) {
	type in struct {
		Stage          State
		Checks, Waited int
	}
	type out struct {
		Sent bool     `json:"sent"`
		Next string   `json:"next"`
		To   []string `json:"to"`
	}
	at := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	leancontract.Replay(t, "fis4/lookup-only", func(c in) out {
		got := out{Sent: c.Stage.Sent(), Next: "refused", To: []string{}}
		if action, err := Next(c.Stage, c.Checks, at, at.Add(time.Duration(c.Waited)*time.Second)); err == nil {
			got.Next = string(action)
		}
		for _, to := range []State{Reserved, Signing, Signed, Sending, Checking, Uncertain, Matched, Rejected,
			Review, Abandoned} {
			if CanAppend(c.Stage, to, c.Checks) {
				got.To = append(got.To, string(to))
			}
		}
		return got
	})
}
