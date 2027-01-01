//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type escalationState struct {
	*detectionState
	escalator intelpg.FindingEscalator
}

func escalationFixture(t *testing.T) *escalationState {
	t.Helper()
	x := &escalationState{detectionState: detectionFixture(t)}
	handlers, err := enterprisesuite.FindingEscalationHandlers(enterprisesuite.Options{Enabled: true, Pool: x.f.Runtime})
	if err != nil || len(handlers) != 1 {
		t.Fatal("escalation handler", err)
	}
	x.escalator = handlers[0].(intelpg.FindingEscalator)
	return x
}

func escalationJob(payload string) jobs.Job {
	return jobs.Job{Kind: intelpg.FindingEscalationKind, Payload: json.RawMessage(payload)}
}

func (x *escalationState) escalate(t *testing.T) {
	t.Helper()
	if err := x.escalator.Handle(t.Context(), escalationJob(`{"version":1}`)); err != nil {
		t.Fatal("escalation", err)
	}
}

// seed stores open findings of one company, raised the given time ago.
func (x *escalationState) seed(t *testing.T, org string, count int, age, prefix string) {
	t.Helper()
	x.asScope(t, org, `INSERT INTO org_findings(org_id,id,finding_type,subject_key,severity,state,title,non_proof_note,created_at)
		SELECT $1::uuid,gen_random_uuid(),'FT-001',$4||n,'MEDIUM','OPEN','Synthetic question','Synthetic note',clock_timestamp()-$3::interval
		FROM generate_series(1,$2::int) n`, org, count, age, prefix)
}

// asScope writes as the owner of the schema inside the company scope, which
// the finding trigger requires from every writer.
func (x *escalationState) asScope(t *testing.T, org, query string, args ...any) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), query, args...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// told renders "count" of every overdue notice of one member, oldest first.
func (x *escalationState) told(t *testing.T, member string) string {
	t.Helper()
	var out string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT COALESCE(string_agg(r.params->>'count',',' ORDER BY r.created_at,r.id),'')
		FROM org_notification_notices n JOIN org_notification_requests r ON (r.org_id,r.id)=(n.org_id,n.request_id)
		WHERE r.kind='find.finding.overdue' AND n.membership_id=$1`, member).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (x *escalationState) marked(t *testing.T) string {
	t.Helper()
	return x.text(t, `SELECT count(*) FILTER(WHERE escalated_at IS NOT NULL)::text||'/'||count(*) FROM org_findings WHERE org_id=$1`)
}

// B-BR-EMP-851, 852, BR-FIND-005: day 14 is silent, day 15 tells the owner and
// the administrators once, and a second run or two at once add nothing.
func TestOverdueFindingsAreToldOnce(t *testing.T) {
	x := escalationFixture(t)
	fx, org := x.deviceFixtureState, x.scope.OrgID().String()
	admin, manager := matrixNewPerson(t, fx, x.router), matrixNewPerson(t, fx, x.router)
	matrixAssign(t, fx, admin, "ADMIN", "ORG", "ACTIVE")
	matrixAssign(t, fx, manager, "FLEET_MANAGER", "ORG", "ACTIVE")

	x.seed(t, org, 2, "14 days 23 hours", "young:")
	x.escalate(t)
	if got := x.marked(t) + " " + x.told(t, x.owner.member); got != "0/2 " {
		t.Fatalf("day 14: %q", got)
	}

	x.seed(t, org, 3, "15 days", "old:")
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() { x.escalate(t) })
	}
	wait.Wait()
	x.escalate(t)
	for name, c := range map[string]struct{ member, want string }{"owner": {x.owner.member, "3"}, "administrator": {admin.member, "3"}, "fleet manager": {manager.member, ""}} {
		if got := x.told(t, c.member); got != c.want {
			t.Errorf("%s was told %q, want %q", name, got, c.want)
		}
	}
	if got := x.marked(t); got != "3/5" {
		t.Fatal("marked", got)
	}
	if got := x.text(t, `SELECT count(*)::text FROM org_audit_events WHERE org_id=$1 AND action='find.escalation.notified'`); got != "1" {
		t.Fatal("audit events", got)
	}
	// The mark is not a change of the question.
	if got := x.text(t, `SELECT max(revision)::text FROM org_findings WHERE org_id=$1`); got != "1" {
		t.Fatal("the mark moved a revision", got)
	}
}

// A finding that a member took or decided is silent, also after it comes back.
func TestTakenAndDecidedFindingsAreNotTold(t *testing.T) {
	x := escalationFixture(t)
	org := x.scope.OrgID().String()
	x.seed(t, org, 1, "20 days", "taken:")
	x.asScope(t, org, `UPDATE org_findings SET state='IN_REVIEW',assigned_membership_id=$2 WHERE org_id=$1`, org, x.owner.member)
	x.seed(t, org, 1, "20 days", "decided:")
	x.asScope(t, org, `UPDATE org_findings SET state='FALSE_POSITIVE',decision_reason='Synthetic' WHERE org_id=$1 AND subject_key='decided:1'`, org)
	x.escalate(t)
	if got := x.marked(t) + " " + x.told(t, x.owner.member); got != "0/2 " {
		t.Fatalf("taken or decided: %q", got)
	}
	x.seed(t, org, 1, "20 days", "open:")
	x.escalate(t)
	x.asScope(t, org, `UPDATE org_findings SET state='IN_REVIEW',assigned_membership_id=$2 WHERE org_id=$1 AND subject_key='open:1'`, org, x.owner.member)
	x.asScope(t, org, `UPDATE org_findings SET state='OPEN',assigned_membership_id=NULL WHERE org_id=$1 AND subject_key='open:1'`, org)
	x.escalate(t)
	if got := x.told(t, x.owner.member); got != "1" {
		t.Fatalf("told again after a release: %q", got)
	}
}

// Company isolation, a bounded batch, a suspended company and a muted notice.
func TestOverdueFindingsStayInsideTheirCompany(t *testing.T) {
	x := escalationFixture(t)
	org := x.scope.OrgID().String()
	foreign := legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	if _, _, err := foreign.onboarding.Repository.ActivateOrganization(t.Context(), foreign.scope, foreign.actor, foreign.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	other := foreign.scope.OrgID().String()

	x.seed(t, other, 2, "30 days", "foreign:")
	x.asScope(t, other, `UPDATE org_platform_index SET state='SUSPENDED' WHERE org_id=$1`, other)
	x.seed(t, org, 501, "30 days", "many:")
	x.escalate(t)
	if got := x.told(t, x.owner.member) + " " + x.marked(t); got != "500 500/501" {
		t.Fatalf("bounded batch: %q", got)
	}
	foreignState := `SELECT count(*)::text||'/'||count(escalated_at) FROM org_findings WHERE org_id=$1`
	var state string
	if err := x.f.Admin.QueryRow(t.Context(), foreignState, other).Scan(&state); err != nil || state != "2/0" {
		t.Fatal("a suspended company was read", state, err)
	}
	x.escalate(t)
	if got := x.told(t, x.owner.member); got != "500,1" {
		t.Fatalf("the rest: %q", got)
	}

	x.asScope(t, other, `UPDATE org_platform_index SET state='ACTIVE' WHERE org_id=$1`, other)
	x.escalate(t)
	if got := x.told(t, foreign.member); got != "2" {
		t.Fatalf("the other company: %q", got)
	}
	if got := x.told(t, x.owner.member); got != "500,1" {
		t.Fatalf("another company's findings reached this owner: %q", got)
	}
	var crossed int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_notification_notices n JOIN org_memberships m ON (m.org_id,m.id)=(n.org_id,n.membership_id)
		WHERE n.org_id<>m.org_id OR (n.org_id=$1 AND n.membership_id=$2)`, other, x.owner.member).Scan(&crossed); err != nil || crossed != 0 {
		t.Fatal("notice across companies", crossed, err)
	}
}

type failingNotices struct{}

func (failingNotices) RequestTx(context.Context, pgx.Tx, kernel.OrgScope, event.Event, []notice.Request) ([]notice.Registered, error) {
	return nil, errors.New("synthetic notice failure")
}
func (failingNotices) Dispatch(context.Context, kernel.OrgScope, pgx.Tx, event.Event) error {
	return errors.New("synthetic notice failure")
}

// A failed notice leaves nothing marked, so the next run tells it; a company
// without an owner or administrator keeps its findings for later.
func TestOverdueFindingsWaitWhenNobodyCanBeTold(t *testing.T) {
	x := escalationFixture(t)
	org := x.scope.OrgID().String()
	x.seed(t, org, 1, "16 days", "old:")
	broken := x.escalator
	broken.Notices = failingNotices{}
	if err := broken.Handle(t.Context(), escalationJob(`{"version":1}`)); err == nil {
		t.Fatal("a failed notice was hidden")
	}
	nobody := x.escalator
	nobody.Roles = []string{"SYNTHETIC_NOBODY"}
	if err := nobody.Handle(t.Context(), escalationJob(`{"version":1}`)); err != nil {
		t.Fatal(err)
	}
	if got := x.marked(t); got != "0/1" {
		t.Fatal("marked without a notice", got)
	}
	x.escalate(t)
	if got := x.marked(t) + " " + x.told(t, x.owner.member); got != "1/1 1" {
		t.Fatalf("after the failure: %q", got)
	}
	for _, payload := range []string{`{"version":2}`, `{}`, `{"version":1,"org_id":"x"}`} {
		if err := x.escalator.Handle(t.Context(), escalationJob(payload)); err == nil {
			t.Fatal("foreign payload accepted", payload)
		}
	}
}

// B-BR-EMP-850: the preference of each kind exists only with the switch.
func TestOverdueNoticeKindFollowsTheSwitch(t *testing.T) {
	x := escalationFixture(t)
	fx := x.deviceFixtureState
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	for _, on := range []bool{false, true} {
		router := chi.NewRouter()
		if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, ScheduledWork: on, Origin: deviceTestOrigin,
			CursorSecret: bytes.Repeat([]byte{47}, 32), Pool: fx.f.Runtime, Accounts: &accounts}); err != nil {
			t.Fatal(err)
		}
		person := matrixNewPerson(t, fx, router)
		matrixAssign(t, fx, person, "OWNER", "ORG", "ACTIVE")
		out := matrixCall(t, fx, router, person, x.base+"/memberships/"+person.member+"/notification-preferences/self/read", map[string]any{}, 200, "", "", nil)
		raw, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"find.finding.overdue", "fleet.tenure.ended"} {
			if got := bytes.Contains(raw, []byte(kind)); got != on {
				t.Fatal("switch "+strconv.FormatBool(on), kind, string(raw))
			}
		}
	}
}
