package domain_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Review.lean.

// leanRuns is a text in runs, such as [["LETTER", 280]].
type leanRuns [][2]any

func (runs leanRuns) text(t *testing.T) string {
	t.Helper()
	marks := map[string]string{"LETTER": "a", "WIDE": "漢", "SPACE": " ", "CONTROL": "\n", "BROKEN": "\xff"}
	var text strings.Builder
	for _, run := range runs {
		mark, known := marks[run[0].(string)]
		if !known {
			t.Fatalf("unknown mark %v", run)
		}
		text.WriteString(strings.Repeat(mark, int(run[1].(float64))))
	}
	return text.String()
}

// leanPerson numbers the identifiers; zero is the identifier of nobody.
type leanPerson struct{ Accounts, Memberships, Employees []int64 }

func (p leanPerson) identity() review.Identity {
	ids := func(numbers []int64) (list []string) {
		for _, n := range numbers {
			if n == 0 {
				list = append(list, "00000000-0000-0000-0000-000000000000")
			} else {
				list = append(list, uuid(n))
			}
		}
		return list
	}
	return review.Identity{Accounts: ids(p.Accounts), Memberships: ids(p.Memberships), Employees: ids(p.Employees)}
}

func leanReviewCode(t *testing.T, err error) string {
	t.Helper()
	for known, code := range map[error]string{review.ErrInvalid: "INVALID", review.ErrReasonRequired: "REASON_REQUIRED",
		review.ErrForbidden: "FORBIDDEN", review.ErrSelfApproval: "SELF_APPROVAL", review.ErrConflict: "CONFLICT",
		review.ErrInvalidTransition: "INVALID_TRANSITION"} {
		if errors.Is(err, known) {
			return code
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return ""
}

func TestLeanEmp1Review(t *testing.T) {
	type in struct {
		Path          []review.Kind
		Kind          review.Kind
		Revision      int64
		Reason        leanRuns
		Actor, Author leanPerson
		Beneficiary   *leanPerson
		Permitted     bool
	}
	type out struct {
		Error    string
		State    review.State
		Revision int64
		History  []string
	}
	leancontract.Replay(t, "emp1/review", func(c in) out {
		current := review.NewDraft()
		for _, kind := range c.Path {
			reason := ""
			if kind.ReasonPolicy() == review.ReasonRequired {
				reason = "aaa"
			}
			current = apply(t, current, kind, reason)
		}
		before := current.History()
		facts := review.Facts{Actor: c.Actor.identity(), Author: c.Author.identity(), Permitted: c.Permitted}
		if c.Beneficiary != nil {
			beneficiary := c.Beneficiary.identity()
			facts.Beneficiary = &beneficiary
		}
		reason := c.Reason.text(t)
		next, err := current.Apply(review.Command{Kind: c.Kind, Revision: c.Revision, Reason: reason}, facts)
		if fmt.Sprint(before) != fmt.Sprint(current.History()) {
			t.Errorf("%+v changed the case it was applied to", c)
		}
		if err != nil {
			return out{Error: leanReviewCode(t, err), History: []string{}}
		}
		answer := out{State: next.State(), Revision: next.Revision(), History: []string{}}
		history := next.History()
		for _, e := range history {
			answer.History = append(answer.History, fmt.Sprintf("%s %d %s %d", e.Kind, e.Revision, e.State,
				len([]rune(e.Reason))))
		}
		if history[len(history)-1].Reason != reason {
			t.Errorf("%+v did not keep the reason as it was written", c)
		}
		return answer
	})
}

func TestLeanEmp1ReviewReplay(t *testing.T) {
	type in struct {
		History []struct {
			Kind     review.Kind
			Revision int64
			State    review.State
			Reason   leanRuns
		}
	}
	type out struct {
		Valid    bool
		State    review.State
		Revision int64
	}
	leancontract.Replay(t, "emp1/review-replay", func(c in) out {
		var history []review.Entry
		for _, e := range c.History {
			history = append(history, review.Entry{Kind: e.Kind, Revision: e.Revision, State: e.State, Reason: e.Reason.text(t)})
		}
		got, err := review.Replay(history)
		if err != nil {
			return out{}
		}
		return out{Valid: true, State: got.State(), Revision: got.Revision()}
	})
}

func TestLeanEmp1ReviewShown(t *testing.T) {
	type in struct {
		Server  review.State
		Waiting review.Kind
	}
	type out struct {
		Valid, Confirmed, Ready bool
		State                   review.State
		Basis                   review.Basis
	}
	leancontract.Replay(t, "emp1/review-shown", func(c in) out {
		var server *review.State
		var waiting *review.Kind
		if c.Server != "" {
			server = &c.Server
		}
		if c.Waiting != "" {
			waiting = &c.Waiting
		}
		shown, err := review.Present(server, waiting)
		if err != nil {
			return out{}
		}
		basis, err := shown.State.Basis()
		if err != nil {
			t.Fatal(err)
		}
		return out{Valid: true, State: shown.State, Confirmed: shown.ServerConfirmed, Ready: shown.ReadyToSend, Basis: basis}
	})
}
