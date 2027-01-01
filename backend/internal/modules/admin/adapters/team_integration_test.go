//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type teamHarness struct {
	t       *testing.T
	pool    *pgxpool.Pool
	store   *Store
	service *app.Service
	owner   app.Session
	keys    int
}

func newTeam(t *testing.T) *teamHarness {
	pool := freshDB(t)
	store := NewStore(pool)
	key := syntheticKey('o')
	h := &teamHarness{t: t, pool: pool, store: store, service: &app.Service{
		Store: store, Team: store, NewID: newUUID,
		Keys: []domain.ConfiguredKey{{Hash: domain.HashKey(key), Fingerprint: domain.Fingerprint(domain.HashKey(key))}},
	}}
	h.owner = h.login(key)
	if !h.owner.Owner() {
		t.Fatal("owner session expected")
	}
	return h
}

func (h *teamHarness) login(key string) app.Session {
	h.t.Helper()
	result, err := h.service.Login(context.Background(), key, hashIP("198.51.100.7"), "req")
	if err != nil {
		h.t.Fatal(err)
	}
	session, err := h.service.Authenticate(context.Background(), result.Token)
	if err != nil {
		h.t.Fatal(err)
	}
	return session
}

func (h *teamHarness) command(session app.Session, need domain.Permission, action string) app.Mutation {
	h.keys++
	id, _ := newUUID()
	return app.Mutation{SessionID: session.ID, Need: need, Action: action, TargetType: "synthetic", Reason: "synthetic reason",
		Key: id, RequestHash: hashIP(fmt.Sprint(action, h.keys)), RequestID: "req", ClientIPHash: hashIP("198.51.100.7"), Now: time.Now()}
}

func (h *teamHarness) own(action string) app.Mutation {
	return h.command(h.owner, domain.OwnerOnly, action)
}

func (h *teamHarness) role(name string, permissions ...string) string {
	h.t.Helper()
	if _, err := h.service.SaveRole(context.Background(), h.own("role"), app.RoleInput{Name: name, Permissions: permissions}); err != nil {
		h.t.Fatal(err)
	}
	team, err := h.service.ListTeam(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	for _, role := range team.Roles {
		if role.Name == name {
			return role.ID
		}
	}
	h.t.Fatal("role not listed")
	return ""
}

func (h *teamHarness) member(name string, roles ...string) (id, key string) {
	h.t.Helper()
	invited, err := h.service.InviteMember(context.Background(), h.own("invite"), app.MemberInput{Name: name, RoleIDs: roles})
	if err != nil {
		h.t.Fatal(err)
	}
	accepted, err := h.service.AcceptInvite(context.Background(), invited.Invitation, hashIP("198.51.100.8"), "req")
	if err != nil {
		h.t.Fatal(err)
	}
	return invited.MemberID, accepted.Key
}

func (h *teamHarness) find(id string) app.Member {
	h.t.Helper()
	team, err := h.service.ListTeam(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	for _, member := range team.Members {
		if member.ID == id {
			return member
		}
	}
	h.t.Fatal("person not listed")
	return app.Member{}
}

func touch(ctx context.Context, _ pgx.Tx) (app.MutationResult, []app.AuditEvent, error) {
	return app.MutationResult{Status: 204}, nil, nil
}

func (h *teamHarness) alive(session app.Session, need domain.Permission) error {
	_, err := h.store.Mutate(context.Background(), h.command(session, need, "touch"), touch)
	return err
}

func TestTeam_BO05_BO06_InvitationBecomesOnePersonalKey(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	role := h.role("Moderação", "moderation.read", "moderation.decide")
	command := h.own("invite")
	invited, err := h.service.InviteMember(ctx, command, app.MemberInput{Name: "Ana Lúcia", RoleIDs: []string{role}})
	if err != nil || !domain.ValidSecret(domain.InviteKeyPrefix, invited.Invitation) {
		t.Fatalf("invited=%+v err=%v", invited.MemberID, err)
	}
	// A stored retry answers the same person without the value.
	again, err := h.service.InviteMember(ctx, command, app.MemberInput{Name: "Ana Lúcia", RoleIDs: []string{role}})
	if err != nil || again.MemberID != invited.MemberID || again.Invitation != "" {
		t.Fatalf("retry=%+v err=%v", again, err)
	}
	// An invitation is not a login key.
	if _, err := h.service.Login(ctx, invited.Invitation, hashIP("198.51.100.9"), "req"); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("invitation opened a session: %v", err)
	}
	accepted, err := h.service.AcceptInvite(ctx, invited.Invitation, hashIP("198.51.100.8"), "req")
	if err != nil || accepted.Name != "Ana Lúcia" || !domain.ValidSecret(domain.MemberKeyPrefix, accepted.Key) {
		t.Fatalf("name=%q err=%v", accepted.Name, err)
	}
	if _, err := h.service.AcceptInvite(ctx, invited.Invitation, hashIP("198.51.100.8"), "req"); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("invitation used twice: %v", err)
	}
	session := h.login(accepted.Key)
	if session.Owner() || session.MemberName != "Ana Lúcia" || !slices.Equal(session.Permissions, []domain.Permission{domain.ModerationRead, domain.ModerationDecide}) {
		t.Fatalf("session=%+v", session)
	}
	// Neither raw value is stored anywhere, the retry store included.
	for _, table := range []string{"backoffice_members", "admin_sessions", "admin_audit_events", "admin_idempotency"} {
		var leaked int
		query := "SELECT count(*) FROM " + table + " t WHERE t::text LIKE '%' || $1 || '%' OR t::text LIKE '%' || $2 || '%' OR t::text LIKE '%' || encode($1::bytea,'hex') || '%'"
		if err := h.pool.QueryRow(ctx, query, strings.TrimPrefix(invited.Invitation, domain.InviteKeyPrefix), strings.TrimPrefix(accepted.Key, domain.MemberKeyPrefix)).Scan(&leaked); err != nil || leaked != 0 {
			t.Fatalf("%s keeps a raw value: %d %v", table, leaked, err)
		}
	}
}

func TestTeam_BO05_ExpiredAndReplacedInvitations(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	first, err := h.service.InviteMember(ctx, h.own("invite"), app.MemberInput{Name: "Bruno"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.service.ReinviteMember(ctx, h.own("reinvite"), first.MemberID)
	if err != nil || second.Invitation == first.Invitation {
		t.Fatal("new invitation expected", err)
	}
	if _, err := h.service.AcceptInvite(ctx, first.Invitation, hashIP("198.51.100.8"), "req"); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("replaced invitation accepted: %v", err)
	}
	h.service.Clock = func() time.Time { return time.Now().Add(domain.InviteLifetime + time.Minute) }
	if _, err := h.service.AcceptInvite(ctx, second.Invitation, hashIP("198.51.100.8"), "req"); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("expired invitation accepted: %v", err)
	}
	h.service.Clock = nil
	if _, err := h.service.AcceptInvite(ctx, second.Invitation, hashIP("198.51.100.8"), "req"); err != nil {
		t.Fatal(err)
	}
}

func TestTeam_BO02_BO03_RemovedPowerStopsAtOnce(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	role := h.role("Moderação", "moderation.read", "moderation.decide")
	id, key := h.member("Carla", role)
	session := h.login(key)
	if err := h.alive(session, domain.ModerationDecide); err != nil {
		t.Fatal(err)
	}
	for _, need := range []domain.Permission{domain.ClaimsDecide, domain.OwnerOnly, ""} {
		if err := h.alive(session, need); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("%q: %v", need, err)
		}
	}
	// The session object still lists the old power; the database decides.
	if _, err := h.service.SaveRole(ctx, h.own("role-edit"), app.RoleInput{ID: role, Revision: 1, Name: "Moderação", Permissions: []string{"moderation.read"}}); err != nil {
		t.Fatal(err)
	}
	if err := h.alive(session, domain.ModerationDecide); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("removed power still works: %v", err)
	}
	if _, err := h.service.ArchiveRole(ctx, h.own("archive"), role); err != nil {
		t.Fatal(err)
	}
	if err := h.alive(session, domain.ModerationRead); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("archived role still works: %v", err)
	}
	if err := h.alive(session, domain.OwnSession); err != nil {
		t.Fatal(err)
	}
	if got := h.find(id); len(got.RoleIDs) != 0 {
		t.Fatalf("archived role listed: %v", got.RoleIDs)
	}
}

func TestTeam_BO08_SuspendReturnAndRemove(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	role := h.role("Suporte", "companies.read")
	id, key := h.member("Davi", role)
	session := h.login(key)
	if _, err := h.service.SetMemberState(ctx, h.own("suspend"), id, domain.MemberSuspended); err != nil {
		t.Fatal(err)
	}
	if err := h.alive(session, domain.CompaniesRead); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("suspended session works: %v", err)
	}
	if _, err := h.service.Login(ctx, key, hashIP("198.51.100.9"), "req"); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("suspended person logged in: %v", err)
	}
	if _, err := h.service.SetMemberState(ctx, h.own("suspend-again"), id, domain.MemberSuspended); !errors.Is(err, domain.ErrState) {
		t.Fatalf("second suspension: %v", err)
	}
	if _, err := h.service.SetMemberState(ctx, h.own("return"), id, domain.MemberActive); err != nil {
		t.Fatal(err)
	}
	session = h.login(key)
	if _, err := h.service.SetMemberState(ctx, h.own("remove"), id, domain.MemberRemoved); err != nil {
		t.Fatal(err)
	}
	if err := h.alive(session, domain.CompaniesRead); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("removed session works: %v", err)
	}
	if _, err := h.service.Login(ctx, key, hashIP("198.51.100.9"), "req"); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("removed person logged in: %v", err)
	}
	for _, state := range []string{domain.MemberActive, domain.MemberSuspended, domain.MemberRemoved} {
		if _, err := h.service.SetMemberState(ctx, h.own("back-"+state), id, state); !errors.Is(err, domain.ErrState) {
			t.Fatalf("removed person became %s: %v", state, err)
		}
	}
	if _, err := h.service.ReinviteMember(ctx, h.own("back-invite"), id); !errors.Is(err, domain.ErrState) {
		t.Fatalf("removed person invited: %v", err)
	}
	if got := h.find(id); got.State != domain.MemberRemoved || got.Name != "Davi" {
		t.Fatalf("got=%+v", got)
	}
}

func TestTeam_BO08_EndDateStopsTheSession(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	id, key := h.member("Elisa", h.role("Auditoria", "audit.read"))
	result, err := h.service.Login(ctx, key, hashIP("198.51.100.7"), "req")
	if err != nil {
		t.Fatal(err)
	}
	session, err := h.service.Authenticate(ctx, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(ctx, "UPDATE backoffice_members SET access_until = now() - interval '1 second' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Authenticate(ctx, result.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("session after the end date: %v", err)
	}
	if err := h.alive(session, domain.AuditRead); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("command after the end date: %v", err)
	}
	if _, err := h.service.Login(ctx, key, hashIP("198.51.100.9"), "req"); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("login after the end date: %v", err)
	}
}

// An invitation or a return after the end date gives nothing that works, so both
// are refused and the person stays as they were.
func TestTeam_BO05_BO08_NoWayBackAfterTheEndDate(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	id, key := h.member("Elisa", h.role("Auditoria", "audit.read"))
	end := func(until string) {
		t.Helper()
		if _, err := h.pool.Exec(ctx, "UPDATE backoffice_members SET access_until = "+until+" WHERE id = $1", id); err != nil {
			t.Fatal(err)
		}
	}
	stored := func() (state, hash string, revision int) {
		t.Helper()
		if err := h.pool.QueryRow(ctx, "SELECT state, COALESCE(key_hash, ''), revision FROM backoffice_members WHERE id = $1", id).Scan(&state, &hash, &revision); err != nil {
			t.Fatal(err)
		}
		return state, hash, revision
	}
	refused := func(state string, call func() error) {
		t.Helper()
		_, _, before := stored()
		if err := call(); !errors.Is(err, domain.ErrState) {
			t.Fatalf("%s: %v", state, err)
		}
		if got, hash, revision := stored(); got != state || hash != domain.HashKey(key) || revision != before {
			t.Fatalf("%s became %s, same key %t, revision %d after %d", state, got, hash == domain.HashKey(key), revision, before)
		}
	}
	reinvite := func() error {
		_, err := h.service.ReinviteMember(ctx, h.own("reinvite"), id)
		return err
	}
	comeBack := func() error {
		_, err := h.service.SetMemberState(ctx, h.own("return"), id, domain.MemberActive)
		return err
	}
	end("now() - interval '1 second'")
	refused(domain.MemberActive, reinvite)
	if _, err := h.service.SetMemberState(ctx, h.own("suspend"), id, domain.MemberSuspended); err != nil {
		t.Fatalf("suspension after the end date: %v", err)
	}
	refused(domain.MemberSuspended, reinvite)
	refused(domain.MemberSuspended, comeBack)
	end("now() + interval '1 hour'")
	if err := comeBack(); err != nil {
		t.Fatalf("return before the end date: %v", err)
	}
	h.login(key)
}

// A key that somebody else may have stays dead: the suspended person comes back
// with a new one (docs/security/incident-response.md, "Employee key taken").
func TestTeam_BO08_ASuspendedPersonReturnsWithANewKey(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	id, taken := h.member("Davi", h.role("Suporte", "companies.read"))
	if _, err := h.service.SetMemberState(ctx, h.own("suspend"), id, domain.MemberSuspended); err != nil {
		t.Fatal(err)
	}
	invited, err := h.service.ReinviteMember(ctx, h.own("reinvite"), id)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(when string) {
		t.Helper()
		if _, err := h.service.Login(ctx, taken, hashIP("198.51.100.9"), "req"); !errors.Is(err, domain.ErrDenied) {
			t.Fatalf("taken key %s: %v", when, err)
		}
	}
	refused("while invited")
	// A return would bring the old key back, so it needs a suspended person.
	if _, err := h.service.SetMemberState(ctx, h.own("return"), id, domain.MemberActive); !errors.Is(err, domain.ErrState) {
		t.Fatalf("return of an invited person: %v", err)
	}
	accepted, err := h.service.AcceptInvite(ctx, invited.Invitation, hashIP("198.51.100.8"), "req")
	if err != nil || accepted.Key == taken {
		t.Fatalf("new key expected: %v", err)
	}
	refused("after the return")
	if session := h.login(accepted.Key); !slices.Equal(session.Permissions, []domain.Permission{domain.CompaniesRead}) {
		t.Fatalf("session=%+v", session)
	}
}

// A login holds the person and then ends the session that the browser sent
// (ADM-05), as a suspension does. A command that needs a recent sign-in takes the
// same order: the other one is a deadlock, and one of the two answers 503.
func TestTeam_BO03_AFreshCommandLocksThePersonBeforeTheSession(t *testing.T) {
	h := newTeam(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	id, key := h.member("Rita", h.role("Empresas", string(domain.CompaniesManage)))
	session := h.login(key)
	command := h.command(session, domain.CompaniesManage, "touch")
	login, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(login)
	if _, err := login.Exec(ctx, "SELECT 1 FROM backoffice_members WHERE id = $1 FOR UPDATE", id); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := h.store.MutateFresh(ctx, command, touch)
		done <- err
	}()
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		if err := h.pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := login.Exec(ctx, "UPDATE admin_sessions SET revoked_at = clock_timestamp() WHERE id = $1", session.ID); err != nil {
		t.Fatalf("the login cannot end the session: %v", err)
	}
	if err := login.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("command of the ended session: %v", err)
	}
	// Signing in again would not help a person who does not hold the power.
	old := h.login(key)
	if _, err := h.pool.Exec(ctx, "UPDATE admin_sessions SET created_at = created_at - interval '16 minutes' WHERE id = $1", old.ID); err != nil {
		t.Fatal(err)
	}
	for need, want := range map[domain.Permission]error{domain.CompaniesManage: domain.ErrSignInAge, domain.OwnerOnly: domain.ErrForbidden} {
		if _, err := h.store.MutateFresh(ctx, h.command(old, need, "touch"), touch); !errors.Is(err, want) {
			t.Fatalf("old sign-in, need %q: %v", need, err)
		}
	}
}

// A refused request is not activity (ADM-05): a session that its person could
// not use goes idle, and a later end date does not bring it back.
func TestTeam_BO08_RefusedRequestsDoNotKeepASessionAlive(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	role := h.role("Auditoria", "audit.read")
	id, key := h.member("Elisa", role)
	result, err := h.service.Login(ctx, key, hashIP("198.51.100.7"), "req")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	at := func(minutes int) (app.Session, error) {
		return h.store.Authenticate(ctx, result.Token, start.Add(time.Duration(minutes)*time.Minute))
	}
	until := func(end *time.Time) {
		t.Helper()
		if _, err := h.service.EditMember(ctx, h.own("edit"), app.MemberInput{
			ID: id, Revision: h.find(id).Revision, Name: "Elisa", RoleIDs: []string{role}, AccessUntil: end,
		}); err != nil {
			t.Fatal(err)
		}
	}
	session, err := at(0)
	if err != nil {
		t.Fatal(err)
	}
	end := start.Add(time.Minute)
	until(&end)
	for _, minutes := range []int{25, 50} {
		if _, err := at(minutes); !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("minute %d after the end date: %v", minutes, err)
		}
		var seen time.Time
		if err := h.pool.QueryRow(ctx, "SELECT last_seen_at FROM admin_sessions WHERE id = $1", session.ID).Scan(&seen); err != nil {
			t.Fatal(err)
		}
		if !seen.Equal(session.LastSeenAt) {
			t.Fatalf("the refused request of minute %d counted as activity: %s, want %s", minutes, seen, session.LastSeenAt)
		}
	}
	until(nil)
	if _, err := at(55); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("an idle session works again: %v", err)
	}
	// Inside the idle time the same person goes on with the same session.
	if _, err := at(20); err != nil {
		t.Fatalf("session inside the idle time: %v", err)
	}
}

func TestTeam_BO03_RemovalAndCommandNeverBothWin(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	role := h.role("Empresas", "companies.manage")
	id, key := h.member("Fábio", role)
	session := h.login(key)
	entered, release := make(chan struct{}), make(chan struct{})
	command, removal := h.command(session, domain.CompaniesManage, "slow"), h.own("remove")
	var wait sync.WaitGroup
	var commandErr, removalErr error
	wait.Go(func() {
		_, commandErr = h.store.Mutate(ctx, command, func(ctx context.Context, tx pgx.Tx) (app.MutationResult, []app.AuditEvent, error) {
			close(entered)
			<-release
			return touch(ctx, tx)
		})
	})
	<-entered
	removed := make(chan struct{})
	wait.Go(func() {
		defer close(removed)
		_, removalErr = h.service.SetMemberState(ctx, removal, id, domain.MemberRemoved)
	})
	select {
	case <-removed:
		t.Fatal("removal did not wait for the running command")
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	wait.Wait()
	if commandErr != nil || removalErr != nil {
		t.Fatal(commandErr, removalErr)
	}
	if err := h.alive(session, domain.CompaniesManage); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("command after the removal: %v", err)
	}
	// The retry of a stored answer passes the same check.
	if _, err := h.store.Mutate(ctx, command, touch); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("stored retry after the removal: %v", err)
	}
}

// A role edit that is committing makes a command of its holder wait and then
// refuse: the command never acts on the power that just left (B-BR-BO-03).
func TestTeam_BO03_RoleEditAndCommandNeverBothWin(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	role := h.role("Moderação", "moderation.read", "moderation.decide")
	_, key := h.member("Ana Lúcia", role)
	session := h.login(key)
	edit, err := h.store.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(edit)
	if _, err := edit.Exec(ctx, `UPDATE backoffice_roles SET permissions='{moderation.read}' WHERE id=$1`, role); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- h.alive(session, "moderation.decide") }()
	select {
	case err := <-done:
		t.Fatalf("the command did not wait for the edit: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := edit.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("a removed power still acted: %v", err)
	}
}

func TestTeam_BO09_BO11_ConflictsAndLimits(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	role := h.role("Fórum", "forum.read")
	save := func(in app.RoleInput) error {
		_, err := h.service.SaveRole(ctx, h.own("role"), in)
		return err
	}
	if err := save(app.RoleInput{Name: "fórum", Permissions: []string{"forum.read"}}); !errors.Is(err, domain.ErrNameTaken) {
		t.Fatalf("same name: %v", err)
	}
	if err := save(app.RoleInput{ID: role, Revision: 7, Name: "Fórum", Permissions: []string{"forum.read"}}); !errors.Is(err, domain.ErrStale) {
		t.Fatalf("stale role: %v", err)
	}
	unknown, _ := newUUID()
	if err := save(app.RoleInput{ID: unknown, Revision: 1, Name: "Outro", Permissions: []string{"forum.read"}}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown role: %v", err)
	}
	invite := func(in app.MemberInput) error {
		_, err := h.service.InviteMember(ctx, h.own("invite"), in)
		return err
	}
	if err := invite(app.MemberInput{Name: "Gil", RoleIDs: []string{unknown}}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown role accepted: %v", err)
	}
	if err := invite(app.MemberInput{Name: "Gil", AccountID: unknown}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown account accepted: %v", err)
	}
	past := time.Now().Add(-time.Hour)
	if err := invite(app.MemberInput{Name: "Gil", AccessUntil: &past}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("past end date accepted: %v", err)
	}
	id, _ := h.member("Gil", role)
	edit := app.MemberInput{ID: id, Revision: h.find(id).Revision, Name: "Gilberto", RoleIDs: []string{role}}
	if _, err := h.service.EditMember(ctx, h.own("edit"), edit); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.EditMember(ctx, h.own("edit"), edit); !errors.Is(err, domain.ErrStale) {
		t.Fatalf("stale person: %v", err)
	}
	if _, err := h.pool.Exec(ctx, `INSERT INTO backoffice_members (id,name,state,invite_hash,invite_expires_at,created_at,updated_at)
		SELECT gen_random_uuid(),'Pessoa '||n,'INVITED',encode(sha256(n::text::bytea),'hex'),now()+interval '1 day',now(),now()
		FROM generate_series(1,$1) n`, domain.MaxMembers-1); err != nil {
		t.Fatal(err)
	}
	if err := invite(app.MemberInput{Name: "Mais um"}); !errors.Is(err, domain.ErrLimit) {
		t.Fatalf("limit: %v", err)
	}
}

func TestTeam_BO11_FiftyActiveRoles(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	if domain.MaxRoles != 50 {
		t.Fatalf("the rule says 50, the code %d", domain.MaxRoles)
	}
	if _, err := h.pool.Exec(ctx, `INSERT INTO backoffice_roles (id,name,permissions,created_at,updated_at)
		SELECT gen_random_uuid(),'Papel '||n,'{forum.read}',now(),now() FROM generate_series(1,49) n`); err != nil {
		t.Fatal(err)
	}
	last := h.role("Papel 50", "forum.read")
	save := func() error {
		_, err := h.service.SaveRole(ctx, h.own("role"), app.RoleInput{Name: "Papel 51", Permissions: []string{"forum.read"}})
		return err
	}
	if err := save(); !errors.Is(err, domain.ErrLimit) {
		t.Fatalf("the role after the fiftieth: %v", err)
	}
	// Only active roles count: an archived one gives its place back.
	if _, err := h.service.ArchiveRole(ctx, h.own("role"), last); err != nil {
		t.Fatal(err)
	}
	if err := save(); err != nil {
		t.Fatalf("the place of an archived role: %v", err)
	}
	if err := save(); !errors.Is(err, domain.ErrLimit) {
		t.Fatalf("full again: %v", err)
	}
}

func TestTeam_BO07_WrongPersonalKeysSpendTheSameLimit(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	ip := hashIP("203.0.113.77")
	for i := range ipFailureLimit {
		var err error
		if i%2 == 0 {
			_, err = h.service.AcceptInvite(ctx, "not an invitation", ip, "req")
		} else {
			_, err = h.service.Login(ctx, domain.MemberKeyPrefix+strings.Repeat("A", 43), ip, "req")
		}
		if !errors.Is(err, domain.ErrDenied) {
			t.Fatal(err)
		}
	}
	_, key := h.member("Hugo")
	if _, err := h.service.Login(ctx, key, ip, "req"); !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("valid key inside the block: %v", err)
	}
}

func TestTeam_BO10_AuditNamesThePerson(t *testing.T) {
	h := newTeam(t)
	_, key := h.member("Inês", h.role("Uso", "usage.read"))
	session := h.login(key)
	if err := h.alive(session, domain.UsageRead); err != nil {
		t.Fatal(err)
	}
	events, err := h.service.AdminListAudit(context.Background(), app.AuditFilter{Action: "touch", Limit: 5})
	if err != nil || len(events) != 1 || events[0].MemberName != "Inês" {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	owned, err := h.service.AdminListAudit(context.Background(), app.AuditFilter{Action: "invite", Limit: 5})
	if err != nil || len(owned) != 1 || owned[0].MemberName != "" {
		t.Fatalf("owner events=%+v err=%v", owned, err)
	}
}

func TestTeam_ADM10_AuditFiltersByPerson(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	role := h.role("Uso", "usage.read")
	who := map[string]string{app.AuditByOwner: ""}
	if err := h.alive(h.owner, domain.UsageRead); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Inês", "Hugo"} {
		id, key := h.member(name, role)
		who[id] = name
		if err := h.alive(h.login(key), domain.UsageRead); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.service.Login(ctx, syntheticKey('x'), hashIP("198.51.100.9"), "req"); !errors.Is(err, domain.ErrDenied) {
		t.Fatal(err)
	}
	read := func(filter app.AuditFilter) []app.AuditRecord {
		t.Helper()
		filter.Limit = 100
		events, err := h.service.AdminListAudit(ctx, filter)
		if err != nil {
			t.Fatal(err)
		}
		return events
	}
	for member, name := range who {
		if touched := read(app.AuditFilter{Member: member, Action: "touch"}); len(touched) != 1 {
			t.Fatalf("%s: %d commands", member, len(touched))
		}
		id := member
		if member == app.AuditByOwner {
			id = ""
		}
		for _, event := range read(app.AuditFilter{Member: member}) {
			if event.MemberID != id || event.MemberName != name || event.SessionID == "" || event.Action == "admin.login.failed" {
				t.Fatalf("%s: event of somebody else: %+v", member, event)
			}
		}
	}
	if failed := read(app.AuditFilter{Action: "admin.login.failed"}); len(failed) != 1 || failed[0].MemberID != "" {
		t.Fatalf("failed logins without a filter: %+v", failed)
	}
	if _, err := h.service.AdminListAudit(ctx, app.AuditFilter{Member: "somebody", Limit: 1}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown shape: %v", err)
	}
}

// Taking a role away is as visible in the audit as giving it.
func TestTeam_BO10_AuditKeepsTheRolesBeforeAndAfter(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	usage, photos := h.role("Uso", "usage.read"), h.role("Revisor de fotos", "coins.review")
	id, _ := h.member("Inês", usage)
	edit := func(action string, roles ...string) {
		if _, err := h.service.EditMember(ctx, h.own(action), app.MemberInput{ID: id, Revision: h.find(id).Revision, Name: "Inês", RoleIDs: roles}); err != nil {
			t.Fatal(err)
		}
	}
	edit("give", usage, photos)
	edit("take", usage)
	if _, err := h.service.SetMemberState(ctx, h.own("leave"), id, domain.MemberRemoved); err != nil {
		t.Fatal(err)
	}
	for action, want := range map[string][2]int{"give": {1, 2}, "take": {2, 1}, "leave": {1, 0}} {
		var before, after int
		if err := h.pool.QueryRow(ctx, `SELECT COALESCE(jsonb_array_length(before->'role_ids'),0),COALESCE(jsonb_array_length(after->'role_ids'),0) FROM admin_audit_events WHERE action=$1`, action).Scan(&before, &after); err != nil {
			t.Fatal(err)
		}
		if got := [2]int{before, after}; got != want {
			t.Errorf("%s: %v roles before and after, want %v", action, got, want)
		}
	}
}

func TestCrashPermissionWithRuntimeRole(t *testing.T) {
	h := newTeam(t)
	_, key := h.member("Reviewer", h.role("Crash review", "crashes.read"))
	reviewer := h.login(key)
	if err := h.alive(reviewer, domain.CrashesRead); err != nil {
		t.Fatal(err)
	}
	if err := h.alive(reviewer, domain.UsageRead); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("usage unexpectedly available: %v", err)
	}
	_, other := h.member("Analyst", h.role("Counts", "usage.read"))
	if err := h.alive(h.login(other), domain.CrashesRead); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("diagnostics unexpectedly available: %v", err)
	}
}
