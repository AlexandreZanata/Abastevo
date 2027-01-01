//go:build integration

package adapters

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	entdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/domain"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	adminadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/domain"
	entadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/adapters"
	staffadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/staff/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func freshDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("explicit disposable PostGIS DSN required")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatal("literal loopback test DSN required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("disposable database unavailable")
	}
	name := fmt.Sprintf("contributor_test_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	admin.Close(ctx)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		admin, err := pgx.Connect(ctx, dsn)
		if err != nil {
			t.Error("cleanup connection failed")
			return
		}
		defer admin.Close(ctx)
		if _, err = admin.Exec(ctx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	u.Path = "/" + name
	if _, err = migratetest.Apply(ctx, u.String(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func newID(t *testing.T) string {
	t.Helper()
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	raw := hex.EncodeToString(b[:])
	return raw[0:8] + "-" + raw[8:12] + "-" + raw[12:16] + "-" + raw[16:20] + "-" + raw[20:32]
}

func seedAccount(t *testing.T, pool *pgxpool.Pool, status string) string {
	t.Helper()
	id := newID(t)
	if _, err := pool.Exec(context.Background(), "INSERT INTO accounts(id,alias,status) VALUES($1,$2,$3)", id, "synthetic-"+id, status); err != nil {
		t.Fatal(err)
	}
	return id
}

type fakeGitHub struct {
	logins []string
	gist   domain.Gist
	err    error
	asked  *[]string // the gist IDs asked for, when set
}

func (f fakeGitHub) Contributors(context.Context) ([]string, string, error) {
	return f.logins, "", f.err
}
func (f fakeGitHub) Gist(_ context.Context, id string) (domain.Gist, error) {
	if f.asked != nil {
		*f.asked = append(*f.asked, id)
	}
	return f.gist, f.err
}

func testService(t *testing.T, pool *pgxpool.Pool, github fakeGitHub, now time.Time) *application.Service {
	t.Helper()
	return &application.Service{
		Store: NewStore(pool), GitHub: github, Grants: entadapters.NewStore(pool),
		Repo: "owner/repo", Clock: func() time.Time { return now }, NewID: func() (string, error) { return newID(t), nil },
	}
}

func seedClaim(t *testing.T, pool *pgxpool.Pool, accountID, login, state, proof string, created, expires time.Time) string {
	t.Helper()
	id := newID(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO contributor_claims
		(id,account_id,operation_id,github_login,code,state,proof_status,created_at,expires_at)
		VALUES($1,$2,$3,$4,'abastevo-contributor-ABCDEFGHIJKLMNOP',$5,$6,$7,$8)`,
		id, accountID, newID(t), login, state, proof, created, expires); err != nil {
		t.Fatal(err)
	}
	return id
}

// assertAuditHasNoClaimSecrets is CTB-13: decided claims clear their code and
// audit rows must not keep a copy of it (or the operation id). A grant is
// written in its documented form, which has no session of its own.
func assertAuditHasNoClaimSecrets(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var leaks int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM admin_audit_events
		WHERE coalesce(before::text, '') || coalesce(after::text, '') LIKE '%abastevo-contributor-%'
		   OR coalesce(before::text, '') || coalesce(after::text, '') LIKE '%OperationID%'
		   OR coalesce(before::text, '') || coalesce(after::text, '') LIKE '%operation_id%'
		   OR coalesce(before::text, '') || coalesce(after::text, '') LIKE '%SessionID%'`).Scan(&leaks); err != nil || leaks != 0 {
		t.Fatalf("audit rows with claim secrets=%d err=%v", leaks, err)
	}
}

func adminSession(t *testing.T, pool *pgxpool.Pool, now time.Time) (adminapp.Session, *adminadapters.Store) {
	t.Helper()
	store := adminadapters.NewStore(pool)
	key := "abv_admin_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	presented := admindomain.HashKey(key)
	result, err := store.Login(context.Background(), adminapp.LoginInput{
		PresentedHash: presented, IPHash: strings.Repeat("a", 64), Now: now,
		Verify: func() (string, bool) { return admindomain.Fingerprint(presented), true },
	})
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.Authenticate(context.Background(), result.Token, now)
	if err != nil {
		t.Fatal(err)
	}
	return session, store
}

func mutation(sessionID string) adminapp.Mutation {
	return adminapp.Mutation{
		SessionID: sessionID, Action: "contributor.claim.approve", TargetType: "contributor_claim",
		TargetID: newIDForMutation(), Reason: "synthetic approval reason", Key: newIDForMutation(),
		RequestHash: strings.Repeat("a", 64), RequestID: "synthetic-request",
		ClientIPHash: strings.Repeat("b", 64), Now: time.Now().UTC(),
	}
}

var mutationCounter int

func newIDForMutation() string {
	mutationCounter++
	return fmt.Sprintf("11111111-1111-4111-8111-%012d", mutationCounter)
}

// TestClaim_CTB03_CTB07_QuotaExpiryAndReplay covers claim quotas, open-claim
// uniqueness, expiry and operation replay.
func TestClaim_CTB03_CTB07_QuotaExpiryAndReplay(t *testing.T) {
	pool := freshDB(t)
	accountID := seedAccount(t, pool, "active")
	now := time.Now().UTC().Truncate(time.Microsecond)
	service := testService(t, pool, fakeGitHub{}, now)
	ctx := context.Background()
	op := newID(t)
	first, err := service.CreateClaim(ctx, accountID, "octocat", op)
	if err != nil || !domain.ValidClaimCode(first.Code) {
		t.Fatalf("first claim=%+v err=%v", first, err)
	}
	replay, err := service.CreateClaim(ctx, accountID, "octocat", op)
	if err != nil || replay.ID != first.ID || replay.Code != first.Code {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	if _, err := service.CreateClaim(ctx, accountID, "other", newID(t)); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("open claim err=%v", err)
	}
	if _, err := service.WithdrawClaim(ctx, accountID, first.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		claim, err := service.CreateClaim(ctx, accountID, fmt.Sprintf("user-%d", i), newID(t))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.WithdrawClaim(ctx, accountID, claim.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.CreateClaim(ctx, accountID, "too-many", newID(t)); !errors.Is(err, domain.ErrQuota) {
		t.Fatalf("fourth claim err=%v", err)
	}
	expiredID := seedClaim(t, pool, accountID, "expired-user", "PENDING", "UNVERIFIED", now.Add(-time.Hour), now.Add(-time.Minute))
	claims, err := service.ListOwnClaims(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, claim := range claims {
		if claim.ID == expiredID {
			found = claim.State == domain.ClaimExpired
		}
	}
	if !found {
		t.Fatal("expired claim not projected")
	}
}

// TestClaim_CTB04_Proof covers owner mismatch, code absence and GitHub errors.
func TestClaim_CTB04_Proof(t *testing.T) {
	pool := freshDB(t)
	accountID := seedAccount(t, pool, "active")
	now := time.Now().UTC().Truncate(time.Microsecond)
	service := testService(t, pool, fakeGitHub{gist: domain.Gist{Owner: "octocat", Files: []string{"no code"}}}, now)
	claim, err := service.CreateClaim(context.Background(), accountID, "octocat", newID(t))
	if err != nil {
		t.Fatal(err)
	}
	// Only a gist ID is a question for GitHub; the claim keeps what it had.
	var asked []string
	service.GitHub = fakeGitHub{asked: &asked}
	for _, other := range []string{"", "..", "public", "starred", "https://gist.github.com/octocat/a1"} {
		if _, err := service.SetClaimProof(context.Background(), accountID, claim.ID, other); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("%q: err=%v", other, err)
		}
	}
	if own, err := service.ListOwnClaims(context.Background(), accountID); err != nil || len(own) != 1 || own[0].GistID != "" || len(asked) != 0 {
		t.Fatalf("claims=%+v err=%v asked=%v", own, err, asked)
	}
	service.GitHub = fakeGitHub{gist: domain.Gist{Owner: "octocat", Files: []string{"no code"}}, asked: &asked}
	updated, err := service.SetClaimProof(context.Background(), accountID, claim.ID, "a1")
	if err != nil || updated.ProofStatus != domain.ProofUnverified || updated.GistID != "a1" || !slices.Equal(asked, []string{"a1"}) {
		t.Fatalf("missing code proof=%+v err=%v asked=%v", updated, err, asked)
	}
	service.GitHub = fakeGitHub{gist: domain.Gist{Owner: "octocat", Files: []string{"x " + claim.Code + " y"}}}
	updated, err = service.SetClaimProof(context.Background(), accountID, claim.ID, "A2")
	if err != nil || updated.ProofStatus != domain.ProofVerified {
		t.Fatalf("verified proof=%+v err=%v", updated, err)
	}
	service.GitHub = fakeGitHub{err: ErrGitHubUnavailable}
	updated, err = service.SetClaimProof(context.Background(), accountID, claim.ID, "a3")
	if err != nil || updated.ProofStatus != domain.ProofUnverified {
		t.Fatalf("github down proof=%+v err=%v", updated, err)
	}
}

// TestApproval_CTB05_CTB06_AtomicGrantAndLink covers approval and idempotent
// replay, including the override rule.
func TestApproval_CTB05_CTB06_AtomicGrantAndLink(t *testing.T) {
	pool := freshDB(t)
	accountID := seedAccount(t, pool, "active")
	now := time.Now().UTC().Truncate(time.Microsecond)
	session, adminStore := adminSession(t, pool, now)
	service := testService(t, pool, fakeGitHub{logins: []string{"octocat"}}, now)
	service.Runner = adminStore
	claimID := seedClaim(t, pool, accountID, "octocat", "PENDING", "VERIFIED", now.Add(-time.Minute), now.Add(time.Hour))
	m := mutation(session.ID)
	m.TargetID = claimID
	result, err := service.ApproveClaim(context.Background(), m, claimID, false)
	if err != nil || result.Claim.State != domain.ClaimApproved || result.Grant == nil || result.Login != "octocat" {
		t.Fatalf("approve=%+v err=%v", result, err)
	}
	var grantState, link string
	if err := pool.QueryRow(context.Background(), "SELECT state FROM entitlement_grants WHERE account_id=$1 AND tier='CONTRIBUTOR'", accountID).Scan(&grantState); err != nil || grantState != "ACTIVE" {
		t.Fatalf("grant=%q err=%v", grantState, err)
	}
	if err := pool.QueryRow(context.Background(), "SELECT github_login FROM contributor_github_links WHERE account_id=$1 AND revoked_at IS NULL", accountID).Scan(&link); err != nil || link != "octocat" {
		t.Fatalf("link=%q err=%v", link, err)
	}
	var audits int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM admin_audit_events WHERE action IN ('contributor.claim.approve','admin.grant.create','contributor.github.link')").Scan(&audits); err != nil || audits != 3 {
		t.Fatalf("audits=%d err=%v", audits, err)
	}
	assertAuditHasNoClaimSecrets(t, pool)
	replay, err := service.ApproveClaim(context.Background(), m, claimID, false)
	if err != nil || replay.Claim.ID != result.Claim.ID || replay.Grant == nil || replay.Grant.ID != result.Grant.ID {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}

	secondAccount := seedAccount(t, pool, "active")
	secondClaim := seedClaim(t, pool, secondAccount, "absent-user", "PENDING", "UNVERIFIED", now.Add(-time.Minute), now.Add(time.Hour))
	m2 := mutation(session.ID)
	m2.TargetID = secondClaim
	if _, err := service.ApproveClaim(context.Background(), m2, secondClaim, false); !errors.Is(err, domain.ErrOverrideRequired) {
		t.Fatalf("override err=%v", err)
	}
	adminStore2 := adminStore
	service.Runner = adminStore2
	if _, err := service.ApproveClaim(context.Background(), m2, secondClaim, true); err != nil {
		t.Fatalf("override approval err=%v", err)
	}
}

// TestApproval_CTB05_CTB06_KeepsTheSameLink: an account linked before to the
// login of its claim is approved with that link; another login of the account,
// or the login of another account, is still a conflict.
func TestApproval_CTB05_CTB06_KeepsTheSameLink(t *testing.T) {
	pool, ctx := freshDB(t), context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	session, adminStore := adminSession(t, pool, now)
	service := testService(t, pool, fakeGitHub{logins: []string{"octocat", "hubot"}}, now)
	service.Runner = adminStore
	link := func(accountID, login string) error {
		m := mutation(session.ID)
		m.Action, m.TargetType, m.TargetID = "contributor.github.link", "account", accountID
		_, err := service.LinkGitHub(ctx, m, accountID, login, false)
		return err
	}
	approve := func(accountID, login string) (application.ApproveResult, string, error) {
		claimID := seedClaim(t, pool, accountID, login, "PENDING", "VERIFIED", now.Add(-time.Minute), now.Add(time.Hour))
		m := mutation(session.ID)
		m.TargetID = claimID
		result, err := service.ApproveClaim(ctx, m, claimID, false)
		return result, claimID, err
	}
	facts := func(accountID, claimID string) (got string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT concat_ws(' ',(SELECT state FROM contributor_claims WHERE id=$2),
			(SELECT count(*) FROM entitlement_grants WHERE account_id=$1 AND tier='CONTRIBUTOR' AND state='ACTIVE'),
			(SELECT COALESCE(string_agg(github_login||CASE WHEN revoked_at IS NULL THEN '' ELSE ' revoked' END,','),'-') FROM contributor_github_links WHERE account_id=$1),
			(SELECT count(*) FROM admin_audit_events WHERE action='contributor.github.link' AND target_id=$1::text))`, accountID, claimID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	linked, other := seedAccount(t, pool, "active"), seedAccount(t, pool, "active")
	if err := link(linked, "octocat"); err != nil {
		t.Fatal(err)
	}
	result, claimID, err := approve(linked, "octocat")
	if err != nil || result.Login != "octocat" || result.Grant == nil || result.Claim.State != domain.ClaimApproved {
		t.Fatalf("approve=%+v err=%v", result, err)
	}
	if got := facts(linked, claimID); got != "APPROVED 1 octocat 1" {
		t.Fatalf("same login: %q", got)
	}
	for name, accountID := range map[string]string{"another login of the account": linked, "the login of another account": other} {
		login := "octocat"
		if accountID == linked {
			login = "hubot"
		}
		before := facts(accountID, claimID)
		if _, refused, err := approve(accountID, login); !errors.Is(err, domain.ErrConflict) {
			t.Errorf("%s: err=%v", name, err)
		} else if got, want := facts(accountID, refused), strings.Replace(before, "APPROVED", "PENDING", 1); got != want {
			t.Errorf("%s left %q, want %q", name, got, want)
		}
	}
	// A direct link does not change: it is never repeated.
	if err := link(linked, "octocat"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("second direct link err=%v", err)
	}
}

// TestApproval_CTB05_LapsedContributorGrant: an expired CONTRIBUTOR grant
// (still ACTIVE by state) is superseded as "expired" and approval creates a
// fresh grant instead of failing on the active partial unique index.
func TestApproval_CTB05_LapsedContributorGrant(t *testing.T) {
	pool := freshDB(t)
	accountID := seedAccount(t, pool, "active")
	now := time.Now().UTC().Truncate(time.Microsecond)
	session, adminStore := adminSession(t, pool, now)
	service := testService(t, pool, fakeGitHub{logins: []string{"octocat"}}, now)
	service.Runner = adminStore
	lapsedID := newID(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO entitlement_grants
		(id,account_id,tier,policy_version,state,start_at,end_at,reason,created_session_id)
		VALUES($1,$2,'CONTRIBUTOR',1,'ACTIVE',$3,$4,'synthetic lapsed grant',$5)`,
		lapsedID, accountID, now.Add(-3*time.Hour), now.Add(-time.Minute), session.ID); err != nil {
		t.Fatal(err)
	}
	claimID := seedClaim(t, pool, accountID, "octocat", "PENDING", "VERIFIED", now.Add(-time.Minute), now.Add(time.Hour))
	m := mutation(session.ID)
	m.TargetID = claimID
	result, err := service.ApproveClaim(context.Background(), m, claimID, false)
	if err != nil || result.Grant == nil || result.Grant.ID == lapsedID {
		t.Fatalf("approve=%+v err=%v", result, err)
	}
	var state, reason string
	if err := pool.QueryRow(context.Background(), "SELECT state, revoke_reason FROM entitlement_grants WHERE id=$1", lapsedID).Scan(&state, &reason); err != nil || state != "REVOKED" || reason != entdomain.ExpiredRevokeReason {
		t.Fatalf("lapsed state=%s reason=%s err=%v", state, reason, err)
	}
}

// TestReadProfile_STF05_NoProfileHasEmptyRoles: the owner read answers an
// empty roles array, never null, when no profile exists.
func TestReadProfile_STF05_NoProfileHasEmptyRoles(t *testing.T) {
	pool := freshDB(t)
	accountID := seedAccount(t, pool, "active")
	service := testService(t, pool, fakeGitHub{}, time.Now().UTC())
	result, err := service.ReadProfile(context.Background(), accountID)
	if err != nil || result.Found || result.Roles == nil {
		t.Fatalf("read=%+v err=%v", result, err)
	}
	// STF-05: a role holder without a contributor profile still reads roles.
	service.Roles = staffadapters.NewStore(pool)
	if _, err := pool.Exec(context.Background(), `INSERT INTO staff_assignments(id,account_id,role,state,start_at,end_at,reason) VALUES($1,$2,'support_agent','ACTIVE',clock_timestamp()-interval '1 minute',NULL,'synthetic staff assignment')`, newID(t), accountID); err != nil {
		t.Fatal(err)
	}
	result, err = service.ReadProfile(context.Background(), accountID)
	if err != nil || result.Found || len(result.Roles) != 1 {
		t.Fatalf("role holder read=%+v err=%v", result, err)
	}
}

// TestLink_CTB06_ConcurrentUnique covers one login mapping to one account.
func TestLink_CTB06_ConcurrentUnique(t *testing.T) {
	pool := freshDB(t)
	first, second := seedAccount(t, pool, "active"), seedAccount(t, pool, "active")
	store := NewStore(pool)
	now := time.Now().UTC().Truncate(time.Microsecond)
	start := make(chan struct{})
	type outcome struct{ err error }
	results := make(chan outcome, 2)
	var wg sync.WaitGroup
	for _, accountID := range []string{first, second} {
		wg.Add(1)
		go func(accountID string) {
			defer wg.Done()
			<-start
			err := store.RunInTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
				_, err := store.InsertGitHubLink(ctx, tx, accountID, "octocat", now)
				return err
			})
			results <- outcome{err}
		}(accountID)
	}
	close(start)
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for result := range results {
		switch {
		case result.err == nil:
			success++
		case errors.Is(result.err, domain.ErrConflict):
			conflict++
		default:
			t.Fatalf("unexpected err=%v", result.err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("success=%d conflict=%d", success, conflict)
	}
}

// TestLink_CTB06_OneLoginForOneAccount covers the other half of CTB-06: two logins asked at once for one account.
func TestLink_CTB06_OneLoginForOneAccount(t *testing.T) {
	pool := freshDB(t)
	account := seedAccount(t, pool, "active")
	store := NewStore(pool)
	now := time.Now().UTC().Truncate(time.Microsecond)
	link := func(login string) error {
		return store.RunInTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
			_, err := store.InsertGitHubLink(ctx, tx, account, login, now)
			return err
		})
	}
	results := make(chan error, 2)
	start := make(chan struct{})
	for _, login := range []string{"octocat", "hubot"} {
		go func() {
			<-start
			results <- link(login)
		}()
	}
	close(start)
	first, second := <-results, <-results
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), domain.ErrConflict) {
		t.Fatalf("one link and one conflict expected: %v, %v", first, second)
	}
	// Only active links count: after a revocation the account may take another login.
	if _, err := pool.Exec(context.Background(), `UPDATE contributor_github_links SET revoked_at = now() WHERE account_id = $1`, account); err != nil {
		t.Fatal(err)
	}
	if err := link("monalisa"); err != nil {
		t.Fatalf("a login after the revocation: %v", err)
	}
}

// TestProfile_CTB08_CTB12 covers capability, consent, edit quota and links.
func TestProfile_CTB08_CTB12(t *testing.T) {
	pool := freshDB(t)
	accountID := seedAccount(t, pool, "active")
	now := time.Now().UTC().Truncate(time.Microsecond)
	service := testService(t, pool, fakeGitHub{}, now)
	service.RequireCapability = func(context.Context, pgx.Tx, string) error { return domain.ErrForbidden }
	if _, err := service.UpsertProfile(context.Background(), accountID, "Ana", nil, domain.VisibilityHidden, false, false); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("capability err=%v", err)
	}
	service.RequireCapability = func(context.Context, pgx.Tx, string) error { return nil }
	service.Roles = staffadapters.NewStore(pool)
	if _, err := pool.Exec(context.Background(), `INSERT INTO staff_assignments(id,account_id,role,state,start_at,end_at,reason) VALUES($1,$2,'support_agent','ACTIVE',$3,NULL,'synthetic staff assignment')`, newID(t), accountID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := service.UpsertProfile(context.Background(), accountID, "Ana", nil, domain.VisibilityPublic, false, false); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("consent err=%v", err)
	}
	links := []domain.Link{{Platform: "github", Handle: "octocat"}, {Platform: "x", Handle: "user_1"}}
	for i := 0; i < domain.MaxProfileEdits; i++ {
		if _, err := service.UpsertProfile(context.Background(), accountID, fmt.Sprintf("Ana %d", i), links, domain.VisibilityPublic, true, false); err != nil {
			t.Fatalf("edit %d err=%v", i, err)
		}
	}
	if _, err := service.UpsertProfile(context.Background(), accountID, "Ana too many", links, domain.VisibilityPublic, true, false); !errors.Is(err, domain.ErrQuota) {
		t.Fatalf("quota err=%v", err)
	}
	result, err := service.ReadProfile(context.Background(), accountID)
	if err != nil || !result.Found || result.Profile.Visibility != domain.VisibilityPublic || len(result.Links) != 2 {
		t.Fatalf("read profile=%+v err=%v", result, err)
	}
	if len(result.Roles) != 1 || result.Roles[0] != "Suporte" {
		t.Fatalf("owner roles=%v", result.Roles)
	}
}

// TestPublicList_CTB09_CTB10 covers public filters and stable pagination.
func TestPublicList_CTB09_CTB10(t *testing.T) {
	pool := freshDB(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	store := NewStore(pool)
	ctx := context.Background()
	add := func(name, visibility string, public bool, hidden bool, grantState string) string {
		accountID := seedAccount(t, pool, "active")
		if _, err := pool.Exec(ctx, `INSERT INTO contributor_profiles
			(account_id,display_name,visibility,public_consent,hidden_by_admin,hidden_reason)
			VALUES($1,$2,$3,$4,$5,$6)`, accountID, name, visibility, public, hidden, map[bool]any{true: "synthetic hide", false: nil}[hidden]); err != nil {
			t.Fatal(err)
		}
		grantID := newID(t)
		if _, err := pool.Exec(ctx, `INSERT INTO entitlement_grants
			(id,account_id,tier,policy_version,state,start_at,end_at,reason)
			VALUES($1,$2,'CONTRIBUTOR',1,'ACTIVE',$3,NULL,'synthetic public grant')`,
			grantID, accountID, now.Add(-time.Duration(len(name))*time.Minute)); err != nil {
			t.Fatal(err)
		}
		if grantState == "REVOKED" {
			if _, err := pool.Exec(ctx, `UPDATE entitlement_grants
				SET state='REVOKED', revoked_at=$2, revoke_reason='synthetic revoke' WHERE id=$1`, grantID, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := pool.Exec(ctx, `INSERT INTO contributor_links(account_id,platform,handle) VALUES($1,'github',$2)`, accountID, name); err != nil {
			t.Fatal(err)
		}
		return accountID
	}
	visible := add("visible", "PUBLIC", true, false, "ACTIVE")
	add("hidden", "HIDDEN", true, false, "ACTIVE")
	add("adminhidden", "PUBLIC", true, true, "ACTIVE")
	add("revoked", "PUBLIC", true, false, "REVOKED")
	suspended := seedAccount(t, pool, "suspended")
	if _, err := pool.Exec(ctx, `INSERT INTO contributor_profiles(account_id,display_name,visibility,public_consent) VALUES($1,'suspended','PUBLIC',true)`, suspended); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO entitlement_grants(id,account_id,tier,policy_version,state,start_at,end_at,reason) VALUES($1,$2,'CONTRIBUTOR',1,'ACTIVE',$3,NULL,'synthetic public grant')`, newID(t), suspended, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	var items []domain.PublicContributor
	if err := store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		items, err = store.PublicContributors(ctx, tx, now, time.Time{}, "", 51)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].AccountID != visible || items[0].DisplayName != "visible" || len(items[0].Links) != 1 {
		t.Fatalf("items=%+v", items)
	}
	// Add two more visible accounts to exercise the cursor window.
	second := add("zeta", "PUBLIC", true, false, "ACTIVE")
	third := add("alpha", "PUBLIC", true, false, "ACTIVE")
	var page1, page2 []domain.PublicContributor
	if err := store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		page1, err = store.PublicContributors(ctx, tx, now, time.Time{}, "", 2)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(page1) != 2 {
		t.Fatalf("page1=%+v", page1)
	}
	last := page1[len(page1)-1]
	if err := store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		page2, err = store.PublicContributors(ctx, tx, now, last.ContributorSince, last.AccountID, 2)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(page2) != 1 || page2[0].AccountID != second && page2[0].AccountID != third {
		t.Fatalf("page2=%+v", page2)
	}
}

// TestErasure_CTB13 covers the account-deletion trigger.
func TestErasure_CTB13(t *testing.T) {
	pool := freshDB(t)
	accountID := seedAccount(t, pool, "active")
	store := NewStore(pool)
	now := time.Now().UTC().Truncate(time.Microsecond)
	ctx := context.Background()
	if err := store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := store.UpsertProfile(ctx, tx, accountID, "Ana", domain.VisibilityPublic, true, false); err != nil {
			return err
		}
		if err := store.ReplaceLinks(ctx, tx, accountID, []domain.Link{{Platform: "github", Handle: "octocat"}}); err != nil {
			return err
		}
		if _, err := store.InsertGitHubLink(ctx, tx, accountID, "octocat", now); err != nil {
			return err
		}
		_, err := store.InsertClaim(ctx, tx, domain.Claim{
			ID: newID(t), AccountID: accountID, OperationID: newID(t), GitHubLogin: "octocat",
			Code: "abastevo-contributor-ABCDEFGHIJKLMNOP", State: domain.ClaimPending,
			ProofStatus: domain.ProofUnverified, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", accountID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"contributor_profiles", "contributor_links", "contributor_claims"} {
		var count int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE account_id=$1", accountID).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s count=%d err=%v", table, count, err)
		}
	}
	var revoked bool
	if err := pool.QueryRow(ctx, "SELECT revoked_at IS NOT NULL FROM contributor_github_links WHERE account_id=$1", accountID).Scan(&revoked); err != nil || !revoked {
		t.Fatalf("github link revoked=%v err=%v", revoked, err)
	}
}

// TestAdminGitHub_CTB01_StaleCache covers cached snapshot fallback and the
// once-per-minute refresh limit.
func TestAdminGitHub_CTB01_StaleCache(t *testing.T) {
	pool := freshDB(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	store := NewStore(pool)
	if err := store.SaveSnapshot(context.Background(), domain.Snapshot{
		Repo: "owner/repo", Logins: []string{"octocat"}, FetchedAt: now.Add(-2 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	service := testService(t, pool, fakeGitHub{err: ErrGitHubUnavailable}, now)
	view, err := service.AdminGitHubContributors(context.Background(), false)
	if err != nil || !view.Stale || len(view.Logins) != 1 || view.Logins[0].Login != "octocat" {
		t.Fatalf("stale view=%+v err=%v", view, err)
	}
	if err := store.SaveSnapshot(context.Background(), domain.Snapshot{
		Repo: "owner/repo", Logins: []string{"octocat"}, FetchedAt: now.Add(-10 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	view, err = service.AdminGitHubContributors(context.Background(), true)
	if err != nil || view.Stale || len(view.Logins) != 1 {
		t.Fatalf("fresh view=%+v err=%v", view, err)
	}
}

// TestLink_CTB05_Override covers the direct-link override rule.
func TestLink_CTB05_Override(t *testing.T) {
	pool := freshDB(t)
	accountID := seedAccount(t, pool, "active")
	now := time.Now().UTC().Truncate(time.Microsecond)
	session, adminStore := adminSession(t, pool, now)
	service := testService(t, pool, fakeGitHub{logins: []string{"octocat"}}, now)
	service.Runner = adminStore
	m := mutation(session.ID)
	m.Action = "contributor.github.link"
	if _, err := service.LinkGitHub(context.Background(), m, accountID, "absent-user", false); !errors.Is(err, domain.ErrOverrideRequired) {
		t.Fatalf("override err=%v", err)
	}
	if _, err := service.LinkGitHub(context.Background(), m, accountID, "absent-user", true); err != nil {
		t.Fatalf("override link err=%v", err)
	}
}

// TestReject_CTB05_CTB07 covers the terminal reject and second decision.
func TestReject_CTB05_CTB07(t *testing.T) {
	pool := freshDB(t)
	accountID := seedAccount(t, pool, "active")
	now := time.Now().UTC().Truncate(time.Microsecond)
	session, adminStore := adminSession(t, pool, now)
	service := testService(t, pool, fakeGitHub{}, now)
	service.Runner = adminStore
	claimID := seedClaim(t, pool, accountID, "octocat", "PENDING", "UNVERIFIED", now.Add(-time.Minute), now.Add(time.Hour))
	m := mutation(session.ID)
	m.Action = "contributor.claim.reject"
	rejected, err := service.RejectClaim(context.Background(), m, claimID)
	if err != nil || rejected.State != domain.ClaimRejected || rejected.Code != "" {
		t.Fatalf("reject=%+v err=%v", rejected, err)
	}
	assertAuditHasNoClaimSecrets(t, pool)
	m.Key = "99999999-9999-4999-8999-999999999999"
	if _, err := service.RejectClaim(context.Background(), m, claimID); !errors.Is(err, domain.ErrClaimState) {
		t.Fatalf("second reject err=%v", err)
	}
}

// TestHide_CTB12 covers admin hide/unhide and the 404 path.
func TestHide_CTB12(t *testing.T) {
	pool := freshDB(t)
	accountID := seedAccount(t, pool, "active")
	now := time.Now().UTC().Truncate(time.Microsecond)
	session, adminStore := adminSession(t, pool, now)
	service := testService(t, pool, fakeGitHub{}, now)
	service.Runner = adminStore
	store := NewStore(pool)
	if err := store.RunInTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		_, err := store.UpsertProfile(ctx, tx, accountID, "Ana", domain.VisibilityPublic, true, false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	m := mutation(session.ID)
	m.Action = "contributor.profile.hide"
	hidden, err := service.HideProfile(context.Background(), m, accountID, true)
	if err != nil || !hidden.HiddenByAdmin {
		t.Fatalf("hide=%+v err=%v", hidden, err)
	}
	m.Key = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	unhidden, err := service.HideProfile(context.Background(), m, accountID, false)
	if err != nil || unhidden.HiddenByAdmin {
		t.Fatalf("unhide=%+v err=%v", unhidden, err)
	}
	m.Key = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	if _, err := service.HideProfile(context.Background(), m, newID(t), true); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing profile err=%v", err)
	}
}

// TestHide_CTB12_StoresNoPublicName: the name of a hidden profile is in neither
// the audit nor the stored result, so an erased account leaves none behind. The
// answer still shows the profile, also when the command is repeated.
func TestHide_CTB12_StoresNoPublicName(t *testing.T) {
	pool, ctx := freshDB(t), context.Background()
	const name = "Ana Sintetica"
	accountID := seedAccount(t, pool, "active")
	now := time.Now().UTC().Truncate(time.Microsecond)
	session, adminStore := adminSession(t, pool, now)
	service := testService(t, pool, fakeGitHub{}, now)
	service.Runner = adminStore
	if err := service.Store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := service.Store.UpsertProfile(ctx, tx, accountID, name, domain.VisibilityPublic, true, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	command := func(action string) adminapp.Mutation {
		m := mutation(session.ID)
		m.Action, m.TargetType, m.TargetID = action, "contributor_profile", accountID
		return m
	}
	hide, unhide := command("contributor.profile.hide"), command("contributor.profile.unhide")
	first, err := service.HideProfile(ctx, hide, accountID, true)
	if err != nil || first.DisplayName != name || !first.HiddenByAdmin || first.Visibility != domain.VisibilityPublic || first.Links == nil || first.CreatedAt.IsZero() {
		t.Fatalf("hide=%+v err=%v", first, err)
	}
	if again, err := service.HideProfile(ctx, hide, accountID, true); err != nil || !reflect.DeepEqual(again, first) {
		t.Fatalf("repeated hide=%+v, first %+v, err=%v", again, first, err)
	}
	if shown, err := service.HideProfile(ctx, unhide, accountID, false); err != nil || shown.DisplayName != name || shown.HiddenByAdmin {
		t.Fatalf("unhide=%+v err=%v", shown, err)
	}
	// The repeated command answers what it did, not what somebody did later.
	if again, err := service.HideProfile(ctx, hide, accountID, true); err != nil || !again.HiddenByAdmin {
		t.Fatalf("hide repeated after the unhide=%+v err=%v", again, err)
	}
	var names int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM admin_audit_events e WHERE e::text LIKE '%'||$1||'%') +
		(SELECT count(*) FROM admin_idempotency WHERE convert_from(response_body,'UTF8') LIKE '%'||$1||'%')`, name).Scan(&names); err != nil || names != 0 {
		t.Fatalf("%d stored rows have the name, err=%v", names, err)
	}
	var trail string
	if err := pool.QueryRow(ctx, `SELECT string_agg(concat_ws(' ',action,before::text,after::text),'; ' ORDER BY id) FROM admin_audit_events WHERE target_id=$1`, accountID).Scan(&trail); err != nil {
		t.Fatal(err)
	}
	if want := `contributor.profile.hide {"hidden_by_admin": false} {"hidden_by_admin": true}; contributor.profile.unhide {"hidden_by_admin": true} {"hidden_by_admin": false}`; trail != want {
		t.Fatalf("audit %s", trail)
	}
	// An erased account has no profile to answer with.
	if _, err := pool.Exec(ctx, "UPDATE accounts SET status='deleted' WHERE id=$1", accountID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.HideProfile(ctx, hide, accountID, true); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("repeated after the erasure err=%v", err)
	}
}

// The error of the database reaches the log of an admin read as a class, so the
// store keeps it beside "unavailable".
func TestAdminReads_KeepTheDatabaseError(t *testing.T) {
	pool, ctx := freshDB(t), context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	service := testService(t, pool, fakeGitHub{logins: []string{"octocat"}}, now)
	if _, err := pool.Exec(ctx, "ALTER TABLE contributor_claims RENAME TO synthetic_claims"); err != nil {
		t.Fatal(err)
	}
	_, claims := service.AdminListClaims(ctx, domain.ClaimFilter{Limit: 20})
	_, github := service.AdminGitHubContributors(ctx, false)
	for name, err := range map[string]error{"claims": claims, "GitHub list": github} {
		var database *pgconn.PgError
		if !errors.Is(err, domain.ErrUnavailable) || !errors.As(err, &database) || database.Code != "42P01" {
			t.Errorf("%s: %v", name, err)
		}
	}
}
