//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfse"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const journalRefusal = `{"codes":["E0714"],"processed_at":"2026-12-01T10:00:00-04:00"}`

// nfeRefusingPolicy also has an opinion on refusals. The plain test policy
// has none, like every policy written before B-BR-FIS-121.
type nfeRefusingPolicy struct{ nfeTestPolicy }

func (nfeRefusingPolicy) VerifyRefusal(_ context.Context, s nfe.Scope, lot uint64, code string, soap []byte) error {
	if lot == 0 || code != "297" || !bytes.Equal(soap, nfeTestRefusal(s.AccessKey, s.Digest, code)) {
		return nfe.ErrInvalid
	}
	return nil
}

func nfeTestRefusal(key, ref, code string) []byte {
	return []byte(strings.NewReplacer(` Id="ID151260000000001"`, "", "<nProt>151260000000001</nProt>", "",
		"<cStat>100</cStat>", "<cStat>"+code+"</cStat>").Replace(string(nfeTestSOAP(key, ref, false))))
}

func journalCommand(t *testing.T, op, reason string, revision int) fiscal.JournalCommand {
	t.Helper()
	return fiscal.JournalCommand{CommandID: onboardingID(t), OperationID: op, Reason: reason, Revision: revision}
}

// journalSteps reads the durable history of one attempt as the database owner.
func journalSteps(t *testing.T, x splitFixture, table, id string) string {
	t.Helper()
	var got string
	err := x.f.Admin.QueryRow(t.Context(), `SELECT string_agg(stage||checks,' ' ORDER BY revision) FROM `+table+
		` WHERE org_id=$1 AND operation_id=$2`, x.scope.OrgID().String(), id).Scan(&got)
	if err != nil {
		t.Fatal("read journal history")
	}
	return got
}

func journalAudits(t *testing.T, x splitFixture, action string) (n int) {
	t.Helper()
	if x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action=$2`, x.scope.OrgID().String(), action).Scan(&n) != nil {
		t.Fatal("count audited commands")
	}
	return n
}

// journalSQL runs one statement as the append-only operator, outside the
// worker, and returns the SQLSTATE.
func journalSQL(t *testing.T, pool *pgxpool.Pool, p app.Principal, sql string, args ...any) string {
	t.Helper()
	err := database.WithOrgTx(t.Context(), pool, p.Scope, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), sql, args...)
		return err
	})
	var pg *pgconn.PgError
	if err != nil && !errors.As(err, &pg) {
		t.Fatal("statement did not reach the database", err)
	}
	if pg == nil {
		return ""
	}
	return pg.Code
}

const forgedStep = `(org_id,operation_id,revision,actor_membership_id,stage,checks,prior_revision,prior_stage,prior_checks,command_id)
 SELECT s.org_id,s.operation_id,s.revision+1,s.actor_membership_id,$2::text,s.checks+$3::integer,s.revision,s.stage,s.checks,NULLIF($4::text,'')::uuid
 FROM `

const lastStep = ` s WHERE s.operation_id=$1 ORDER BY s.revision DESC LIMIT 1`

func forged(table string) string { return "INSERT INTO " + table + forgedStep + table + lastStep }

type dpsCase struct {
	x splitFixture
	m map[string]any
	w fiscal.DPSWorker
	p app.Principal
}

func newDPSCase(t *testing.T) *dpsCase {
	t.Helper()
	x := expenseSplitFixture(t)
	c := &dpsCase{x: x, m: previewInput(t, x)}
	c.w, c.p, _ = syntheticDPSWorker(t, x)
	return c
}

// reserve takes the given number for a fresh sale after the first one.
func (c *dpsCase) reserve(t *testing.T, n int) (fiscal.DPSApproval, app.DPSPreviewInput) {
	t.Helper()
	if n != 51 {
		sale, draft := onboardingID(t), onboardingID(t)
		c.x.call(t, c.x.owner, fiscalPost, map[string]any{"schema_version": 1, "operation_id": sale, "kind": "SERVICE", "amount_centavos": 12345}, 200, "", "")
		c.x.call(t, c.x.owner, "/fiscal/drafts/create", map[string]any{"schema_version": 1, "operation_id": draft, "sale_id": sale, "model": "NFSE"}, 200, "", "")
		c.m["sale_id"], c.m["draft_id"] = sale, draft
	}
	c.m["number"] = n
	a, in := dpsApproval(t, c.x, c.m, c.w.LeafDER)
	if replay, err := c.w.Reserve(t.Context(), c.p, a, in); err != nil || replay {
		t.Fatal("fresh DPS reservation", err)
	}
	return a, in
}

// review drives a signed attempt through its only send and three lookups.
func (c *dpsCase) review(t *testing.T, id string) {
	t.Helper()
	sent := false
	c.w.Transport = syntheticExchange(func(_ context.Context, _ []byte, lookup bool) (dispatch.State, []byte) {
		if !lookup && sent {
			t.Error("second submission")
		}
		sent = sent || !lookup
		return dispatch.Uncertain, nil
	})
	dpsProgress(t, c.w, c.p, id, dispatch.Signed)
	dpsProgress(t, c.w, c.p, id, dispatch.Uncertain)
	for range 3 {
		ageDPS(t, c.x, id)
		dpsProgress(t, c.w, c.p, id, dispatch.Uncertain)
	}
	ageDPS(t, c.x, id)
	dpsProgress(t, c.w, c.p, id, dispatch.Review)
}

// B-BR-FIS-120. Nothing left the host, so an audited operator may stop.
func TestFiscalJournalAbandon(t *testing.T) {
	c := newDPSCase(t)
	ctx, w, p := t.Context(), &c.w, c.p
	w.Transport = syntheticExchange(func(context.Context, []byte, bool) (dispatch.State, []byte) {
		t.Error("abandoned declaration sent")
		return dispatch.Uncertain, nil
	})
	a, in := c.reserve(t, 51)
	id := a.OperationID
	cmd := journalCommand(t, id, "operator_request", 1)
	for name, bad := range map[string]fiscal.JournalCommand{
		"reason":  {CommandID: cmd.CommandID, OperationID: id, Reason: "authority_recovered", Revision: 1},
		"free":    {CommandID: cmd.CommandID, OperationID: id, Reason: "customer Maria asked", Revision: 1},
		"command": {OperationID: id, Reason: cmd.Reason, Revision: 1},
		"reused":  {CommandID: id, OperationID: id, Reason: cmd.Reason, Revision: 1},
		"blind":   {CommandID: cmd.CommandID, OperationID: id, Reason: cmd.Reason},
	} {
		if _, err := w.Abandon(ctx, p, bad); !errors.Is(err, app.ErrInvalid) {
			t.Error("accepted", name, err)
		}
	}
	denied := *w
	denied.Authorize = func(_ context.Context, _ pgx.Tx, _ app.Principal, _ fiscal.DPSApproval, _ app.DPSPreviewInput, action string) error {
		if action == "ABANDON" {
			return app.ErrLegalDenied
		}
		return nil
	}
	if _, err := denied.Abandon(ctx, p, cmd); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("mandate ignored", err)
	}
	stale := cmd
	stale.Revision = 2
	if _, err := w.Abandon(ctx, p, stale); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale revision accepted", err)
	}
	if journalAudits(t, c.x, "fiscal.dps.abandoned") != 0 {
		t.Fatal("refused command left an audit event")
	}
	// Neither a sales stop nor a rotated credential may trap the attempt.
	stopped := *w
	stopped.Store.BetaWrites, stopped.Signer, stopped.LeafDER = false, nil, nil
	want := fiscal.DPSProgress{Stage: dispatch.Abandoned, Revision: 2}
	for range 2 {
		if got, err := stopped.Abandon(ctx, p, cmd); err != nil || got != want {
			t.Fatal("abandon or replay", got, err)
		}
	}
	again := cmd
	again.Reason = "source_changed"
	if _, err := w.Abandon(ctx, p, again); !errors.Is(err, app.ErrConflict) {
		t.Fatal("command reused with other content", err)
	}
	if got := dpsProgress(t, *w, p, id, dispatch.Abandoned); got != want {
		t.Fatal("terminal stage moved")
	}
	var reason, target string
	if err := c.x.f.Admin.QueryRow(ctx, `SELECT reason_code,target_id::text FROM org_audit_events WHERE operation_id=$1`, cmd.CommandID).Scan(&reason, &target); err != nil || reason != cmd.Reason || target != id {
		t.Fatal("missing audited reason", err)
	}
	// The number stays consumed and the attempt has no successor.
	next := in
	next.Number = 52
	c.m["number"] = 52
	successor, _ := dpsApproval(t, c.x, c.m, w.LeafDER)
	successor.Supersedes = id
	if _, err := w.Reserve(ctx, p, successor, next); !errors.Is(err, app.ErrConflict) {
		t.Fatal("abandoned attempt superseded", err)
	}

	// Another worker abandons while this one holds the signature.
	a, _ = c.reserve(t, 52)
	signing := *w
	signing.ApproveSignature = func(context.Context, []byte, []byte) error {
		_, err := w.Abandon(ctx, p, journalCommand(t, a.OperationID, "source_changed", 2))
		return err
	}
	if _, err := signing.Advance(ctx, p, a.OperationID); !errors.Is(err, app.ErrConflict) {
		t.Fatal("late signature accepted", err)
	}
	if got := journalSteps(t, c.x, "org_fiscal_dps_steps", a.OperationID); got != "RESERVED0 SIGNING0 ABANDONED0" {
		t.Fatal("unexpected history", got)
	}

	// A restored copy can lack a real send. A recovery login never abandons.
	a, _ = c.reserve(t, 53)
	id = a.OperationID
	login := w.Store.Pool.Config().ConnConfig.User
	journalPermit(t, c.x.f.Admin, login, "DPS", p.Scope.OrgID().String(), id, p.Member)
	if _, err := w.Abandon(ctx, p, journalCommand(t, id, "operator_request", 1)); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("recovery login abandoned", err)
	}
	const steps = "org_fiscal_dps_steps"
	if code := journalSQL(t, w.Store.Pool, p, forged(steps), id, "ABANDONED", 0, id); code != "42501" {
		t.Fatal("restore fence did not refuse the edge:", code)
	}
	if _, _, err := w.Open(ctx, p); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("partial list presented as complete", err)
	}
	if _, err := w.Numbers(ctx, p); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("partial number report presented as complete", err)
	}
	journalPermit(t, c.x.f.Admin, login, "DPS", "", "", "")

	// The database repeats each rule for a worker with a defect.
	for _, tc := range []struct {
		stage, command, code string
		more                 int
	}{
		{"ABANDONED", "", "23514", 0},
		{"ABANDONED", onboardingID(t), "23503", 0},
		{"ABANDONED", cmd.CommandID, "23505", 0},
		{"SIGNING", id, "23514", 0},
	} {
		if code := journalSQL(t, w.Store.Pool, p, forged(steps), id, tc.stage, tc.more, tc.command); code != tc.code {
			t.Errorf("%s with command %t: %q", tc.stage, tc.command != "", code)
		}
	}
	w.Transport = syntheticExchange(func(context.Context, []byte, bool) (dispatch.State, []byte) { return dispatch.Uncertain, nil })
	dpsProgress(t, *w, p, id, dispatch.Signed)
	dpsProgress(t, *w, p, id, dispatch.Uncertain)
	if _, err := w.Abandon(ctx, p, journalCommand(t, id, "operator_request", 5)); !errors.Is(err, app.ErrConflict) {
		t.Fatal("sent declaration abandoned", err)
	}
	if code := journalSQL(t, w.Store.Pool, p, forged(steps), id, "ABANDONED", 0, id); code != "23514" {
		t.Fatal("database abandoned a sent declaration:", code)
	}
	if code := journalSQL(t, w.Store.Pool, p, forged(steps), a.OperationID, "SENDING", 0, ""); code != "23514" {
		t.Fatal("second submission stored:", code)
	}

	other := secondCheckoutCompany(t, c.x)
	_, foreign := previewAuthority(other)
	open := *w
	open.Authorize = func(context.Context, pgx.Tx, app.Principal, fiscal.DPSApproval, app.DPSPreviewInput, string) error {
		return nil
	}
	if _, err := open.Abandon(ctx, foreign, journalCommand(t, id, "operator_request", 5)); !errors.Is(err, app.ErrMissing) {
		t.Fatal("command crossed companies", err)
	}
	if _, err := open.Replies(ctx, foreign, id); !errors.Is(err, app.ErrMissing) {
		t.Fatal("codes crossed companies", err)
	}
	if list, more, err := open.Open(ctx, foreign); err != nil || more || len(list) != 0 {
		t.Fatal("open list crossed companies", err)
	}
	if list, err := open.Numbers(ctx, foreign); err != nil || len(list) != 0 {
		t.Fatal("number report crossed companies", err)
	}
}

// Send and abandon compete for one revision. Whatever the order, a document
// that reached the authority is never recorded as abandoned.
func TestFiscalJournalAbandonAgainstSend(t *testing.T) {
	c := newDPSCase(t)
	ctx, p := t.Context(), c.p
	won := map[dispatch.State]int{}
	for n := 51; n < 57; n++ {
		a, _ := c.reserve(t, n)
		id := a.OperationID
		var sends atomic.Int32
		c.w.Transport = syntheticExchange(func(context.Context, []byte, bool) (dispatch.State, []byte) {
			sends.Add(1)
			// The committed SENDING already refuses a late command.
			if _, err := c.w.Abandon(ctx, p, journalCommand(t, id, "operator_request", 4)); !errors.Is(err, app.ErrConflict) {
				t.Error("abandoned during the send", err)
			}
			return dispatch.Uncertain, nil
		})
		dpsProgress(t, c.w, p, id, dispatch.Signed)
		before := journalAudits(t, c.x, "fiscal.dps.abandoned")
		start, sent, stopped := make(chan struct{}), make(chan error, 1), make(chan error, 1)
		cmd := journalCommand(t, id, "operator_request", 3)
		go func() { <-start; _, err := c.w.Advance(ctx, p, id); sent <- err }()
		go func() { <-start; _, err := c.w.Abandon(ctx, p, cmd); stopped <- err }()
		close(start)
		sendErr, stopErr := <-sent, <-stopped
		history := journalSteps(t, c.x, "org_fiscal_dps_steps", id)
		audits := journalAudits(t, c.x, "fiscal.dps.abandoned") - before
		switch {
		case stopErr == nil:
			// A send that starts afterwards sees the terminal stage and stops.
			if sendErr != nil || sends.Load() != 0 || audits != 1 || history != "RESERVED0 SIGNING0 SIGNED0 ABANDONED0" {
				t.Fatal("abandoned attempt was sent", sendErr, sends.Load(), history)
			}
			won[dispatch.Abandoned]++
		case errors.Is(stopErr, app.ErrConflict):
			if sendErr != nil || sends.Load() != 1 || audits != 0 || history != "RESERVED0 SIGNING0 SIGNED0 SENDING0 UNCERTAIN0" {
				t.Fatal("lost command left a trace", sendErr, sends.Load(), history)
			}
			won[dispatch.Sending]++
		default:
			t.Fatal("unexpected refusal", stopErr)
		}
	}
	t.Log("winners", won)
}

// B-BR-FIS-122. A reopened review can only look up the same identity.
func TestFiscalJournalReopen(t *testing.T) {
	c := newDPSCase(t)
	ctx, w, p := t.Context(), &c.w, c.p
	const steps = "org_fiscal_dps_steps"
	a, _ := c.reserve(t, 51)
	id := a.OperationID
	c.review(t, id)
	if got := journalSteps(t, c.x, steps, id); !strings.HasSuffix(got, "CHECKING3 UNCERTAIN3 REVIEW3") {
		t.Fatal("unexpected history", got)
	}
	// Automatic work and forged rows stop at the review.
	dpsProgress(t, *w, p, id, dispatch.Review)
	for _, tc := range []struct {
		stage, command string
		more           int
	}{{"CHECKING", "", 1}, {"SENDING", id, 0}, {"SENDING", "", 0}, {"SIGNING", id, 0}, {"SIGNED", id, 0}, {"CHECKING", id, 2}, {"CHECKING", id, 0}, {"ABANDONED", id, 0}} {
		if code := journalSQL(t, w.Store.Pool, p, forged(steps), id, tc.stage, tc.more, tc.command); code != "23514" {
			t.Errorf("forged %s: %q", tc.stage, code)
		}
	}
	login := w.Store.Pool.Config().ConnConfig.User
	journalPermit(t, c.x.f.Admin, login, "DPS", p.Scope.OrgID().String(), id, p.Member)
	if _, err := w.Reopen(ctx, p, journalCommand(t, id, "evidence_reviewed", 12)); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("recovery login reopened", err)
	}
	if code := journalSQL(t, w.Store.Pool, p, forged(steps), id, "CHECKING", 1, id); code != "42501" {
		t.Fatal("restore fence did not refuse the edge:", code)
	}
	journalPermit(t, c.x.f.Admin, login, "DPS", "", "", "")

	var lookups atomic.Int32
	w.Transport = syntheticExchange(func(_ context.Context, _ []byte, lookup bool) (dispatch.State, []byte) {
		if !lookup {
			t.Error("reopened attempt submitted again")
		}
		lookups.Add(1)
		return dispatch.Uncertain, nil
	})
	rev := dpsProgress(t, *w, p, id, dispatch.Review).Revision
	if _, err := w.Reopen(ctx, p, journalCommand(t, id, "operator_request", rev)); !errors.Is(err, app.ErrInvalid) {
		t.Fatal("reason of another command", err)
	}
	// Two operators decide at the same time. Only one lookup leaves.
	first, second := journalCommand(t, id, "authority_recovered", rev), journalCommand(t, id, "evidence_reviewed", rev)
	start, done := make(chan struct{}), make(chan error, 2)
	for _, cmd := range []fiscal.JournalCommand{first, second} {
		go func() { <-start; _, err := w.Reopen(ctx, p, cmd); done <- err }()
	}
	close(start)
	one, two := <-done, <-done
	if one != nil {
		one, two = two, one
	}
	if one != nil || !errors.Is(two, app.ErrConflict) || lookups.Load() != 1 || journalAudits(t, c.x, "fiscal.dps.reopened") != 1 {
		t.Fatal("concurrent reopenings", one, two, lookups.Load())
	}
	if got := dpsProgress(t, *w, p, id, dispatch.Uncertain); got.Checks != 4 {
		t.Fatal("wrong lookup count", got)
	}
	ageDPS(t, c.x, id)
	rev = dpsProgress(t, *w, p, id, dispatch.Review).Revision

	// The process dies after the intent. The slot stays consumed.
	crashed, cancel := context.WithCancel(ctx)
	defer cancel()
	working := w.Transport
	w.Transport = syntheticExchange(func(_ context.Context, raw []byte, lookup bool) (dispatch.State, []byte) {
		lookups.Add(1)
		cancel()
		return dispatch.Matched, matchingInvoice(raw)
	})
	cmd := journalCommand(t, id, "authority_recovered", rev)
	if _, err := w.Reopen(crashed, p, cmd); err == nil {
		t.Fatal("lost lookup committed")
	}
	w.Transport = working
	// A replay after the crash reports the intent and performs nothing.
	if got, err := w.Reopen(ctx, p, cmd); err != nil || got != (fiscal.DPSProgress{Stage: dispatch.Checking, Revision: rev + 1, Checks: 5}) || lookups.Load() != 2 {
		t.Fatal("replayed command performed work", got, err)
	}
	dpsProgress(t, *w, p, id, dispatch.Checking)
	ageDPS(t, c.x, id)
	rev = dpsProgress(t, *w, p, id, dispatch.Review).Revision

	// The sixth lookup finds the document. A seventh does not exist.
	b, _ := c.reserve(t, 52)
	c.review(t, b.OperationID)
	w.Transport = working
	for n := 4; n <= 6; n++ {
		got := dpsProgress(t, *w, p, b.OperationID, dispatch.Review)
		if got, err := w.Reopen(ctx, p, journalCommand(t, b.OperationID, "authority_recovered", got.Revision)); err != nil || got.Checks != n || got.Stage != dispatch.Uncertain {
			t.Fatal("bounded reopening", n, got, err)
		}
		ageDPS(t, c.x, b.OperationID)
	}
	last := dpsProgress(t, *w, p, b.OperationID, dispatch.Review)
	if _, err := w.Reopen(ctx, p, journalCommand(t, b.OperationID, "authority_recovered", last.Revision)); !errors.Is(err, app.ErrConflict) {
		t.Fatal("unbounded reopening", err)
	}
	if code := journalSQL(t, w.Store.Pool, p, forged(steps), b.OperationID, "CHECKING", 1, b.OperationID); code != "23514" {
		t.Fatal("database allowed a seventh lookup:", code)
	}
	w.Transport = syntheticExchange(func(_ context.Context, raw []byte, lookup bool) (dispatch.State, []byte) {
		if !lookup {
			t.Error("reopened attempt submitted again")
		}
		return dispatch.Matched, matchingInvoice(raw)
	})
	if got, err := w.Reopen(ctx, p, journalCommand(t, id, "authority_recovered", rev)); err != nil || got.Stage != dispatch.Matched || got.Checks != 6 {
		t.Fatal("reopened lookup did not recover the document", got, err)
	}
	if got := dpsProgress(t, *w, p, id, dispatch.Matched); got.Checks != 6 {
		t.Fatal("recovered document unreadable")
	}
}

// B-BR-FIS-123..127 on the DPS journal, with version 1 evidence.
func TestFiscalJournalDPSSuccessorAndReport(t *testing.T) {
	c := newDPSCase(t)
	ctx, w, p := t.Context(), &c.w, c.p
	observed := []byte("\x02\x00\x00\x00\x6e" + `{"kind":"UNRESOLVED","route":"SUBMIT","http_status":400,"processed_at":"2026-12-01T10:00:00Z","codes":["E0014"]}`)
	observed[4] = byte(len(observed) - 5)
	reply, evidence := dispatch.Rejected, []byte(journalRefusal)
	w.Transport = syntheticExchange(func(_ context.Context, raw []byte, lookup bool) (dispatch.State, []byte) {
		if reply == dispatch.Matched {
			return reply, matchingInvoice(raw)
		}
		return reply, evidence
	})
	a, in := c.reserve(t, 51)
	id := a.OperationID
	dpsProgress(t, *w, p, id, dispatch.Signed)
	c.m["number"] = 52
	next, _ := dpsApproval(t, c.x, c.m, w.LeafDER)
	corrected := in
	corrected.Number = 52
	next.Supersedes = id
	if _, err := w.Reserve(ctx, p, next, corrected); !errors.Is(err, app.ErrConflict) {
		t.Fatal("successor before a rejection", err)
	}
	dpsProgress(t, *w, p, id, dispatch.Rejected)
	list, err := w.Replies(ctx, p, id)
	if err != nil || len(list) != 1 || list[0].Stage != dispatch.Rejected || !slices.Equal(list[0].Codes, []string{"E0714"}) || list[0].At.IsZero() {
		t.Fatal("version 1 refusal unreadable", err)
	}
	unlinked := next
	unlinked.Supersedes = ""
	if _, err := w.Reserve(ctx, p, unlinked, corrected); !errors.Is(err, app.ErrConflict) {
		t.Fatal("unlinked second attempt", err)
	}
	missing := next
	missing.Supersedes = onboardingID(t)
	if _, err := w.Reserve(ctx, p, missing, corrected); !errors.Is(err, app.ErrMissing) {
		t.Fatal("unknown predecessor", err)
	}
	// Two reviewed corrections compete for one place.
	rival := next
	rival.OperationID = onboardingID(t)
	start, done := make(chan struct{}), make(chan error, 2)
	for _, attempt := range []fiscal.DPSApproval{next, rival} {
		go func() { <-start; _, err := w.Reserve(ctx, p, attempt, corrected); done <- err }()
	}
	close(start)
	one, two := <-done, <-done
	if one != nil {
		one, two = two, one
	}
	if one != nil || !errors.Is(two, app.ErrConflict) {
		t.Fatal("concurrent successors", one, two)
	}
	open, more, err := w.Open(ctx, p)
	if err != nil || more || len(open) != 1 || open[0].Attempt != 2 || open[0].Number != 52 || open[0].Stage != dispatch.Reserved || open[0].DraftID != in.DraftID {
		t.Fatal("open attempts", open, err)
	}
	winner := open[0].OperationID
	dpsProgress(t, *w, p, winner, dispatch.Signed)
	dpsProgress(t, *w, p, winner, dispatch.Rejected)
	c.m["number"] = 53
	third, _ := dpsApproval(t, c.x, c.m, w.LeafDER)
	last := in
	last.Number = 53
	for _, prior := range []string{id, winner} {
		third.Supersedes = prior
		if _, err := w.Reserve(ctx, p, third, last); !errors.Is(err, app.ErrConflict) {
			t.Fatal("third attempt", err)
		}
	}
	// The wrong draft cannot borrow a rejection, not even directly.
	b, other := c.reserve(t, 53)
	c.m["number"] = 54
	borrowed, _ := dpsApproval(t, c.x, c.m, w.LeafDER)
	borrowed.Supersedes = id
	foreign := other
	foreign.Number = 54
	if _, err := w.Reserve(ctx, p, borrowed, foreign); !errors.Is(err, app.ErrConflict) {
		t.Fatal("rejection of another draft", err)
	}
	const link = `INSERT INTO org_fiscal_dps_jobs(org_id,operation_id,draft_id,actor_membership_id,space_key,dps_no,source_box,attempt,prior_operation_id,prior_revision,prior_stage,prior_checks)
 SELECT j.org_id,a.operation_id,j.draft_id,j.actor_membership_id,j.space_key,900,j.source_box,$2::integer,p.operation_id,p.revision,p.stage,p.checks
 FROM org_fiscal_dps_jobs j, org_fiscal_dps_steps p, org_audit_events a
 WHERE j.operation_id=$1 AND p.operation_id=$3 AND p.stage=$4 AND a.org_id=j.org_id AND a.operation_id=$5`
	spare := c.m["sale_id"]
	for _, tc := range []struct {
		draft, prior, stage, code string
		attempt                   int
	}{
		{b.OperationID, id, "REJECTED", "23503", 2},
		{b.OperationID, b.OperationID, "RESERVED", "23514", 2},
		{b.OperationID, id, "REJECTED", "23514", 1},
		{b.OperationID, id, "REJECTED", "23514", 3},
		{id, id, "REJECTED", "23505", 2},
	} {
		if code := journalSQL(t, w.Store.Pool, p, link, tc.draft, tc.attempt, tc.prior, tc.stage, spare); code != tc.code {
			t.Errorf("forged link %s attempt %d: %q, want %q", tc.stage, tc.attempt, code, tc.code)
		}
	}

	// An undecided reply is private evidence and changes nothing else.
	id = b.OperationID
	reply, evidence = dispatch.Uncertain, observed
	if !nfse.ValidEvidence(signedDPS(t, c, id), dispatch.Uncertain, observed) {
		t.Fatal("invalid observation fixture")
	}
	dpsProgress(t, *w, p, id, dispatch.Uncertain)
	evidence = []byte("authority text")
	ageDPS(t, c.x, id)
	dpsProgress(t, *w, p, id, dispatch.Uncertain)
	list, err = w.Replies(ctx, p, id)
	if err != nil || len(list) != 1 || list[0].Lookup || list[0].HTTPStatus != 400 || !slices.Equal(list[0].Codes, []string{"E0014"}) {
		t.Fatal("undecided reply lost or invalid one kept", list, err)
	}
	reply = dispatch.Matched
	ageDPS(t, c.x, id)
	dpsProgress(t, *w, p, id, dispatch.Matched)
	secret := *w
	secret.Authorize = func(_ context.Context, _ pgx.Tx, _ app.Principal, _ fiscal.DPSApproval, _ app.DPSPreviewInput, action string) error {
		if action == "INSPECT" {
			return app.ErrLegalDenied
		}
		return nil
	}
	if _, err := secret.Replies(ctx, p, id); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("codes shown without a mandate", err)
	}

	d, _ := c.reserve(t, 54)
	if _, err := w.Abandon(ctx, p, journalCommand(t, d.OperationID, "source_changed", 1)); err != nil {
		t.Fatal("abandon", err)
	}
	c.reserve(t, 55)
	series, err := w.Numbers(ctx, p)
	if err != nil || len(series) != 1 {
		t.Fatal("number report", err)
	}
	s := series[0]
	if s.First != 51 || s.Last != 55 || s.Reserved != 5 || s.Used != 1 || s.Open != 1 || s.Unused != 3 || !slices.Equal(s.UnusedNumbers, []int64{51, 52, 54}) {
		t.Fatalf("wrong number report %+v", s)
	}

	// A changed box stops the reader. It is never skipped.
	if _, err := c.x.f.Admin.Exec(ctx, `UPDATE org_fiscal_dps_steps SET evidence_box=set_byte(evidence_box,40,get_byte(evidence_box,40)#1)
 WHERE operation_id=$1 AND stage='UNCERTAIN' AND evidence_box IS NOT NULL`, id); err != nil {
		t.Fatal("alter disposable evidence")
	}
	if _, err := w.Replies(ctx, p, id); !errors.Is(err, app.ErrUnavailable) {
		t.Fatal("altered evidence accepted", err)
	}
}

// signedDPS signs the reserved attempt and returns the sealed original.
func signedDPS(t *testing.T, c *dpsCase, id string) []byte {
	t.Helper()
	dpsProgress(t, c.w, c.p, id, dispatch.Signed)
	var box []byte
	if c.x.f.Admin.QueryRow(t.Context(), `SELECT evidence_box FROM org_fiscal_dps_steps WHERE operation_id=$1 AND stage='SIGNED'`, id).Scan(&box) != nil {
		t.Fatal("read sealed declaration")
	}
	raw, err := c.w.Vault.Open(c.p.Scope.OrgID().String(), id, "SIGNED", box)
	if err != nil {
		t.Fatal("open sealed declaration")
	}
	return raw
}

// B-BR-FIS-121, 123 and 125 to 127 on the NF-e journal.
func TestFiscalJournalNFeOutcomes(t *testing.T) { fiscalJournalNFeOutcomes(t, "55") }

// The same scenario must hold for a consumer invoice (B-BR-FIS-210).
func TestFiscalNFCeOutcomes(t *testing.T) { fiscalJournalNFeOutcomes(t, "65") }

func fiscalJournalNFeOutcomes(t *testing.T, model string) {
	t.Helper()
	x := expenseSplitFixture(t)
	m := goodsRequest(t, x, model)
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	w, other, p, _ := nfeWorkers(t, x)
	ctx, org := t.Context(), p.Scope.OrgID().String()
	const steps = "org_fiscal_nfe_steps"
	c := nfeApproval(t, x, m, 42)
	id := c.a.OperationID
	nfeReserve(t, w, p, c)
	nfeProgress(t, w, p, id, dispatch.Signed)
	var submits atomic.Int32
	reply := nfeTestRefusal(c.key, c.ref, "297")
	send := func(context.Context, []byte) ([]byte, error) { submits.Add(1); return reply, nil }
	w.Submit, other.Submit = send, send
	w.Policy, other.Policy = nfeRefusingPolicy{}, nfeRefusingPolicy{}
	nfeProgress(t, w, p, id, dispatch.Rejected)
	if got := nfeProgress(t, other, p, id, dispatch.Rejected); got.Revision != 5 || submits.Load() != 1 {
		t.Fatal("rejected document sent again")
	}
	var box []byte
	if err := x.f.Admin.QueryRow(ctx, `SELECT evidence_box FROM org_fiscal_nfe_steps WHERE operation_id=$1 AND stage='REJECTED'`, id).Scan(&box); err != nil {
		t.Fatal("missing refusal evidence")
	}
	if raw, err := w.Vault.ForModel(model).Open(org, id, "REJECTED", box); err != nil || !bytes.Equal(raw, append(append([]byte{2}, make([]byte, 32)...), reply...)) {
		t.Fatal("original refusal lost", err)
	}
	list, err := w.Replies(ctx, p, id)
	if err != nil || len(list) != 1 || !slices.Equal(list[0].Codes, []string{"104", "297"}) || list[0].At.IsZero() {
		t.Fatal("refusal codes", list, err)
	}
	// A policy withdrawn later cannot read its own refusal back.
	silent := w
	silent.Policy = nfeTestPolicy{}
	if _, err := silent.Advance(ctx, p, id); !errors.Is(err, app.ErrUnavailable) {
		t.Fatal("refusal accepted without its reviewer", err)
	}

	corrected := productBody{}
	for k, v := range m {
		corrected[k] = v
	}
	corrected["number"], corrected["numeric_code"], corrected["issued_at"] = 8, "90724521", "2026-11-21T10:00:00-04:00"
	left := nfeApproval(t, x, corrected, 43)
	left.a.Supersedes = id
	right := left
	right.a.OperationID = onboardingID(t)
	reused := nfeApproval(t, x, m, 43)
	reused.a.Supersedes = id
	if _, err := reused.reserve(ctx, w, p); !errors.Is(err, app.ErrConflict) {
		t.Fatal("rejected number reused", err)
	}
	nfeRace(t, p, w, other, left, right, false)
	open, more, err := w.Open(ctx, p)
	if err != nil || more || len(open) != 1 || open[0].Attempt != 2 || open[0].Number != 8 || open[0].Lot != 43 {
		t.Fatal("open attempts", open, err)
	}
	winner := left
	if open[0].OperationID == right.a.OperationID {
		winner = right
	}
	if replay, err := winner.reserve(ctx, w, p); err != nil || !replay {
		t.Fatal("successor replay", err)
	}
	id = winner.a.OperationID
	nfeProgress(t, w, p, id, dispatch.Signed)
	// The same finding is only an observation outside the closed list or on
	// a lookup. Then the ordinary recovery still finds the document.
	reply = nfeTestRefusal(winner.key, winner.ref, "204")
	nfeProgress(t, w, p, id, dispatch.Uncertain)
	refused := []byte(strings.Replace(string(nfeTestSOAP(winner.key, winner.ref, true)), "<cStat>100</cStat><xMotivo>Teste</xMotivo></infProt>", "<cStat>297</cStat><xMotivo>Teste</xMotivo></infProt>", 1))
	answers := [][]byte{refused, nfeTestSOAP(c.key, c.ref, true), nil}
	lookups := 0
	w.Lookup = func(_ context.Context, key, digest string) ([]byte, [32]byte, error) {
		if key != winner.key || digest != winner.ref {
			t.Error("lookup of another document")
		}
		lookups++
		if lookups <= len(answers) {
			return answers[lookups-1], nfeTestPeer, nfe.ErrUncertain
		}
		return nfeTestSOAP(key, digest, true), nfeTestPeer, nil
	}
	for range 3 {
		ageNFe(t, x, id)
		nfeProgress(t, w, p, id, dispatch.Uncertain)
	}
	list, err = w.Replies(ctx, p, id)
	if err != nil || len(list) != 2 || !slices.Equal(list[0].Codes, []string{"104", "204"}) || list[0].Lookup ||
		!slices.Equal(list[1].Codes, []string{"100", "297"}) || !list[1].Lookup {
		t.Fatal("undecided replies", list, err)
	}
	ageNFe(t, x, id)
	rev := nfeProgress(t, w, p, id, dispatch.Review).Revision
	for _, tc := range []struct {
		stage, command string
		more           int
	}{{"SENDING", id, 0}, {"REJECTED", "", 0}, {"CHECKING", "", 1}, {"ABANDONED", id, 0}} {
		if code := journalSQL(t, w.Store.Pool, p, forged(steps), id, tc.stage, tc.more, tc.command); code != "23514" {
			t.Errorf("forged %s: %q", tc.stage, code)
		}
	}
	login := w.Store.Pool.Config().ConnConfig.User
	journalPermit(t, x.f.Admin, login, "NFE", org, id, p.Member)
	for _, code := range []string{
		journalSQL(t, w.Store.Pool, p, forged(steps), id, "CHECKING", 1, id),
		journalSQL(t, w.Store.Pool, p, forged(steps), id, "ABANDONED", 0, id),
	} {
		if code != "42501" {
			t.Error("restore fence did not refuse the edge:", code)
		}
	}
	if _, err := w.Reopen(ctx, p, journalCommand(t, id, "authority_recovered", rev)); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("recovery login reopened", err)
	}
	if _, err := w.Numbers(ctx, p); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("partial number report presented as complete", err)
	}
	if _, _, err := w.Open(ctx, p); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("partial list presented as complete", err)
	}
	journalPermit(t, x.f.Admin, login, "NFE", "", "", "")
	cmd := journalCommand(t, id, "authority_recovered", rev)
	for range 2 {
		if got, err := w.Reopen(ctx, p, cmd); err != nil || got.Stage != dispatch.Matched || got.Checks != 4 {
			t.Fatal("reopened lookup", got, err)
		}
	}
	if lookups != 4 || submits.Load() != 2 || journalAudits(t, x, "fiscal.nfe.reopened") != 1 {
		t.Fatal("unexpected exchanges", lookups, submits.Load())
	}
	if list, err = w.Replies(ctx, p, id); err != nil || len(list) != 3 || !slices.Equal(list[2].Codes, []string{"100", "100"}) {
		t.Fatal("codes after recovery", list, err)
	}

	in := goodsAt(t, x, model, c.in.EntityID, c.in.EstablishmentID)
	in["number"] = 9
	third := nfeApproval(t, x, in, 44)
	nfeReserve(t, w, p, third)
	nfeProgress(t, w, p, third.a.OperationID, dispatch.Signed)
	start, sent, stopped := make(chan struct{}), make(chan error, 1), make(chan error, 1)
	stop := journalCommand(t, third.a.OperationID, "operator_request", 3)
	reply = nil
	go func() { <-start; _, err := other.Advance(ctx, p, third.a.OperationID); sent <- err }()
	go func() { <-start; _, err := w.Abandon(ctx, p, stop); stopped <- err }()
	close(start)
	sendErr, stopErr := <-sent, <-stopped
	history := journalSteps(t, x, steps, third.a.OperationID)
	unused, inFlight := int64(2), int64(0)
	if stopErr != nil {
		unused, inFlight = 1, 1
	}
	if sendErr != nil || stopErr != nil && !errors.Is(stopErr, app.ErrConflict) ||
		strings.Contains(history, "SENDING") == strings.Contains(history, "ABANDONED") || strings.Contains(history, "ABANDONED") != (stopErr == nil) {
		t.Fatal("send against abandon", sendErr, stopErr, history)
	}
	series, err := w.Numbers(ctx, p)
	if err != nil || len(series) != 1 || series[0].First != 7 || series[0].Last != 9 || series[0].Reserved != 3 || series[0].Used != 1 ||
		series[0].Unused != unused || series[0].Open != inFlight || series[0].UnusedNumbers[0] != 7 {
		t.Fatal("number report", series, err)
	}

	// BR-FIS-005. A signed document that an operator abandoned keeps its
	// number, so the next sale takes the following one.
	next := func(number int, lot int64) nfeCommand {
		t.Helper()
		in := goodsAt(t, x, model, c.in.EntityID, c.in.EstablishmentID)
		in["number"] = number
		return nfeApproval(t, x, in, lot)
	}
	dropped := next(10, 45)
	nfeReserve(t, w, p, dropped)
	nfeProgress(t, w, p, dropped.a.OperationID, dispatch.Signed)
	if got, err := w.Abandon(ctx, p, journalCommand(t, dropped.a.OperationID, "operator_request", 3)); err != nil || got.Stage != dispatch.Abandoned {
		t.Fatal("abandon", got, err)
	}
	if _, err := next(10, 46).reserve(ctx, w, p); !errors.Is(err, app.ErrConflict) {
		t.Fatal("abandoned number reused", err)
	}
	nfeReserve(t, w, p, next(11, 46))
}
