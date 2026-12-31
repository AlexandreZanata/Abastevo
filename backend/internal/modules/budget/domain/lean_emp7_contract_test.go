package domain_test

import (
	"fmt"
	"strings"
	"testing"

	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp7Overrun.lean.

func TestLeanContractEmp7OverrunRule(t *testing.T) {
	leancontract.Replay(t, "emp7/overrun-rule", func(c budget.OverrunRule) bool { return c.Validate() == nil })
}

func TestLeanContractEmp7OverrunCovers(t *testing.T) {
	type in struct {
		Allowed bool
		Maximum int64
		Over    []int64
	}
	leancontract.Replay(t, "emp7/overrun-covers", func(c in) bool {
		lines := []budget.LineOverrun{}
		for _, over := range c.Over {
			lines = append(lines, budget.LineOverrun{Over: over})
		}
		return budget.OverrunRule{Allowed: c.Allowed, Maximum: c.Maximum}.Covers(lines)
	})
}

func TestLeanContractEmp7OverrunException(t *testing.T) {
	type in struct {
		Revision int64
		Reason   int
		Lines    []struct {
			Line int
			Over int64
		}
	}
	leancontract.Replay(t, "emp7/overrun-exception", func(c in) bool {
		exception := budget.Exception{PolicyRevision: c.Revision, Reason: strings.Repeat("a", c.Reason)}
		for _, line := range c.Lines {
			id := "line"
			if line.Line != 0 {
				id = fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", line.Line)
			}
			exception.Lines = append(exception.Lines, budget.LineOverrun{LineID: id, Over: line.Over})
		}
		return exception.Validate() == nil
	})
}
