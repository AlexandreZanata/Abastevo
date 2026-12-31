package cash

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanAccount struct {
	Kind            string  `json:"kind"`
	Corrected       bool    `json:"corrected"`
	CustomerReturns bool    `json:"customer_returns"`
	N               []int64 `json:"n"`
}

func (a leanAccount) account() Account {
	return Account{Kind: a.Kind, Face: a.N[0], Paid: a.N[1], Revision: a.N[2], Unmatched: a.N[3], Corrected: a.Corrected,
		Adjustments: a.N[4], Current: a.N[5], CustomerReturns: a.CustomerReturns, ActiveWriteOffs: a.N[6]}
}

// The model numbers the digests; zero is a malformed one.
func leanDigest(n int) string {
	if n == 0 {
		return ""
	}
	text := strconv.FormatInt(int64(n), 16)
	return strings.Repeat("0", 64-len(text)) + text
}

type leanEvent struct {
	Kind      string  `json:"kind"`
	Method    string  `json:"method"`
	Direction string  `json:"direction"`
	Digest    int     `json:"digest"`
	Matched   bool    `json:"matched"`
	Reversed  bool    `json:"reversed"`
	Reason    string  `json:"reason"`
	N         []int64 `json:"n"`
}

func (e *leanEvent) event() *Event {
	if e == nil {
		return nil
	}
	return &Event{Kind: e.Kind, Method: e.Method, Direction: e.Direction, Digest: leanDigest(e.Digest), Matched: e.Matched,
		Reversed: e.Reversed, Amount: e.N[0], Total: e.N[1],
		Components: Components{Principal: e.N[2], Interest: e.N[3], Discount: e.N[4], Fee: e.N[5], Reason: e.Reason}}
}

type leanCommand struct {
	Kind      string     `json:"kind"`
	Method    string     `json:"method"`
	Direction string     `json:"direction"`
	Digest    int        `json:"digest"`
	N         []int64    `json:"n"`
	Original  *leanEvent `json:"original"`
}

func (c leanCommand) command() Command {
	return Command{Kind: c.Kind, Method: c.Method, Direction: c.Direction, Digest: leanDigest(c.Digest), Amount: c.N[0],
		Revision: c.N[1], Total: c.N[2], Original: c.Original.event()}
}

type leanAnswer struct {
	Refused string     `json:"refused"`
	Event   *leanEvent `json:"event"`
}

func leanRefusal(t *testing.T, err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrReference):
		return "reference"
	case errors.Is(err, ErrInvalid):
		return "invalid"
	case errors.Is(err, ErrConflict):
		return "conflict"
	case errors.Is(err, ErrUnavailable):
		return "unavailable"
	}
	t.Fatalf("unknown refusal: %v", err)
	return ""
}

func leanAnswered(t *testing.T, e Event, err error) leanAnswer {
	if err != nil {
		if e != (Event{}) {
			t.Errorf("a refusal answered an event")
		}
		return leanAnswer{Refused: leanRefusal(t, err)}
	}
	digest := int64(0)
	if e.Digest != "" {
		digest, _ = strconv.ParseInt(e.Digest, 16, 64)
	}
	c := e.Components
	return leanAnswer{Event: &leanEvent{Kind: e.Kind, Method: e.Method, Direction: e.Direction,
		Digest: int(digest), Matched: e.Matched,
		Reversed: e.Reversed, Reason: c.Reason, N: []int64{e.Amount, e.Total, c.Principal, c.Interest, c.Discount, c.Fee}}}
}

func TestLeanContractFis1Position(t *testing.T) {
	type out struct {
		Refused          string
		N                []int64
		Direction, State string
	}
	leancontract.Replay(t, "fis1/cash-position", func(a leanAccount) out {
		p, err := a.account().Position()
		return out{leanRefusal(t, err), []int64{p.Due, p.Balance}, p.Direction, p.State}
	})
}

func TestLeanContractFis1Apply(t *testing.T) {
	type in struct {
		Account leanAccount
		Command leanCommand
	}
	for _, model := range []string{"fis1/cash-payment", "fis1/cash-link"} {
		leancontract.Replay(t, model, func(c in) leanAnswer {
			e, err := Apply(c.Account.account(), c.Command.command())
			return leanAnswered(t, e, err)
		})
	}
}

func TestLeanContractFis1WriteOff(t *testing.T) {
	type in struct {
		Account          leanAccount
		Amount, Revision int64
		Reason           string
	}
	leancontract.Replay(t, "fis1/cash-write-off", func(c in) leanAnswer {
		e, err := c.Account.account().WriteOff(c.Amount, c.Reason, c.Revision)
		return leanAnswered(t, e, err)
	})
}

func TestLeanContractFis1Settle(t *testing.T) {
	type in struct {
		Account         leanAccount
		N               []int64
		Reason          string
		Total, Revision int64
	}
	leancontract.Replay(t, "fis1/cash-components", func(c in) leanAnswer {
		parts := Components{Principal: c.N[0], Interest: c.N[1], Discount: c.N[2], Fee: c.N[3], Reason: c.Reason}
		e, err := c.Account.account().Settle(parts, leanDigest(7), "PIX", c.Total, c.Revision)
		return leanAnswered(t, e, err)
	})
}

func TestLeanContractFis1Allocate(t *testing.T) {
	type in struct {
		Total, Allocated  int64
		Direction, Method string
		Event             *leanEvent
	}
	type out struct {
		Refused   string
		Allocated int64
	}
	leancontract.Replay(t, "fis1/cash-allocate", func(c in) out {
		n, err := Transfer{Total: c.Total, Allocated: c.Allocated, Direction: c.Direction,
			Method: c.Method}.Allocate(*c.Event.event())
		return out{leanRefusal(t, err), n}
	})
}

func TestLeanContractFis1Plan(t *testing.T) {
	type row struct {
		Entry, Original int
		Account         leanAccount
		Command         leanCommand
	}
	type out struct {
		Refused   string
		Revisions []int64
		Events    []*leanEvent
	}
	name := func(n int) string {
		if n == 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	leancontract.Replay(t, "fis1/cash-plan", func(rows []row) out {
		batch := make([]Observation, len(rows))
		for i, r := range rows {
			batch[i] = Observation{EntryID: name(r.Entry), OriginalID: name(r.Original), Account: r.Account.account(),
				Command: r.Command.command()}
		}
		plan, err := PlanMatches(batch)
		got := out{leanRefusal(t, err), []int64{}, []*leanEvent{}}
		for _, one := range plan {
			got.Revisions = append(got.Revisions, one.Revision)
			got.Events = append(got.Events, leanAnswered(t, one.Event, nil).Event)
		}
		return got
	})
}
