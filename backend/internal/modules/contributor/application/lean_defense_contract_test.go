package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/domain"
	entdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/jackc/pgx/v5"
)

// B-BR-CTB-01, -03, -04, -05, -07, -08, -12 and -15: contracts/lean/Abastevo/Rules/
// DefenseContributor.lean and DefenseSnapshot.lean. What the statements of the
// database hold is in adapters/application_integration_test.go.

const (
	leanAccount = "11111111-1111-4111-8111-111111111111"
	leanClaim   = "22222222-2222-4222-8222-222222222222"
	leanOther   = "33333333-3333-4333-8333-333333333333"
	leanSession = "44444444-4444-4444-8444-444444444444"
	leanCode    = domain.ClaimCodePrefix + "ABCDEFGHIJKLMNOP"
)

var leanNow = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

// leanStore answers what a case says and keeps what is written.
type leanStore struct {
	Store
	claim           domain.Claim
	before          *domain.Claim
	day, edits      int
	another, taken  bool
	created         *domain.Claim
	written, linked string
	visibility      string
	hides           int
	snapshot        *domain.Snapshot
	unsaved         bool
}

func (s *leanStore) RunInTx(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
	return fn(ctx, nil)
}
func (s *leanStore) ExpireClaims(context.Context, pgx.Tx, string, time.Time) error { return nil }
func (s *leanStore) GetClaimByOperation(context.Context, pgx.Tx, string, string) (domain.Claim, bool, error) {
	if s.before == nil {
		return domain.Claim{}, false, nil
	}
	return *s.before, true, nil
}
func (s *leanStore) CountClaimsSince(_ context.Context, _ pgx.Tx, _ string, since time.Time) (int, error) {
	if !since.Equal(leanNow.Add(-24 * time.Hour)) {
		return 0, errors.New("not a day")
	}
	return s.day, nil
}
func (s *leanStore) GetOpenClaim(context.Context, pgx.Tx, string, time.Time) (domain.Claim, bool, error) {
	return domain.Claim{}, s.another, nil
}
func (s *leanStore) InsertClaim(_ context.Context, _ pgx.Tx, c domain.Claim) (domain.Claim, error) {
	s.created = &c
	return c, nil
}
func (s *leanStore) LockClaim(context.Context, pgx.Tx, string) (domain.Claim, error) {
	return s.claim, nil
}
func (s *leanStore) SetClaimProof(_ context.Context, _ pgx.Tx, _, _, gist string, status domain.ProofStatus, _ time.Time) (domain.Claim, error) {
	s.claim.GistID, s.claim.ProofStatus = gist, status
	return s.claim, nil
}
func (s *leanStore) DecideClaim(_ context.Context, _ pgx.Tx, _ string, state domain.ClaimState, _ string, override bool, _ time.Time) (domain.Claim, error) {
	s.written, s.claim.State, s.claim.Override = string(state), state, override
	return s.claim, nil
}
func (s *leanStore) InsertGitHubLink(_ context.Context, _ pgx.Tx, _, login string, _ time.Time) (string, error) {
	if s.taken {
		return "", domain.ErrConflict
	}
	s.linked = login
	return login, nil
}
func (s *leanStore) CountProfileEditsSince(_ context.Context, _ pgx.Tx, _ string, since time.Time) (int, error) {
	if !since.Equal(leanNow.Add(-24 * time.Hour)) {
		return 0, errors.New("not a day")
	}
	return s.edits, nil
}
func (s *leanStore) UpsertProfile(_ context.Context, _ pgx.Tx, _, _, visibility string, _, _ bool) (domain.Profile, error) {
	s.visibility = visibility
	return domain.Profile{}, nil
}
func (s *leanStore) SetProfileHidden(context.Context, pgx.Tx, string, bool, string) (bool, error) {
	s.hides++
	return false, nil
}
func (s *leanStore) GetProfile(context.Context, pgx.Tx, string) (domain.Profile, bool, error) {
	return domain.Profile{}, true, nil
}
func (s *leanStore) GetActiveLinkByAccount(context.Context, pgx.Tx, string) (string, bool, error) {
	return "", false, nil
}
func (s *leanStore) ReplaceLinks(context.Context, pgx.Tx, string, []domain.Link) error { return nil }
func (s *leanStore) InsertProfileEdit(context.Context, pgx.Tx, string, time.Time) error {
	return nil
}
func (s *leanStore) GetSnapshot(context.Context, string) (domain.Snapshot, bool, error) {
	if s.snapshot == nil {
		return domain.Snapshot{}, false, nil
	}
	return *s.snapshot, true, nil
}
func (s *leanStore) SaveSnapshot(_ context.Context, snap domain.Snapshot) error {
	if s.unsaved {
		return domain.ErrUnavailable
	}
	s.snapshot = &snap
	return nil
}

// leanGitHub is GitHub with one answer.
type leanGitHub struct {
	gist   *domain.Gist
	stats  []domain.GitHubContributorStat
	source string
	asked  int
}

func (g *leanGitHub) Contributors(context.Context) ([]string, string, error) {
	return nil, "", errors.New("not this way")
}
func (g *leanGitHub) Gist(context.Context, string) (domain.Gist, error) {
	if g.asked++; g.gist == nil {
		return domain.Gist{}, errors.New("down")
	}
	return *g.gist, nil
}
func (g *leanGitHub) ContributorStats(context.Context) ([]domain.GitHubContributorStat, string, string, error) {
	if g.asked++; g.source == "" {
		return nil, "", "", errors.New("down")
	}
	return g.stats, g.source, "", nil
}

func leanService(store *leanStore, github *leanGitHub) *Service {
	return &Service{Store: store, GitHub: github, Repo: "owner/repo", Clock: func() time.Time { return leanNow },
		NewID: func() (string, error) { return leanOther, nil }}
}

func leanSeconds(n int64) time.Time { return leanNow.Add(time.Duration(n) * time.Second) }

// leanCodes are the refusals of the model.
func leanResult(t *testing.T, err error) string {
	t.Helper()
	for name, known := range map[string]error{"invalid": domain.ErrInvalid, "forbidden": domain.ErrForbidden, "quota": domain.ErrQuota, "conflict": domain.ErrConflict,
		"not-found": domain.ErrNotFound, "claim-state": domain.ErrClaimState, "unavailable": domain.ErrUnavailable, "override-required": domain.ErrOverrideRequired,
		"ineligible": entdomain.ErrIneligible} {
		if errors.Is(err, known) {
			return name
		}
	}
	t.Fatalf("an unknown refusal: %v", err)
	return ""
}

func TestLeanDefenseProfileSave(t *testing.T) {
	type in struct {
		Name, Links, Consent, Capable bool
		Visibility                    string
		Edits                         int
	}
	leancontract.Replay(t, "defense/profile-save", func(c in) string {
		store := &leanStore{edits: c.Edits}
		s := leanService(store, nil)
		s.RequireCapability = func(context.Context, pgx.Tx, string) error {
			if c.Capable {
				return nil
			}
			return domain.ErrForbidden
		}
		name, links := "Synthetic Name", []domain.Link{{Platform: "x", Handle: "synthetic"}}
		if !c.Name {
			name = "@synthetic"
		}
		if !c.Links {
			links[0].Handle = "https://x.com/synthetic"
		}
		if _, err := s.UpsertProfile(context.Background(), leanAccount, name, links, c.Visibility, c.Consent, false); err != nil {
			if store.visibility != "" {
				t.Fatalf("%+v was refused and written", c)
			}
			return leanResult(t, err)
		}
		return store.visibility
	})
}

func TestLeanDefenseClaimCreate(t *testing.T) {
	type in struct {
		Login   string
		Before  *string
		Day     int
		Another bool
	}
	leancontract.Replay(t, "defense/claim-create", func(c in) string {
		store := &leanStore{day: c.Day, another: c.Another}
		if c.Before != nil {
			store.before = &domain.Claim{ID: leanClaim, GitHubLogin: *c.Before}
		}
		got, err := leanService(store, nil).CreateClaim(context.Background(), leanAccount, c.Login, leanOther)
		switch {
		case err != nil:
			return leanResult(t, err)
		case store.created == nil:
			return map[bool]string{true: "replayed"}[got.ID == leanClaim]
		case got.State != domain.ClaimPending || got.ProofStatus != domain.ProofUnverified || !got.ExpiresAt.Equal(leanNow.Add(30*24*time.Hour)) || !domain.ValidClaimCode(got.Code):
			t.Fatalf("a new claim is %+v", got)
		}
		return "created"
	})
}

func TestLeanDefenseClaimProof(t *testing.T) {
	type in struct {
		State         domain.ClaimState
		Left          int64
		Verified, Own bool
		Gist          string
		Answer        *struct {
			Owner string
			Files []bool
		}
	}
	type out struct {
		Result string
		Asked  bool
	}
	leancontract.Replay(t, "defense/claim-proof", func(c in) out {
		store := &leanStore{claim: domain.Claim{ID: leanClaim, AccountID: leanAccount, GitHubLogin: "octocat", Code: leanCode, State: c.State, ExpiresAt: leanSeconds(c.Left)}}
		if !c.Own {
			store.claim.AccountID = leanOther
		}
		github := &leanGitHub{}
		if c.Answer != nil {
			github.gist = &domain.Gist{Owner: c.Answer.Owner}
			for _, holds := range c.Answer.Files {
				content := strings.ToLower(leanCode) + " " + leanCode[:len(leanCode)-1]
				if holds {
					content = "it is " + leanCode + "."
				}
				github.gist.Files = append(github.gist.Files, content)
			}
		}
		got, err := leanService(store, github).SetClaimProof(context.Background(), leanAccount, leanClaim, c.Gist)
		if err != nil {
			return out{leanResult(t, err), github.asked > 0}
		}
		return out{string(got.ProofStatus), github.asked > 0}
	})
}

// leanGrants are the grants of one account.
type leanGrants struct {
	eligible bool
	held     string
	granted  *entdomain.NewGrant
}

func (g *leanGrants) LockEligibleAccount(context.Context, pgx.Tx, string) (entdomain.Grant, error) {
	if !g.eligible {
		return entdomain.Grant{}, entdomain.ErrIneligible
	}
	return entdomain.Grant{}, nil
}
func (g *leanGrants) ActiveTx(context.Context, pgx.Tx, string, time.Time) ([]entdomain.Grant, error) {
	held := []entdomain.Grant{{ID: leanOther, Tier: entdomain.TierPRO}} // of another tier: it changes nothing
	if g.held == "active" {
		held = append(held, entdomain.Grant{ID: leanClaim, Tier: entdomain.TierContributor})
	}
	return held, nil
}
func (g *leanGrants) SupersedeExpiredTx(_ context.Context, _ pgx.Tx, _ string, tier entdomain.Tier, _ time.Time) (*entdomain.Grant, error) {
	if g.held != "lapsed" || tier != entdomain.TierContributor {
		return nil, nil
	}
	return &entdomain.Grant{ID: leanClaim, Tier: tier}, nil
}
func (g *leanGrants) CreateTx(_ context.Context, _ pgx.Tx, n entdomain.NewGrant) (entdomain.Grant, error) {
	g.granted = &n
	return entdomain.Grant{ID: n.ID, AccountID: n.AccountID, Tier: n.Tier, EndAt: n.EndAt}, nil
}

// leanRunner is one transaction of the panel: an error takes everything back.
type leanRunner struct {
	audit []string
	own   string
}

func (r *leanRunner) LinkedAccount(_ context.Context, _ pgx.Tx, session string) (string, error) {
	if session != leanSession {
		return "", errors.New("another session")
	}
	return r.own, nil
}

func (r *leanRunner) Mutate(ctx context.Context, _ adminapp.Mutation, fn func(context.Context, pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error)) (adminapp.MutationResult, error) {
	result, events, err := fn(ctx, nil)
	if err != nil {
		return adminapp.MutationResult{}, err
	}
	for _, event := range events {
		r.audit = append(r.audit, event.Action)
	}
	return result, nil
}

func TestLeanDefenseClaimDecide(t *testing.T) {
	type in struct {
		State                                        domain.ClaimState
		Left                                         int64
		Verified, Approve, Override, Eligible, Taken bool
		Own                                          bool
		Listed                                       *bool
		Held                                         string
	}
	type out struct {
		Outcome, Written            string
		Granted, Linked, Overridden bool
		Audit                       []string
	}
	leancontract.Replay(t, "defense/claim-decide", func(c in) out {
		store := &leanStore{taken: c.Taken, claim: domain.Claim{ID: leanClaim, AccountID: leanAccount, GitHubLogin: "octocat", Code: leanCode, State: c.State,
			ExpiresAt: leanSeconds(c.Left), ProofStatus: domain.ProofUnverified}}
		if c.Verified {
			store.claim.ProofStatus = domain.ProofVerified
		}
		if c.Listed != nil {
			store.snapshot = &domain.Snapshot{FetchedAt: leanNow, Logins: []string{"hubot"}}
			if *c.Listed {
				store.snapshot.Logins = append(store.snapshot.Logins, "octocat")
			}
		}
		grants, runner := &leanGrants{eligible: c.Eligible, held: c.Held}, &leanRunner{audit: []string{}}
		if c.Own {
			runner.own = leanAccount
		}
		s := leanService(store, &leanGitHub{})
		s.Grants, s.Runner = grants, runner
		var err error
		if c.Approve {
			_, err = s.ApproveClaim(context.Background(), adminapp.Mutation{SessionID: leanSession}, leanClaim, c.Override)
		} else {
			_, err = s.RejectClaim(context.Background(), adminapp.Mutation{SessionID: leanSession}, leanClaim)
		}
		if err != nil {
			if len(runner.audit) > 0 {
				t.Fatalf("%+v was refused and recorded", c)
			}
			return out{Outcome: leanResult(t, err), Audit: runner.audit}
		}
		if g := grants.granted; g != nil && (g.Tier != entdomain.TierContributor || g.EndAt != nil || g.AccountID != leanAccount) {
			t.Fatalf("the grant is %+v", g)
		}
		return out{"done", store.written, grants.granted != nil, store.linked == "octocat", store.claim.Override, runner.audit}
	})
}

func TestLeanDefenseOwnAccount(t *testing.T) {
	type in struct {
		Command string
		Linked  int
	}
	type out struct {
		Outcome string
		Audit   int
	}
	leancontract.Replay(t, "defense/own-account", func(c in) out {
		store := &leanStore{snapshot: &domain.Snapshot{FetchedAt: leanNow, Logins: []string{"octocat"}},
			claim: domain.Claim{ID: leanClaim, AccountID: leanAccount, GitHubLogin: "octocat", Code: leanCode, State: domain.ClaimPending,
				ExpiresAt: leanSeconds(3600), ProofStatus: domain.ProofVerified}}
		runner := &leanRunner{own: []string{"", leanAccount, leanOther}[c.Linked]}
		s := leanService(store, &leanGitHub{})
		s.Grants, s.Runner = &leanGrants{eligible: true, held: "none"}, runner
		ctx, m := context.Background(), adminapp.Mutation{SessionID: leanSession, Reason: "Synthetic"}
		var err error
		switch c.Command {
		case "approve":
			_, err = s.ApproveClaim(ctx, m, leanClaim, false)
		case "reject":
			_, err = s.RejectClaim(ctx, m, leanClaim)
		case "link":
			_, err = s.LinkGitHub(ctx, m, leanAccount, "octocat", false)
		default:
			_, err = s.HideProfile(ctx, m, leanAccount, c.Command == "hide")
		}
		if err != nil {
			if store.written != "" || store.linked != "" || store.hides > 0 {
				t.Fatalf("%+v was refused and changed something", c)
			}
			return out{leanResult(t, err), len(runner.audit)}
		}
		return out{"done", len(runner.audit)}
	})
}

func TestLeanDefenseContributorList(t *testing.T) {
	type read struct {
		Wait            int64
		Refresh, People bool
		Answer          string
		Found           int
	}
	type shown struct {
		Found, Full, Stale, Asked bool
		People                    int
	}
	leancontract.Replay(t, "defense/contributor-list", func(reads []read) []shown {
		store, github, now := &leanStore{}, &leanGitHub{}, leanNow
		s := leanService(store, github)
		s.Clock = func() time.Time { return now }
		got := []shown{}
		for _, r := range reads {
			now = now.Add(time.Duration(r.Wait) * time.Second)
			github.stats, store.unsaved = nil, r.Answer == "unsaved"
			github.source = map[string]string{"full": domain.StatsSourceGitHubStats, "unsaved": domain.StatsSourceGitHubStats, "short": domain.StatsSourceGitHubContributors}[r.Answer]
			for n := range r.Found {
				github.stats = append(github.stats, domain.GitHubContributorStat{Login: "user" + string(rune('a'+n)), Commits: 1})
			}
			before := github.asked
			snap, stale, err := s.fetchSnapshot(context.Background(), r.Refresh, r.People)
			if err != nil && !errors.Is(err, domain.ErrUnavailable) {
				t.Fatal(err)
			}
			if questions := github.asked - before; questions > 1 {
				t.Fatalf("%d questions for one read", questions)
			}
			got = append(got, shown{err == nil, snap.StatsSource == domain.StatsSourceGitHubStats, stale, github.asked > before, len(snap.Stats)})
		}
		return got
	})
}
