//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/jackc/pgx/v5"
)

const eventLedger = `SELECT coalesce(sum(revenue-cost-expense+quantity_after+value_after),0)::int+count(*)::int*1000000 FROM org_fiscal_entries WHERE org_id=$1`

// B-BR-FIS-209. A document whose sale no longer agrees with its issuer
// must not produce a new event, even under a valid prior approval.
func TestFiscalEventRequiresSellingEstablishment(t *testing.T) {
	c := newEventCase(t)
	ctx, d := t.Context(), c.document(t, "55")
	r := eventEnd(event.Cancel)
	a := c.approve(t, d, r, "")
	branch := c.x.branch(t, c.entity, previewBranch)
	// Simulate a damaged default in this disposable database.
	tag, err := c.x.f.Admin.Exec(ctx, "UPDATE org_fiscal_default_establishments SET establishment_id=$2 WHERE org_id=$1 AND establishment_id=$3",
		c.p.Scope.OrgID().String(), branch, c.site)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("simulate conflicting establishment", err)
	}
	if raw, err := c.w.Preview(ctx, c.p, a, r); !errors.Is(err, app.ErrMissing) || len(raw) != 0 {
		t.Error("preview accepted another establishment", err)
	}
	if replay, err := c.w.Reserve(ctx, c.p, a, r); !errors.Is(err, app.ErrMissing) || replay {
		t.Error("reservation accepted another establishment", err)
	}
	c.stored(t, [3]int{})
}

// B-BR-FIS-215 to 219 and 221. One cancellation from its preview to the link
// with the return that the ledger recorded.
func TestFiscalEventCancellation(t *testing.T) {
	c := newEventCase(t)
	ctx, d := t.Context(), c.document(t, "55")
	invoice := journalSteps(t, c.x, "org_fiscal_nfe_steps", d.id)
	ledger := c.count(t, eventLedger)
	r := eventEnd(event.Cancel)
	a := c.approve(t, d, r, "")
	c.stored(t, [3]int{})
	outside := fiscalFacts(t, c.x.f.Admin, false)
	if replay, err := c.w.Reserve(ctx, c.p, a, r); err != nil || replay {
		t.Fatal("reservation", err)
	}
	// The lost reply to a reservation finds the same attempt, also when the
	// facts changed meanwhile. Another content under the same id is refused.
	c.facts = func(fiscal.EventRequest) fiscal.EventFacts { return fiscal.EventFacts{} }
	if replay, err := c.other.Reserve(ctx, c.p, a, r); err != nil || !replay {
		t.Fatal("replayed reservation", replay, err)
	}
	c.facts = eventFacts
	changed := r
	changed.Reason += " outra vez"
	if _, err := c.w.Reserve(ctx, c.p, a, changed); !errors.Is(err, app.ErrConflict) {
		t.Fatal("reservation id reused with other content", err)
	}
	c.stored(t, [3]int{1, 1, 1})
	id := a.OperationID
	c.progress(t, c.w, id, dispatch.Signed)
	if sends, _ := c.authority.calls(); sends != 0 {
		t.Fatal("the signature sent something")
	}
	// Two workers reach the submission together. Only one of them sends.
	start, done := make(chan struct{}), make(chan struct{}, 2)
	for _, w := range []fiscal.EventWorker{c.w, c.other} {
		go func() {
			<-start
			_, _ = w.Advance(ctx, c.p, id)
			done <- struct{}{}
		}()
	}
	close(start)
	<-done
	<-done
	got := c.progress(t, c.other, id, dispatch.Matched)
	if got.Checks != 0 || got.Revision != 5 || c.progress(t, c.w, id, dispatch.Matched) != got {
		t.Fatal("registered event moved again", got)
	}
	if h := journalSteps(t, c.x, "org_fiscal_event_steps", id); h != "RESERVED0 SIGNING0 SIGNED0 SENDING0 MATCHED0" {
		t.Fatal("event history", h)
	}
	replies, err := c.w.Replies(ctx, c.p, id)
	if err != nil || len(replies) != 1 || replies[0].Lookup || !slices.Equal(replies[0].Codes, []string{"128", "135"}) || replies[0].At.IsZero() {
		t.Fatal("event replies", replies, err)
	}
	if open, more, err := c.w.Open(ctx, c.p); err != nil || more || len(open) != 0 {
		t.Fatal("a closed event is still open", open, err)
	}
	// The document has ended. No other event of any kind follows.
	for _, next := range []fiscal.EventRequest{eventEnd(event.Cancel), eventLetter(1, eventLetterField)} {
		if _, err := c.w.Preview(ctx, c.p, fiscal.EventApproval{DocumentID: d.id}, next); !errors.Is(err, app.ErrConflict) {
			t.Fatal("event after the cancellation", next.Sequence, err)
		}
	}

	// No return exists yet, and the event itself moved nothing.
	link := func(operation, entry string) (string, bool, error) {
		cmd := fiscal.EventReturn{CommandID: onboardingID(t), OperationID: operation, EntryID: entry}
		replay, err := c.w.LinkReturn(ctx, c.p, cmd)
		return cmd.CommandID, replay, err
	}
	if _, _, err := link(id, d.sale); !errors.Is(err, app.ErrConflict) {
		t.Fatal("a sale was linked as its own return", err)
	}
	if c.count(t, eventLedger) != ledger || journalSteps(t, c.x, "org_fiscal_nfe_steps", d.id) != invoice {
		t.Fatal("the event changed the ledger or the invoice")
	}
	sameFacts(t, "a cancellation", outside, fiscalFacts(t, c.x.f.Admin, false)) // BR-FIS-011
	back := c.returned(t, d.sale)
	second := c.document(t, "55")
	strange := c.returned(t, second.sale)
	ledger, outside = c.count(t, eventLedger), fiscalFacts(t, c.x.f.Admin, false)
	if _, _, err := link(id, strange); !errors.Is(err, app.ErrConflict) {
		t.Fatal("the return of another sale was linked", err)
	}
	command, replay, err := link(id, back)
	if err != nil || replay {
		t.Fatal("link the return", err)
	}
	if replay, err := c.other.LinkReturn(ctx, c.p, fiscal.EventReturn{CommandID: command, OperationID: id, EntryID: back}); err != nil || !replay {
		t.Fatal("replayed link", replay, err)
	}
	if _, _, err := link(id, back); !errors.Is(err, app.ErrConflict) {
		t.Fatal("linked twice", err)
	}
	if c.count(t, eventLedger) != ledger || c.count(t, "SELECT count(*) FROM org_fiscal_event_returns WHERE org_id=$1") != 1 || journalAudits(t, c.x, "fiscal.event.return_linked") != 1 {
		t.Fatal("the link moved money, stock or wrote twice")
	}
	sameFacts(t, "a link to the return", outside, fiscalFacts(t, c.x.f.Admin, false))
	if sends, lookups := c.authority.calls(); sends != 1 || lookups != 0 {
		t.Fatal("unexpected traffic", sends, lookups)
	}
}

func (c *eventCase) returned(t *testing.T, sale string) string {
	t.Helper()
	id := onboardingID(t)
	c.x.call(t, c.x.owner, fiscalPost, map[string]any{"schema_version": 1, "operation_id": id, "kind": "RETURN", "original_id": sale}, 200, "", "")
	return id
}

// B-BR-FIS-219 and 221. A lost reply never leads to another submission, and
// the return waits for the registration.
func TestFiscalEventLostReply(t *testing.T) {
	c := newEventCase(t)
	ctx, d := t.Context(), c.document(t, "55")
	id := c.reserve(t, d, eventEnd(event.Cancel), "")
	// BR-FIS-009. The sale is already returned, but an event has no effect
	// before the authority registers it: not reserved, signed or unanswered.
	back := fiscal.EventReturn{CommandID: onboardingID(t), OperationID: id, EntryID: c.returned(t, d.sale)}
	early := func(stage dispatch.State) {
		t.Helper()
		if replay, err := c.w.LinkReturn(ctx, c.p, back); replay || !errors.Is(err, app.ErrConflict) {
			t.Error("the return was linked to an event in", stage, err)
		}
		if code := journalSQL(t, c.w.Store.Pool, c.p, `INSERT INTO org_fiscal_event_returns(org_id,operation_id,actor_membership_id,event_operation_id,event_revision,event_stage,event_checks,entry_id)
			SELECT org_id,operation_id,actor_membership_id,operation_id,revision,stage,checks,$2::uuid FROM org_fiscal_event_steps WHERE operation_id=$1::uuid ORDER BY revision DESC LIMIT 1`, id, back.EntryID); code != "23514" {
			t.Errorf("the database linked an event in %s: %q", stage, code)
		}
	}
	early(dispatch.Reserved)
	c.progress(t, c.w, id, dispatch.Signed)
	early(dispatch.Signed)
	c.authority.set("", true, false)
	got := c.progress(t, c.w, id, dispatch.Uncertain)
	if got.Checks != 0 || c.progress(t, c.other, id, dispatch.Uncertain) != got {
		t.Fatal("looked up too early", got)
	}
	early(dispatch.Uncertain)
	ageEvent(t, c.x, id)
	got = c.progress(t, c.other, id, dispatch.Matched)
	if replay, err := c.w.LinkReturn(ctx, c.p, back); replay || err != nil {
		t.Fatal("the registered event was not linked", err)
	}
	if sends, lookups := c.authority.calls(); got.Checks != 1 || sends != 1 || lookups != 1 {
		t.Fatal("the lookup did not resolve the lost reply", got, sends, lookups)
	}
	replies, err := c.w.Replies(ctx, c.p, id)
	if err != nil || len(replies) != 1 || !replies[0].Lookup || !slices.Equal(replies[0].Codes, []string{"101", "100"}) {
		t.Fatal("lookup reply", replies, err)
	}

	// The process ends after the request left. SENDING is the last record.
	c.authority.set("", false, false)
	d = c.document(t, "55")
	id = c.reserve(t, d, eventEnd(event.Cancel), "")
	c.progress(t, c.w, id, dispatch.Signed)
	crash := c.w
	interrupted, stop := context.WithCancel(ctx)
	crash.Submit = func(call context.Context, body []byte) ([]byte, error) {
		raw, err := c.authority.submit(call, body)
		stop()
		return raw, err
	}
	if _, err := crash.Advance(interrupted, c.p, id); err == nil {
		t.Fatal("an interrupted worker reported a result")
	}
	c.progress(t, c.w, id, dispatch.Sending)
	ageEvent(t, c.x, id)
	c.progress(t, c.w, id, dispatch.Matched)
	if sends, _ := c.authority.calls(); sends != 2 {
		t.Fatal("submitted again after a crash", sends)
	}

	// Nothing arrived. The absence decides nothing, so a person takes over.
	d = c.document(t, "55")
	id = c.reserve(t, d, eventEnd(event.Cancel), "")
	c.progress(t, c.w, id, dispatch.Signed)
	c.authority.set("", false, true)
	c.progress(t, c.w, id, dispatch.Uncertain)
	c.authority.set("", false, false)
	for n := 1; n <= 3; n++ {
		ageEvent(t, c.x, id)
		if got = c.progress(t, c.w, id, dispatch.Uncertain); got.Checks != n {
			t.Fatal("unexpected lookup count", got)
		}
	}
	ageEvent(t, c.x, id)
	c.progress(t, c.w, id, dispatch.Review)
	if got = c.progress(t, c.w, id, dispatch.Review); got.Checks != 3 {
		t.Fatal("review looked up alone", got)
	}
	if open, _, err := c.w.Open(ctx, c.p); err != nil || len(open) != 1 || open[0].OperationID != id || open[0].Kind != event.Cancel || open[0].Stage != dispatch.Review || open[0].DocumentID != d.id {
		t.Fatal("open report", open, err)
	}
	if _, err := c.w.Preview(ctx, c.p, fiscal.EventApproval{DocumentID: d.id, Supersedes: id}, eventEnd(event.Cancel)); !errors.Is(err, app.ErrConflict) {
		t.Fatal("an unresolved event was replaced", err)
	}
	if _, err := c.w.Abandon(ctx, c.p, journalCommand(t, id, "operator_request", got.Revision)); !errors.Is(err, app.ErrConflict) {
		t.Fatal("a sent event was abandoned", err)
	}
	cmd := journalCommand(t, id, "authority_recovered", got.Revision)
	if got, err := c.w.Reopen(ctx, c.p, cmd); err != nil || got.Stage != dispatch.Uncertain || got.Checks != 4 {
		t.Fatal("reopen", got, err)
	}
	if got, err := c.w.Reopen(ctx, c.p, cmd); err != nil || got.Checks != 4 {
		t.Fatal("replayed reopen looked up again", got, err)
	}
	replies, err = c.w.Replies(ctx, c.p, id)
	if sends, lookups := c.authority.calls(); err != nil || sends != 3 || lookups != 6 || len(replies) != 4 {
		t.Fatal("unexpected traffic after review", sends, lookups, len(replies), err)
	}
}

// B-BR-FIS-218 and 219. Only an explicit rejection of our own submission
// allows another attempt, and only when the operator names it.
func TestFiscalEventRefusalAndSuccessor(t *testing.T) {
	c := newEventCase(t)
	ctx, d := t.Context(), c.document(t, "55")
	c.authority.set("501", false, false)
	first := c.reserve(t, d, eventEnd(event.Cancel), "")
	c.progress(t, c.w, first, dispatch.Signed)
	c.progress(t, c.w, first, dispatch.Rejected)
	c.progress(t, c.other, first, dispatch.Rejected)
	c.authority.set("", false, false)
	for _, named := range []string{"", d.id, onboardingID(t)} {
		if _, err := c.w.Preview(ctx, c.p, fiscal.EventApproval{DocumentID: d.id, Supersedes: named}, eventEnd(event.Cancel)); !errors.Is(err, app.ErrConflict) {
			t.Fatal("successor without its refused predecessor", err)
		}
	}
	second := c.register(t, d, eventEnd(event.Cancel), first)
	if c.count(t, "SELECT attempt FROM org_fiscal_event_jobs WHERE org_id=$1 AND prior_operation_id IS NOT NULL") != 2 || second == first {
		t.Fatal("the second attempt is not linked")
	}

	// Late, unlinked and unknown answers wait for a person.
	for _, status := range []string{"155", "136", "999"} {
		d = c.document(t, "55")
		c.authority.set(status, false, false)
		id := c.reserve(t, d, eventEnd(event.Cancel), "")
		c.progress(t, c.w, id, dispatch.Signed)
		c.progress(t, c.w, id, dispatch.Uncertain)
		replies, err := c.w.Replies(ctx, c.p, id)
		if err != nil || len(replies) != 1 || !slices.Equal(replies[0].Codes, []string{"128", status}) {
			t.Fatal("undecided reply", status, replies, err)
		}
		ageEvent(t, c.x, id)
		if got := c.progress(t, c.w, id, dispatch.Uncertain); got.Checks != 1 {
			t.Fatal("an undecided registration was accepted", status, got)
		}
	}
}

// B-BR-FIS-215 and 218. Letters form one history and repeat every field.
func TestFiscalEventLetters(t *testing.T) {
	c := newEventCase(t)
	ctx, d := t.Context(), c.document(t, "55")
	outside := fiscalFacts(t, c.x.f.Admin, false)
	first := c.register(t, d, eventLetter(1, eventLetterField), "")
	sameFacts(t, "a letter", outside, fiscalFacts(t, c.x.f.Admin, false)) // BR-FIS-011
	for name, bad := range map[string]struct {
		r    fiscal.EventRequest
		want error
	}{
		"repeated":   {eventLetter(1, eventLetterField), app.ErrConflict},
		"skipped":    {eventLetter(3, eventLetterField), app.ErrConflict},
		"incomplete": {eventLetter(2, "transp/vol/marca"), app.ErrLegalDenied},
		"forbidden":  {eventLetter(2, eventLetterField, "det/prod/vProd"), app.ErrLegalDenied},
	} {
		if _, err := c.w.Preview(ctx, c.p, fiscal.EventApproval{DocumentID: d.id}, bad.r); !errors.Is(err, bad.want) {
			t.Error(name, err)
		}
	}
	// Two operators approve the second letter at the same time.
	r := eventLetter(2, eventLetterField, "transp/vol/marca")
	left, right := c.approve(t, d, r, ""), c.approve(t, d, r, "")
	done, start := make(chan error, 2), make(chan struct{})
	for _, run := range []struct {
		w fiscal.EventWorker
		a fiscal.EventApproval
	}{{c.w, left}, {c.other, right}} {
		go func() {
			<-start
			_, err := run.w.Reserve(ctx, c.p, run.a, r)
			done <- err
		}()
	}
	close(start)
	one, two := <-done, <-done
	if (one == nil) == (two == nil) || !errors.Is(errors.Join(one, two), app.ErrConflict) {
		t.Fatal("two letters took the same place", one, two)
	}
	c.stored(t, [3]int{2, 6, 2})
	open, _, err := c.w.Open(ctx, c.p)
	if err != nil || len(open) != 1 || open[0].Sequence != 2 {
		t.Fatal("open letter", open, err)
	}
	c.progress(t, c.w, open[0].OperationID, dispatch.Signed)
	c.progress(t, c.w, open[0].OperationID, dispatch.Matched)
	if c.count(t, "SELECT count(*) FROM org_fiscal_event_jobs WHERE org_id=$1 AND sequence=2 AND prior_operation_id='"+first+"'") != 1 {
		t.Fatal("the second letter does not follow the first")
	}
	// An open letter does not consume the short term of a cancellation.
	id := c.reserve(t, d, eventLetter(3, eventLetterField, "transp/vol/marca"), "")
	c.progress(t, c.w, id, dispatch.Signed)
	c.register(t, d, eventEnd(event.Cancel), "")
	if _, err := c.w.Advance(ctx, c.p, id); !errors.Is(err, app.ErrConflict) {
		t.Fatal("a letter was sent for a cancelled document", err)
	}
	if got, err := c.w.Abandon(ctx, c.p, journalCommand(t, id, "operator_request", 3)); err != nil || got.Stage != dispatch.Abandoned {
		t.Fatal("abandon the useless letter", got, err)
	}
	if replay, err := c.w.LinkReturn(ctx, c.p, fiscal.EventReturn{CommandID: onboardingID(t), OperationID: first, EntryID: c.returned(t, d.sale)}); replay || !errors.Is(err, app.ErrConflict) {
		t.Fatal("a letter was linked to a return", err)
	}
	if sends, _ := c.authority.calls(); sends != 3 {
		t.Fatal("unexpected submissions", sends)
	}
}

// B-BR-FIS-215 and 217. Both ends of a consumer invoice share one history.
func TestFiscalEventRetail(t *testing.T) {
	c := newEventCase(t)
	c.retail(nil)
	ctx := t.Context()
	c.register(t, c.document(t, "65"), eventEnd(event.Cancel), "")
	if _, err := c.w.Preview(ctx, c.p, fiscal.EventApproval{DocumentID: c.document(t, "65").id}, eventLetter(1, eventLetterField)); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("a letter for model 65", err)
	}
	d := c.document(t, "65")
	r := eventEnd(event.Replace)
	r.Substitute = eventContingencyKey(t, d.key)
	substitute := eventSubstitute(r.Substitute, r.At)
	refused := func(name string, r fiscal.EventRequest) {
		t.Helper()
		if _, err := c.w.Preview(ctx, c.p, fiscal.EventApproval{DocumentID: d.id}, r); !errors.Is(err, app.ErrLegalDenied) {
			t.Error(name, err)
		}
	}
	refused("no reviewed substitute", r)
	wrong := substitute
	wrong.Substance.TotalCentavos++
	c.retail(&wrong)
	refused("another value", r)
	c.retail(&substitute)
	other := r
	other.Substitute = d.key
	refused("another key", other)
	reviewed := c.facts
	c.facts = func(q fiscal.EventRequest) fiscal.EventFacts {
		f := reviewed(q)
		f.Substitute = &substitute
		return f
	}
	refused("a substitute for an ordinary cancellation", eventEnd(event.Cancel))
	c.facts = reviewed
	outside := fiscalFacts(t, c.x.f.Admin, false)
	id := c.reserve(t, d, r, "")
	c.retail(nil)
	if _, err := c.w.Preview(ctx, c.p, fiscal.EventApproval{DocumentID: d.id}, eventEnd(event.Cancel)); !errors.Is(err, app.ErrConflict) {
		t.Fatal("two ends of one document", err)
	}
	c.retail(&substitute)
	c.progress(t, c.w, id, dispatch.Signed)
	c.progress(t, c.w, id, dispatch.Matched)
	sameFacts(t, "a substitution", outside, fiscalFacts(t, c.x.f.Admin, false)) // BR-FIS-011
	if c.count(t, "SELECT count(DISTINCT lot_no) FROM org_fiscal_event_jobs WHERE org_id=$1 AND model='65'") != 2 {
		t.Fatal("event lots repeated")
	}
}

// B-BR-FIS-217. The decision is taken again at each intent.
func TestFiscalEventAuthority(t *testing.T) {
	c := newEventCase(t)
	ctx, d := t.Context(), c.document(t, "55")
	r := eventEnd(event.Cancel)
	a := c.approve(t, d, r, "")
	for name, change := range map[string]func(*fiscal.EventWorker, *fiscal.EventApproval, *fiscal.EventRequest){
		"self review": func(_ *fiscal.EventWorker, a *fiscal.EventApproval, _ *fiscal.EventRequest) {
			a.ReviewerID = c.p.Actor.AccountID
		},
		"expired": func(_ *fiscal.EventWorker, a *fiscal.EventApproval, _ *fiscal.EventRequest) {
			a.Expires = time.Now().Unix() - 1
		},
		"other bytes": func(_ *fiscal.EventWorker, _ *fiscal.EventApproval, r *fiscal.EventRequest) { r.Reason += "." },
		"future": func(_ *fiscal.EventWorker, _ *fiscal.EventApproval, r *fiscal.EventRequest) {
			r.At = r.At.Add(time.Hour)
		},
		"other leaf": func(w *fiscal.EventWorker, _ *fiscal.EventApproval, _ *fiscal.EventRequest) {
			// It works today, so only the review can refuse it.
			if w.LeafDER = renewedLeaf(eventTestIdentity()); !nfe.CompatibleLeaf55(w.LeafDER, time.Now()) {
				t.Fatal("the renewed certificate must be usable")
			}
		},
		"closed gate": func(w *fiscal.EventWorker, _ *fiscal.EventApproval, _ *fiscal.EventRequest) { w.Gate = nfe.EventGate{} },
		"no policy":   func(w *fiscal.EventWorker, _ *fiscal.EventApproval, _ *fiscal.EventRequest) { w.Policy = nil },
		"no facts":    func(w *fiscal.EventWorker, _ *fiscal.EventApproval, _ *fiscal.EventRequest) { w.Facts = nil },
		"sales are off": func(w *fiscal.EventWorker, _ *fiscal.EventApproval, _ *fiscal.EventRequest) {
			w.Store.BetaWrites = false
		},
		"document denied": func(w *fiscal.EventWorker, _ *fiscal.EventApproval, _ *fiscal.EventRequest) {
			w.Documents.Authorize = nil
		},
	} {
		w, b, q := c.w, a, r
		change(&w, &b, &q)
		if _, err := w.Reserve(ctx, c.p, b, q); !errors.Is(err, app.ErrLegalDenied) {
			t.Error(name, err)
		}
	}
	c.stored(t, [3]int{})
	if _, err := c.w.Reserve(ctx, c.p, a, r); err != nil {
		t.Fatal(err)
	}
	c.progress(t, c.w, a.OperationID, dispatch.Signed)

	// After the signature the goods left, the term closed, or the permission
	// ended. None of them reaches the authority.
	denied := func(name string, w fiscal.EventWorker, p app.Principal) {
		t.Helper()
		if _, err := w.Advance(ctx, p, a.OperationID); !errors.Is(err, app.ErrLegalDenied) {
			t.Error(name, err)
		}
	}
	for name, change := range map[string]func(*fiscal.EventFacts){
		"circulated":     func(f *fiscal.EventFacts) { f.Circulated = event.Yes },
		"unknown answer": func(f *fiscal.EventFacts) { f.Blocked = event.Unknown },
		"receivable":     func(f *fiscal.EventFacts) { f.Receivable = event.Yes },
		"term closed":    func(f *fiscal.EventFacts) { f.Rule.Window = time.Nanosecond },
		"rule ended":     func(f *fiscal.EventFacts) { f.Rule.Until = time.Now().Add(-time.Second) },
	} {
		c.facts = func(r fiscal.EventRequest) fiscal.EventFacts { f := eventFacts(r); change(&f); return f }
		denied(name, c.w, c.p)
	}
	c.facts = eventFacts
	revoked := c.w
	revoked.Authorize = func(_ context.Context, _ pgx.Tx, _ app.Principal, _ fiscal.EventApproval, _ fiscal.EventRequest, action string) error {
		if action == "SUBMIT" {
			return app.ErrLegalDenied
		}
		return nil
	}
	denied("revoked", revoked, c.p)
	another := c.x
	another.owner = c.x.as(t, "OWNER", "ORG")
	_, colleague := previewAuthority(another)
	denied("another member", c.w, colleague)
	if sends, _ := c.authority.calls(); sends != 0 {
		t.Fatal("a refused intent reached the authority")
	}

	// Another company sees nothing.
	_, foreign := previewAuthority(secondCheckoutCompany(t, c.x))
	if _, err := c.w.Advance(ctx, foreign, a.OperationID); !errors.Is(err, app.ErrMissing) {
		t.Fatal("cross-company event", err)
	}
	if _, err := c.w.Preview(ctx, foreign, fiscal.EventApproval{DocumentID: d.id}, r); !errors.Is(err, app.ErrMissing) {
		t.Fatal("cross-company document", err)
	}
	if open, _, err := c.w.Open(ctx, foreign); err != nil || len(open) != 0 {
		t.Fatal("cross-company report", open, err)
	}

	// The only send and an abandonment race for the same revision.
	held, release := make(chan struct{}), make(chan struct{})
	slow := c.w
	slow.Submit = func(call context.Context, body []byte) ([]byte, error) {
		close(held)
		<-release
		return c.authority.submit(call, body)
	}
	sent := make(chan error, 1)
	go func() { _, err := slow.Advance(ctx, c.p, a.OperationID); sent <- err }()
	<-held
	if _, err := c.other.Abandon(ctx, c.p, journalCommand(t, a.OperationID, "operator_request", 3)); !errors.Is(err, app.ErrConflict) {
		t.Error("abandoned while sending", err)
	}
	if got, err := c.other.Advance(ctx, c.p, a.OperationID); err != nil || got.Stage != dispatch.Sending {
		t.Error("a second worker acted on the same send", got, err)
	}
	close(release)
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	c.progress(t, c.w, a.OperationID, dispatch.Matched)
}

func eventSubstitute(key string, at time.Time) event.Original {
	return event.Original{AccessKey: key, Protocol: "151260000099999", IssuedAt: at, AuthorizedAt: at, Authorized: event.Yes, Substance: eventSubstance()}
}

func eventSubstance() event.Substance {
	sale := goods.Snapshot{QuantityMilli: 1250, AmountCentavos: 2561}
	return event.Substance{TotalCentavos: 2561, Recipient: previewBuyer, Items: []event.Item{{SKU: "MESA-01", GTIN: "SEM GTIN", Description: "Mesa & suporte", NCM: "94033000",
		CFOP: "5102", Unit: "M", QuantityMilli: 1250, UnitPrice: sale.UnitPrice(), AmountCentavos: 2561, InTotal: true}}}
}

// eventContingencyKey names an offline document of the same company.
func eventContingencyKey(t *testing.T, key string) string {
	t.Helper()
	for digit := range 10 {
		other := key[:25] + "000000900" + "9" + key[35:43] + strconv.Itoa(digit)
		if _, err := event.ParseKey(other); err == nil {
			return other
		}
	}
	t.Fatal("no check digit")
	return ""
}

// B-BR-FIS-215 and 220. The constraints hold without the worker, and the
// serving login has no access.
func TestFiscalEventStorage(t *testing.T) {
	c := newEventCase(t)
	ctx, d, pending := t.Context(), c.document(t, "55"), c.document(t, "55")
	id := c.reserve(t, d, eventEnd(event.Cancel), "")
	c.progress(t, c.w, id, dispatch.Signed)
	pool, org := c.w.Store.Pool, c.p.Scope.OrgID().String()
	var closed bool
	if err := c.x.f.Admin.QueryRow(ctx, `SELECT bool_and(NOT has_table_privilege($1::name,rel,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
		AND NOT has_any_column_privilege($1::name,rel,'SELECT,INSERT,UPDATE,REFERENCES')) FROM unnest(string_to_array($2::text, ',')::regclass[]) AS t(rel)`,
		c.x.f.Runtime.Config().ConnConfig.User, eventTables).Scan(&closed); err != nil || !closed {
		t.Fatal("the serving login reaches the event journal", err)
	}
	job := func(document, kind, model string, sequence, attempt int) string {
		return `INSERT INTO org_fiscal_event_jobs(org_id,operation_id,actor_membership_id,document_operation_id,document_revision,document_stage,document_checks,
			issuer_key,model,kind,sequence,attempt,lot_no,source_box)
			SELECT org_id,'` + onboardingID(t) + `',actor_membership_id,` + document + `,document_revision,'MATCHED',document_checks,issuer_key,'` + model + `','` + kind + `',` +
			strconv.Itoa(sequence) + `,` + strconv.Itoa(attempt) + `,lot_no+1,source_box FROM org_fiscal_event_jobs WHERE org_id=$1`
	}
	const own = "document_operation_id"
	for name, test := range map[string]struct {
		sql, code string
		args      []any
	}{
		"change a step":         {"UPDATE org_fiscal_event_steps SET stage=stage WHERE org_id=$1", "42501", []any{org}},
		"delete a job":          {"DELETE FROM org_fiscal_event_jobs WHERE org_id=$1", "42501", []any{org}},
		"number an invoice":     {"INSERT INTO org_fiscal_nfe_steps(org_id,operation_id,revision,actor_membership_id,stage,checks) VALUES($1,$1,1,$1,'RESERVED',0)", "42501", []any{org}},
		"match without a send":  {forged("org_fiscal_event_steps"), "23514", []any{id, "MATCHED", 0, ""}},
		"silent abandonment":    {forged("org_fiscal_event_steps"), "23514", []any{id, "ABANDONED", 0, ""}},
		"unknown stage":         {forged("org_fiscal_event_steps"), "23514", []any{id, "DONE", 0, ""}},
		"second cancellation":   {job(own, "110111", "55", 1, 1), "23505", []any{org}},
		"attempt without prior": {job(own, "110111", "55", 1, 2), "23514", []any{org}},
		"letter without prior":  {job(own, "110110", "55", 2, 1), "23514", []any{org}},
		"letter for 65":         {job(own, "110110", "65", 1, 1), "23514", []any{org}},
		"substitution for 55":   {job(own, "110112", "55", 1, 1), "23514", []any{org}},
		"unknown kind":          {job(own, "110140", "55", 1, 1), "23514", []any{org}},
	} {
		if code := journalSQL(t, pool, c.p, test.sql, test.args...); code != test.code {
			t.Errorf("%s: %q, want %s", name, code, test.code)
		}
	}
	// An event needs the exact MATCHED step of its own document.
	if code := journalSQL(t, pool, c.p, job("'"+onboardingID(t)+"'", "110111", "55", 1, 1), org); code != "23503" {
		t.Error("event of an unknown document", code)
	}

	// Without its permit the same login sees and starts nothing.
	login := pool.Config().ConnConfig.User
	r := eventEnd(event.Cancel)
	a := c.approve(t, pending, r, "")
	journalRevoke(t, c.x.f.Admin, login, "EVENT")
	if _, err := c.w.Reserve(ctx, c.p, a, r); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("reserved without a permit", err)
	}
	if _, err := c.w.Advance(ctx, c.p, id); !errors.Is(err, app.ErrMissing) {
		t.Fatal("read without a permit", err)
	}
	journalPermit(t, c.x.f.Admin, login, "EVENT", "", "", "")
	journalRevoke(t, c.x.f.Admin, login, "NFE")
	if _, err := c.w.Reserve(ctx, c.p, a, r); !errors.Is(err, app.ErrMissing) {
		t.Fatal("reserved without reading the invoice", err)
	}
	c.stored(t, [3]int{1, 3, 1})
}

// B-BR-FIS-222. A recovery login resolves its one event by lookup. It needs
// neither the invoice journal nor a signer, and it can start nothing.
func TestFiscalEventRecoveryLogin(t *testing.T) {
	c := newEventCase(t)
	ctx, d := t.Context(), c.document(t, "55")
	id := c.reserve(t, d, eventEnd(event.Cancel), "")
	c.progress(t, c.w, id, dispatch.Signed)
	c.authority.set("", true, false)
	c.progress(t, c.w, id, dispatch.Uncertain)
	c.authority.set("", false, false)
	second := c.document(t, "55")
	unsent := c.reserve(t, second, eventEnd(event.Cancel), "")
	c.progress(t, c.w, unsent, dispatch.Signed)

	pool, login := eventLogin(t, c.x, "event_recovery_", func(role string) string {
		return "GRANT SELECT ON public.org_fiscal_event_jobs,public.org_fiscal_event_steps TO " + role +
			"; GRANT INSERT(org_id,operation_id,revision,actor_membership_id,stage,checks,prior_revision,prior_stage,prior_checks,evidence_box) ON public.org_fiscal_event_steps TO " + role
	})
	journalPermit(t, c.x.f.Admin, login, "EVENT", c.p.Scope.OrgID().String(), id, c.p.Member)
	w := fiscal.EventWorker{Store: eventStore(t, c.x, pool), Vault: c.w.Vault, Gate: nfe.SyntheticEventGate(), Policy: eventTestPolicy{c.authority},
		Authorize: eventPermit, Lookup: c.authority.lookup}
	if _, err := w.Advance(ctx, c.p, unsent); !errors.Is(err, app.ErrMissing) {
		t.Fatal("another event is visible", err)
	}
	r := eventEnd(event.Cancel)
	if _, err := w.Reserve(ctx, c.p, fiscal.EventApproval{OperationID: onboardingID(t), DocumentID: second.id}, r); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("a recovery login reserved", err)
	}
	for name, call := range map[string]func() error{
		"abandon": func() error { _, err := w.Abandon(ctx, c.p, journalCommand(t, id, "operator_request", 5)); return err },
		"reopen": func() error {
			_, err := w.Reopen(ctx, c.p, journalCommand(t, id, "authority_recovered", 5))
			return err
		},
		"link": func() error {
			_, err := w.LinkReturn(ctx, c.p, fiscal.EventReturn{CommandID: onboardingID(t), OperationID: id, EntryID: onboardingID(t)})
			return err
		},
		"open": func() error { _, _, err := w.Open(ctx, c.p); return err },
	} {
		if err := call(); !errors.Is(err, app.ErrLegalDenied) {
			t.Error(name, err)
		}
	}
	// The fence also refuses a send that the worker would never ask for.
	if code := journalSQL(t, pool, c.p, forged("org_fiscal_event_steps"), id, "SENDING", 0, ""); code != "42501" {
		t.Fatal("the fence admitted a second send", code)
	}
	ageEvent(t, c.x, id)
	if got := c.progress(t, w, id, dispatch.Matched); got.Checks != 1 {
		t.Fatal("recovery did not look up", got)
	}
	if sends, lookups := c.authority.calls(); sends != 1 || lookups != 1 {
		t.Fatal("unexpected recovery traffic", sends, lookups)
	}
}
