package domain

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Connector.lean. Records and instants are numbers there and
// zero is a malformed one.

func emp6ID(n int) string {
	if n == 0 {
		return "not-an-identifier"
	}
	return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n)
}

func emp6Refusal(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrDenied):
		return "DENIED"
	case errors.Is(err, ErrNotReady):
		return "NOT_READY"
	case errors.Is(err, ErrConflict):
		return "CONFLICT"
	case errors.Is(err, ErrInvalid):
		return "INVALID"
	}
	return err.Error()
}

func TestLeanEmp6ConnectionState(t *testing.T) {
	leancontract.Replay(t, "emp6/connection-state",
		func(c struct{ From, To State }) bool { return c.From.Allows(c.To) })
}

func TestLeanEmp6ConnectionApproval(t *testing.T) {
	type in struct {
		Known, Credential bool
		Revision, Bytes   int64
		Items             int32
		Kind, Asked       Kind
		Resource, Record  int
		Decision          string
		Ready, Now        int64
		RequireReady      bool `json:"require_ready"`
	}
	at := func(n int64) time.Time {
		if n == 0 {
			return time.Time{}
		}
		return time.Unix(n, 0)
	}
	record := func(n int) string {
		if n == 0 {
			return ""
		}
		return emp6ID(n)
	}
	leancontract.Replay(t, "emp6/connection-approval", func(c in) string {
		approval := Approval{ID: emp6ID(0), Provider: "synthetic-provider", Resource: record(c.Resource),
			Revision: c.Revision, Kind: c.Kind,
			Decision: c.Decision, MaxBytes: c.Bytes, MaxItems: c.Items, ReadyAt: at(c.Ready)}
		if c.Known {
			approval.ID = emp6ID(9)
		}
		if c.Credential {
			reference, err := NewCredentialRef(emp6ID(10))
			if err != nil {
				t.Fatal(err)
			}
			approval.Credential = reference
		}
		return emp6Refusal(approval.Check(c.Asked, record(c.Record), at(c.Now), c.RequireReady))
	})
}

func TestLeanEmp6CardStatement(t *testing.T) {
	type row struct {
		Source   int
		Fueling  *int
		Instant  int
		Currency string
		Amount   *int64
	}
	type in struct {
		InBudget bool `json:"in_budget"`
		Header   bool
		Most     int32
		Rows     []row
	}
	type out struct {
		Answer string
		Lines  []row
	}
	at := func(n int) time.Time { return time.Date(2026, 11, 15, 15, 47, n, 0, time.UTC) }
	leancontract.Replay(t, "emp6/card-statement", func(c in) out {
		header := "transaction_id,fueling_id,occurred_at,currency,paid_centavos"
		if !c.Header {
			header = "transaction_id,fueling_id,occurred_at,paid_centavos,currency"
		}
		lines := []string{header}
		for _, r := range c.Rows {
			fueling, instant, amount := "", "2026-11-15 15:47", "45.67"
			if r.Fueling != nil {
				fueling = emp6ID(*r.Fueling)
			}
			if r.Instant != 0 {
				instant = at(r.Instant).Format(time.RFC3339Nano)
			}
			if r.Amount != nil {
				amount = fmt.Sprint(*r.Amount)
			}
			lines = append(lines, strings.Join([]string{emp6ID(r.Source), fueling, instant, r.Currency, amount}, ","))
		}
		raw := strings.Join(lines, "\n") + "\n"
		budget := int64(len(raw))
		if !c.InBudget {
			budget--
		}
		read, err := ReadFuelCardStatement(raw, budget, c.Most)
		answer := out{Answer: emp6Refusal(err)}
		for i, line := range read {
			stated := c.Rows[i]
			if line.SourceID != emp6ID(stated.Source) || !line.OccurredAt.Equal(at(stated.Instant)) ||
				(stated.Fueling == nil) != (line.FuelingID == "") || stated.Fueling != nil &&
				line.FuelingID != emp6ID(*stated.Fueling) {
				t.Errorf("line %d changed: %+v", i, line)
			}
			stated.Amount = &line.PaidCentavos
			answer.Lines = append(answer.Lines, stated)
		}
		return answer
	})
}
