package archive

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-FIS-252 and 253. The state and the last day of each question, without a hold and with one.
func TestLeanContractRetention(t *testing.T) {
	type out struct{ Free, Held []string }
	leancontract.Replay(t, "fis3/retention", func(c struct {
		Starts, Days []string
		Terms        []Term
	}) out {
		ask := func(held bool) (all []string) {
			for i, start := range c.Starts {
				r, err := Decide(start, c.Days[i], c.Terms[i], held)
				if err != nil {
					if !errors.Is(err, ErrInvalid) || r != (Retention{}) {
						t.Errorf("%s with a term of %d: %+v, %v", start, c.Terms[i], r, err)
					}
					all = append(all, "")
					continue
				}
				all = append(all, string(r.State)+" "+r.Until)
			}
			return all
		}
		return out{ask(false), ask(true)}
	})
}

func TestLeanContractLegalHold(t *testing.T) {
	type out struct {
		Revision int
		Held     bool
		Error    string
	}
	leancontract.Replay(t, "fis3/legal-hold", func(c struct {
		Current, Expected int
		Action            Action
		Reason            Reason
	}) out {
		next, err := Next(c.Current, c.Expected, c.Action, c.Reason)
		switch {
		case errors.Is(err, ErrInvalid):
			return out{Revision: next, Error: "INVALID"}
		case errors.Is(err, ErrStale):
			return out{Revision: next, Error: "STALE"}
		case err != nil:
			t.Fatal(err)
		}
		return out{next, HeldAt(next), ""}
	})
}
