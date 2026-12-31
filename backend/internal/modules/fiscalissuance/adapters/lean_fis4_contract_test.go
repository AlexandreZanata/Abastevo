package adapters

import (
	"context"
	"errors"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Replays contracts/lean Fis4Operations.lean with the limits of the product and reads that cannot wait.
func TestLeanFis4ReadSlots(t *testing.T) {
	type in struct{ Asks []string }
	type out struct {
		Answers []string `json:"answers"`
		Held    int      `json:"held"`
	}
	leancontract.Replay(t, "fis4/read-slots", func(c in) out {
		slots, got := NewReadSlots(), out{}
		for i, ask := range c.Asks {
			company := ask[1:]
			switch {
			case ask[0] == '+':
				err := slots.enter(context.Background(), company, 0, i%2 == 0)
				switch {
				case err == nil:
					got.Answers = append(got.Answers, "in")
				case errors.Is(err, app.ErrBusy):
					got.Answers = append(got.Answers, "busy")
				default:
					t.Fatal("unexpected answer", err)
				}
			case slots.held[company] > 0:
				slots.leave(company)
				got.Answers = append(got.Answers, "out")
			default:
				got.Answers = append(got.Answers, "none")
			}
		}
		if slots.waiting != 0 {
			t.Fatal("a refused read still waits")
		}
		got.Held = slots.total
		return got
	})
}

type countedExchange struct{ lookups, submissions int }

func (c *countedExchange) ExchangeDPS(_ context.Context, _ []byte, lookup bool) (dispatch.State, []byte) {
	if lookup {
		c.lookups++
	} else {
		c.submissions++
	}
	return dispatch.Matched, []byte("answer")
}

// B-BR-FIS-243: a lookup asks for the access that a suspended or unpaid company keeps, every other step for the one
// that it loses, and a lookup cannot submit. Which company has each access is read in the database, in a test there.
func TestLeanFis4LookupAuthority(t *testing.T) {
	lookup, write := journalPolicy(true), journalPolicy(false)
	if lookup.Effect != access.ReduceAccess || write.Effect != access.OperationalWrite {
		t.Error("unexpected access", lookup.Effect, write.Effect)
	}
	lookup.Effect = write.Effect
	if lookup != write || !write.Fresh {
		t.Error("a lookup differs in more than its access", lookup, write)
	}
	real := &countedExchange{}
	only := lookupExchange{real}
	if state, answer := only.ExchangeDPS(context.Background(), []byte("signed"), false); state != dispatch.Uncertain ||
		answer != nil || real.submissions+real.lookups != 0 {
		t.Error("a lookup submitted", state, *real)
	}
	if state, _ := only.ExchangeDPS(context.Background(), []byte("signed"), true); state != dispatch.Matched ||
		real.lookups != 1 || real.submissions != 0 {
		t.Error("a lookup was not made", state, *real)
	}
}
