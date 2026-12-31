package application_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	amend "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgamend/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	reviewapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	period "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain/period"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// emp3Person reads the identities of the models: accounts are 1xx,
// memberships 2xx and employee records 3xx.
func emp3Person(keys []int) app.Person {
	var out app.Person
	for _, k := range keys {
		switch k / 100 {
		case 1:
			out.AccountID = id(k)
		case 2:
			out.MembershipID = id(k)
		default:
			out.Employees = append(out.Employees, id(k))
		}
	}
	return out
}

type emp3ReviewOrder struct {
	Kind              string
	Actor             []int
	Expected          int64
	Completed, Reason bool
	Locked            bool
}

// B-BR-EMP-343 to 345, 347, 359, 361, 363, 365 and 366: every order on every
// standing of a trip. The calls are in the order of ReviewStore and Submit. Each case runs in an open month and once
// more in a reopened one: both take the same orders.
func TestLeanContractEmp3TripReview(t *testing.T) {
	type in struct {
		Author, Driver []int
		Others         [][]int
		Orders         []emp3ReviewOrder
	}
	type out struct {
		Answers           []string
		State             string
		Latest, Effective int64
		Open              bool
	}
	names := map[error]string{nil: "", app.ErrSubmitPending: "SUBMIT_PENDING", app.ErrSubmitStale: "STALE_REVISION",
		review.ErrForbidden: "FORBIDDEN", review.ErrReasonRequired: "REASON_REQUIRED", period.ErrReasonRequired: "REASON_REQUIRED",
		review.ErrSelfApproval: "SELF_APPROVAL", review.ErrConflict: "CONFLICT", amend.ErrConflict: "CONFLICT",
		review.ErrInvalidTransition: "INVALID_TRANSITION", app.ErrPeriodLocked: "PERIOD_LOCKED", amend.ErrPeriodLocked: "PERIOD_LOCKED",
		amend.ErrNotApproved: "NOT_APPROVED", amend.ErrAmendmentPending: "AMENDMENT_PENDING"}
	at := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	run := func(c in, writable reviewapp.PeriodFact) out {
		author, driver := emp3Person(c.Author), emp3Person(c.Driver)
		var others []app.Person
		for _, o := range c.Others {
			others = append(others, emp3Person(o))
		}
		var stored []app.ReviewEntry
		writers := map[int64]app.Person{}
		apply := func(o emp3ReviewOrder) error {
			r, err := app.TripRevisions(stored)
			if err != nil {
				t.Fatalf("%+v: the history cannot be read: %v", c, err)
			}
			actor, reason := emp3Person(o.Actor), ""
			if o.Reason {
				reason = "Reason"
			}
			fact := writable
			if o.Locked {
				fact = periodFact(period.Locked, 2)
			}
			locks, err := fact.Amendment()
			if err != nil {
				t.Fatal(err)
			}
			var added []review.Entry
			switch o.Kind {
			case "SUBMIT":
				standing := trip.Completed
				if !o.Completed {
					standing = trip.InProgress
				}
				kind, err := app.SubmitKind(standing, r, o.Expected)
				if err != nil {
					return err
				}
				entry, err := app.SubmitEntry(r, kind, o.Expected, actor, author)
				if err != nil {
					return err
				}
				added = append(added, entry)
			case "AMEND":
				command, err := app.NewAmendmentCommand(app.AmendmentInput{OperationID: id(50), TripID: id(51), ExpectedRevision: o.Expected,
					Reason: reason, End: &app.Correction{Kind: meter.Odometer, Value: 1000}})
				if err != nil {
					return err
				}
				decision, err := app.ProposeAmendment(r, id(51), fact.Day, locks, command, actor.AccountID, at)
				if err != nil {
					return err
				}
				if decision.Effective != r.Effective() || decision.Voided {
					t.Errorf("%+v: a proposal changed what counts: %+v", c, decision)
				}
				added = append(added, review.Entry{Kind: app.Amend, Revision: decision.Revision, State: review.Submitted, Reason: reason})
				writers[decision.Revision] = actor
			default:
				command, err := app.NewDecisionCommand(app.DecisionInput{OperationID: id(50), TripID: id(51), ExpectedRevision: o.Expected,
					Decision: review.Kind(o.Kind), Reason: reason})
				if err != nil {
					return err
				}
				input, err := command.Snapshot()
				if err != nil {
					t.Fatal(err)
				}
				var writer *app.Person
				if opened, ok := r.Amendment(); ok {
					person := writers[opened.Revision]
					writer = &person
				}
				if added, err = app.DecideRevision(r, input, actor, author, driver, writer, others...); err != nil {
					return err
				}
				if err := app.DecisionPeriod(fact.Day, fact); err != nil {
					return err
				}
				if writer != nil {
					result := added[len(added)-1].State
					resolved, err := app.ResolveAmendment(r, id(51), fact.Day, locks, result, at)
					if err != nil {
						return err
					}
					if (resolved.Effective == r.Latest()) != (result == review.Approved) {
						t.Errorf("%+v: %s made revision %d count", c, result, resolved.Effective)
					}
				}
			}
			for _, e := range added {
				stored = append(stored, app.ReviewEntry{Sequence: int64(len(stored) + 1), Kind: e.Kind, Revision: e.Revision, State: e.State,
					Reason: e.Reason, ActorMembershipID: id(60), ActorEmployeeID: id(61), OperationID: id(50), RecordedAt: at})
			}
			return nil
		}
		answers := []string{}
		for _, o := range c.Orders {
			before := len(stored)
			err := apply(o)
			name, ok := names[err]
			if !ok {
				t.Fatalf("a refusal that the model does not know: %v", err)
			}
			if err != nil && len(stored) != before {
				t.Errorf("%+v: a refused order changed the history", c)
			}
			answers = append(answers, name)
		}
		r, err := app.TripRevisions(stored)
		if err != nil {
			t.Fatalf("%+v: the history cannot be read: %v", c, err)
		}
		return out{Answers: answers, State: string(r.State()), Latest: r.Latest(), Effective: r.Effective(), Open: r.FieldOpen()}
	}
	leancontract.Replay(t, "emp3/trip-review", func(c in) out {
		got := run(c, periodFact(period.Open, 1))
		if again := run(c, periodFact(period.Reopened, 3)); !reflect.DeepEqual(got, again) {
			t.Errorf("%+v: a reopened month answers %+v, an open one %+v", c, again, got)
		}
		return got
	})
}

// B-BR-EMP-367: a correction that was refused or returned stays out of every later revision, also of the one that is
// approved after it. Asking the earlier revision does not show this: a later correction never counts there anyway.
func TestEmp3ARefusedCorrectionNeverReachesALaterRevision(t *testing.T) {
	first, last, refused, corrected := int64(184_320_000), int64(184_610_000), int64(184_600_000), int64(184_330_000)
	record := app.Record{ReadingValue: &first, Finish: &app.FinishRecord{ReadingValue: &last}}
	amendments := []app.AmendmentRecord{{Revision: 2, Base: 1, Intent: amend.IntentAmend,
		End: &app.CorrectionRecord{From: last, To: refused}},
		{Revision: 3, Base: 1, Intent: amend.IntentAmend,
			Start: &app.CorrectionRecord{From: first, To: corrected}}}
	open := func(revision int64) app.ReviewEntry { return step(review.Open, revision, review.InReview, "") }
	amended3 := amended2
	amended3.Revision = 3
	for _, c := range []struct {
		result app.ReviewEntry
		end    int64
	}{
		{step(review.Reject, 2, review.Rejected, "Reason"), last},
		{step(review.Return, 2, review.Returned, "Reason"), last},
		{step(review.Approve, 2, review.Approved, ""), refused},
	} {
		r := mustRevisions(t, history(submitted1, opened1, approved1, amended2, open(2), c.result,
			amended3, open(3), step(review.Approve, 3, review.Approved, "")))
		if r.Effective() != 3 {
			t.Fatalf("%s: revision %d counts", c.result.State, r.Effective())
		}
		start, end := app.Values(record, amendments, r, 3)
		if *start != corrected || *end != c.end {
			t.Errorf("%s: revision 3 reads %d to %d, want %d to %d", c.result.State, *start, *end, corrected, c.end)
		}
	}
}

// B-BR-EMP-312, 315, 321, 342 and 391: no trip operation carries an attachment. One that does is refused, so that a
// photo is never dropped in silence by an operation that the server accepts.
func TestEmp3NoTripOperationCarriesAnAttachment(t *testing.T) {
	attach := func(e, _ map[string]any) {
		e["attachments"] = []any{map[string]any{"id": id(90), "sha256": strings.Repeat("a", 64),
			"bytes": 10, "mime": "image/jpeg"}}
	}
	reason := map[string]any{"reason": "Reason"}
	startOf := func(op protocol.Operation) error { _, err := app.ParseStart(op); return err }
	finishOf := func(op protocol.Operation) error { _, err := app.ParseFinish(op); return err }
	eventOf := func(op protocol.Operation) error { _, err := app.ParseEvent(op); return err }
	submitOf := func(op protocol.Operation) error { _, err := app.ParseSubmit(op); return err }
	stepOf := func(op protocol.Operation) error { _, err := app.ParseTransition(op); return err }
	type change = func(envelope, payload map[string]any)
	for name, c := range map[string]struct {
		build func(change) protocol.Operation
		parse func(protocol.Operation) error
		want  error
	}{
		"start":  {func(x change) protocol.Operation { return start(t, x) }, startOf, app.ErrUnsupported},
		"finish": {func(x change) protocol.Operation { return finish(t, x) }, finishOf, app.ErrUnsupported},
		"event":  {func(x change) protocol.Operation { return event(t, "STOP", nil, x) }, eventOf, app.ErrUnsupported},
		"submit": {func(x change) protocol.Operation { return submission(t, x) }, submitOf, app.ErrMalformed},
		"pause": {func(x change) protocol.Operation { return lifecycleOp(t, app.PauseOperationType, 1, reason, x) },
			stepOf, app.ErrUnsupported},
		"cancel": {func(x change) protocol.Operation { return lifecycleOp(t, app.CancelOperationType, 1, reason, x) },
			stepOf, app.ErrUnsupported},
	} {
		if err := c.parse(c.build(nil)); err != nil {
			t.Errorf("%s without an attachment: %v", name, err)
		}
		if err := c.parse(c.build(attach)); !errors.Is(err, c.want) {
			t.Errorf("%s with an attachment: got %v, want %v", name, err, c.want)
		}
	}
}
