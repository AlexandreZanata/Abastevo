package application_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	fueling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

var receivedAt = time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)

func id(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

func pointer[T any](v T) *T { return &v }

func openView() app.View {
	return app.View{ReviewItemID: id(1), OperationID: id(2), OperationType: fueling.OperationType, PayloadDigest: "sha256:" + strings.Repeat("a", 64), Code: syncapp.LateHeldCode, State: app.Open, Revision: 1,
		ReceivedAt: receivedAt, ExpiresAt: receivedAt.Add(60 * 24 * time.Hour), Declared: orgtime.Declaration{OccurredAt: receivedAt.Add(-time.Hour), EntryZone: "America/Cuiaba", DeviceOffsetSeconds: -14400},
		AssetID: id(3), AssetLabel: "Synthetic truck", Author: app.Person{EmployeeID: id(4), Name: "Synthetic driver"}, Cost: app.Cost{EntityID: id(5), Quantity: pointer(int64(48_000)), Paid: pointer(int64(29_520))}}
}

func decisionOf(t *testing.T, kind app.DecisionKind, reason string) app.DecisionInput {
	t.Helper()
	command, err := app.NewDecision(app.DecisionInput{OperationID: id(9), ReviewItemID: id(1), ExpectedRevision: 1, Decision: kind, Reason: reason})
	if err != nil {
		t.Fatal(err)
	}
	v, err := command.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// B-BR-EMP-637: revision, then author, then what can still be stored. A
// refusal is always admitted to somebody else.
func TestDecideFollowsTheItemBeforeTheReviewer(t *testing.T) {
	accept, refuse := decisionOf(t, app.Accept, ""), decisionOf(t, app.Refuse, "Synthetic")
	for name, c := range map[string]struct {
		edit           func(*app.View)
		accept, refuse error
	}{
		"open":                 {func(*app.View) {}, nil, nil},
		"expired is decidable": {func(v *app.View) { v.State = app.Expired }, nil, nil},
		"own":                  {func(v *app.View) { v.Own = true }, review.ErrSelfApproval, review.ErrSelfApproval},
		"own and blocked":      {func(v *app.View) { v.Own, v.Blocked = true, app.BlockedReading }, review.ErrSelfApproval, review.ErrSelfApproval},
		"blocked":              {func(v *app.View) { v.Blocked = app.BlockedIdentity }, app.ErrUnacceptable, nil},
		"resolved and own":     {func(v *app.View) { v.Revision, v.Own = 2, true }, review.ErrConflict, review.ErrConflict},
		"another item":         {func(v *app.View) { v.ReviewItemID = id(8) }, review.ErrConflict, review.ErrConflict},
	} {
		v := openView()
		c.edit(&v)
		if err := app.Decide(v, accept); !errors.Is(err, c.accept) {
			t.Errorf("%s: accept %v", name, err)
		}
		if err := app.Decide(v, refuse); !errors.Is(err, c.refuse) {
			t.Errorf("%s: refuse %v", name, err)
		}
	}
	if !errors.Is(app.ErrUnacceptable, review.ErrConflict) {
		t.Fatal("a blocked acceptance is not a conflict")
	}
}

func TestDecisionCommandBoundsAndDigest(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*app.DecisionInput)
		want error
	}{
		"refusal without reason": {func(v *app.DecisionInput) { v.Decision = app.Refuse }, review.ErrReasonRequired},
		"blank reason":           {func(v *app.DecisionInput) { v.Reason = "  " }, review.ErrInvalid},
		"control character":      {func(v *app.DecisionInput) { v.Reason = "a\nb" }, review.ErrInvalid},
		"long reason":            {func(v *app.DecisionInput) { v.Reason = strings.Repeat("é", review.MaxReasonScalars+1) }, review.ErrInvalid},
		"unknown decision":       {func(v *app.DecisionInput) { v.Decision = "APPROVE" }, review.ErrInvalid},
		"no revision":            {func(v *app.DecisionInput) { v.ExpectedRevision = 0 }, review.ErrInvalid},
		"upper case identifier":  {func(v *app.DecisionInput) { v.OperationID = strings.ToUpper("a0000000-0000-4000-8000-000000000001") }, review.ErrInvalid},
	} {
		in := app.DecisionInput{OperationID: id(9), ReviewItemID: id(1), ExpectedRevision: 1, Decision: app.Accept}
		c.edit(&in)
		if _, err := app.NewDecision(in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	var none app.Decision
	if _, err := none.Snapshot(); !errors.Is(err, app.ErrUnavailable) {
		t.Fatal("an unvalidated command is readable")
	}
	scope := func(n int) kernel.OrgScope {
		org, err := kernel.ParseOrgID(id(n))
		if err != nil {
			t.Fatal(err)
		}
		v, err := kernel.NewOrgScope(org)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	command, err := app.NewDecision(app.DecisionInput{OperationID: id(9), ReviewItemID: id(1), ExpectedRevision: 1, Decision: app.Accept})
	if err != nil {
		t.Fatal(err)
	}
	digests := map[string]bool{command.Digest(scope(20), app.Fuelings): true, command.Digest(scope(20), app.Expenses): true, command.Digest(scope(21), app.Fuelings): true}
	if len(digests) != 3 || digests[""] || none.Digest(scope(20), app.Fuelings) != "" {
		t.Fatal("the digest does not bind the organization and the queue")
	}
}

func TestViewProjectionRefusesAnInconsistentItem(t *testing.T) {
	resolved := func(outcome string, revision *int64) app.View {
		v := openView()
		reason := ""
		if outcome == protocol.ReviewRefused {
			reason = "Synthetic"
		}
		r, err := protocol.NewReviewResolution(protocol.ReviewResolutionSnapshot{OperationID: v.OperationID, PayloadDigest: v.PayloadDigest, ReviewItemID: v.ReviewItemID, ResolutionID: id(9), ReviewRevision: 2,
			Outcome: outcome, Reason: reason, ResolvedAt: orgtime.FormatInstant(receivedAt.Add(time.Hour)), EntityRevision: revision})
		if err != nil {
			t.Fatal(err)
		}
		v.Revision, v.Resolution, v.State = 2, &r, map[string]string{protocol.ReviewAccepted: app.Accepted, protocol.ReviewRefused: app.Refused}[outcome]
		return v
	}
	for _, v := range []app.View{openView(), resolved(protocol.ReviewAccepted, pointer(int64(1))), resolved(protocol.ReviewRefused, nil)} {
		if err := v.Validate(app.Fuelings); err != nil {
			t.Fatal(v.State, err)
		}
		if v.Validate(app.Expenses) == nil {
			t.Fatal("a fueling is valid in the expense queue")
		}
	}
	for name, edit := range map[string]func(*app.View){
		"code of a change":       func(v *app.View) { v.Code = app.StaleRevision },
		"unknown block":          func(v *app.View) { v.Blocked = "SOMETHING" },
		"change not blocked":     func(v *app.View) { v.OperationType, v.Code = fueling.CancelOperation, app.PeriodLocked },
		"submission as a change": func(v *app.View) { v.Blocked = app.BlockedChange },
		"missing vehicle":        func(v *app.View) { v.AssetLabel = "" },
		"resolved but open":      func(v *app.View) { v.State = app.Accepted },
		"no window":              func(v *app.View) { v.ExpiresAt = v.ReceivedAt },
	} {
		v := openView()
		edit(&v)
		if v.Validate(app.Fuelings) == nil {
			t.Errorf("%s is valid", name)
		}
	}
	other := resolved(protocol.ReviewAccepted, pointer(int64(2)))
	if other.Validate(app.Fuelings) == nil {
		t.Fatal("an accepted cost has another first revision")
	}
}

// Each queue keeps the review permission of the record it holds, and no view
// or command prints its content.
func TestQueuesKeepTheirPolicyAndStayPrivate(t *testing.T) {
	for _, write := range []bool{false, true} {
		step := expense.ReviewRead
		if write {
			step = expense.ReviewDecide
		}
		if app.Fuelings.Policy(write) != fueling.ReviewPolicy(write) || app.Expenses.Policy(write) != expense.ReviewPolicy(step) || app.Kind("OTHER").Policy(write).Permission != "" {
			t.Fatal("queue policy drift")
		}
	}
	v := openView()
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		if text := fmt.Sprintf(format, v) + fmt.Sprintf(format, v.Cost) + fmt.Sprintf(format, v.Author); strings.Contains(text, "Synthetic") || strings.Contains(text, "29520") {
			t.Fatal("a held cost prints its content", format)
		}
	}
	current := syncapp.Outcome{Result: protocol.AcceptedForReview, Code: app.PermissionChanged, ReviewItemID: id(1)}
	if !app.CurrentHold(current) {
		t.Fatal("a changed right is not a current hold")
	}
	for _, edit := range []func(*syncapp.Outcome){func(v *syncapp.Outcome) { v.Code = syncapp.LateHeldCode }, func(v *syncapp.Outcome) { v.EntityRevision = pointer(int64(1)) }, func(v *syncapp.Outcome) { v.ReviewItemID = "" }, func(v *syncapp.Outcome) { v.Result = protocol.Accepted }} {
		other := current
		edit(&other)
		if app.CurrentHold(other) {
			t.Fatal("another outcome is a current hold", other.Code)
		}
	}
}
