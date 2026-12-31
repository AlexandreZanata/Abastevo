package application_test

import (
	"errors"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Money.lean.
func TestLeanEmp6HeldCost(t *testing.T) {
	type in struct {
		Revision, Seen            int64
		Resolved, Own, Late, Same bool
		Blocked, Reason           string
		Choice                    app.DecisionKind
	}
	const item, another = "a0000000-0000-4000-8000-000000000601", "a0000000-0000-4000-8000-000000000602"
	leancontract.Replay(t, "emp6/held-cost", func(c in) string {
		view := app.View{ReviewItemID: item, Revision: c.Revision, Own: c.Own, Blocked: c.Blocked, State: app.Open}
		if c.Late {
			view.State = app.Expired
		}
		if c.Resolved {
			view.State, view.Resolution = app.Accepted, &protocol.ReviewResolution{}
		}
		input := app.DecisionInput{OperationID: another, ReviewItemID: item, ExpectedRevision: c.Seen,
			Decision: c.Choice, Reason: c.Reason}
		if !c.Same {
			input.ReviewItemID = another
		}
		command, err := app.NewDecision(input)
		if err == nil {
			var valid app.DecisionInput
			if valid, err = command.Snapshot(); err == nil {
				err = app.Decide(view, valid)
			}
		}
		switch {
		case err == nil && c.Choice == app.Accept:
			return "ACCEPTED"
		case err == nil:
			return "REFUSED"
		case errors.Is(err, app.ErrUnacceptable):
			return "UNACCEPTABLE"
		case errors.Is(err, review.ErrConflict):
			return "CONFLICT"
		case errors.Is(err, review.ErrSelfApproval):
			return "SELF_APPROVAL"
		case errors.Is(err, review.ErrReasonRequired):
			return "REASON_REQUIRED"
		case errors.Is(err, review.ErrInvalid):
			return "INVALID"
		}
		return err.Error()
	})
}
