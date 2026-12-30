package application

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/domain"
	entdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/domain"
	"github.com/jackc/pgx/v5"
)

func mustJSON(value any) []byte {
	raw, _ := json.Marshal(value)
	return raw
}

// claimAuditView is the audit-safe image of a claim (CTB-13). The one-time
// code and operation id are omitted entirely so neither the values nor the
// field names reach the admin audit log. Decided claims clear the code in
// the table, but the Before image still carries it.
type claimAuditView struct {
	ID             string             `json:"id"`
	AccountID      string             `json:"account_id"`
	GitHubLogin    string             `json:"github_login"`
	State          domain.ClaimState  `json:"state"`
	ProofStatus    domain.ProofStatus `json:"proof_status"`
	GistID         string             `json:"gist_id,omitempty"`
	Override       bool               `json:"override"`
	DecisionReason string             `json:"decision_reason,omitempty"`
	CreatedAt      time.Time          `json:"created_at"`
	ExpiresAt      time.Time          `json:"expires_at"`
	DecidedAt      *time.Time         `json:"decided_at,omitempty"`
}

func redactClaimForAudit(c domain.Claim) claimAuditView {
	return claimAuditView{
		ID: c.ID, AccountID: c.AccountID, GitHubLogin: c.GitHubLogin,
		State: c.State, ProofStatus: c.ProofStatus, GistID: c.GistID,
		Override: c.Override, DecisionReason: c.DecisionReason,
		CreatedAt: c.CreatedAt, ExpiresAt: c.ExpiresAt, DecidedAt: c.DecidedAt,
	}
}

func (s *Service) CreateClaim(ctx context.Context, accountID, login, operationID string) (domain.Claim, error) {
	if !s.enabled() || !domain.ValidUUID(accountID) || !domain.ValidUUID(operationID) {
		return domain.Claim{}, domain.ErrInvalid
	}
	login = domain.NormalizeGitHubLogin(login)
	if !domain.ValidGitHubLogin(login) {
		return domain.Claim{}, domain.ErrInvalid
	}
	now := s.now()
	var out domain.Claim
	err := s.Store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.Store.ExpireClaims(ctx, tx, accountID, now); err != nil {
			return domain.ErrUnavailable
		}
		if existing, found, err := s.Store.GetClaimByOperation(ctx, tx, accountID, operationID); err != nil {
			return err
		} else if found {
			if existing.GitHubLogin != login {
				return domain.ErrConflict
			}
			out = existing
			return nil
		}
		count, err := s.Store.CountClaimsSince(ctx, tx, accountID, now.Add(-24*time.Hour))
		if err != nil {
			return domain.ErrUnavailable
		}
		if count >= domain.MaxClaimsPerDay {
			return domain.ErrQuota
		}
		if _, open, err := s.Store.GetOpenClaim(ctx, tx, accountID, now); err != nil {
			return err
		} else if open {
			return domain.ErrConflict
		}
		id, err := s.NewID()
		if err != nil || !domain.ValidUUID(id) {
			return domain.ErrUnavailable
		}
		code, err := domain.GenerateClaimCode(nil)
		if err != nil {
			return domain.ErrUnavailable
		}
		out, err = s.Store.InsertClaim(ctx, tx, domain.Claim{
			ID: id, AccountID: accountID, OperationID: operationID,
			GitHubLogin: login, Code: code, State: domain.ClaimPending,
			ProofStatus: domain.ProofUnverified, CreatedAt: now, ExpiresAt: now.Add(domain.ClaimLifetime),
		})
		return err
	})
	return out, err
}

func (s *Service) ListOwnClaims(ctx context.Context, accountID string) ([]domain.Claim, error) {
	if !s.enabled() || !domain.ValidUUID(accountID) {
		return nil, domain.ErrInvalid
	}
	now := s.now()
	var out []domain.Claim
	err := s.Store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.Store.ExpireClaims(ctx, tx, accountID, now); err != nil {
			return domain.ErrUnavailable
		}
		var err error
		out, err = s.Store.ListOwnClaims(ctx, tx, accountID)
		return err
	})
	return out, err
}

func (s *Service) SetClaimProof(ctx context.Context, accountID, claimID, gistID string) (domain.Claim, error) {
	if !s.enabled() || !domain.ValidUUID(accountID) || !domain.ValidUUID(claimID) || !domain.ValidGistID(gistID) {
		return domain.Claim{}, domain.ErrInvalid
	}
	var current domain.Claim
	err := s.Store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		claim, err := s.Store.LockClaim(ctx, tx, claimID)
		if err != nil {
			return err
		}
		if claim.AccountID != accountID {
			return domain.ErrNotFound
		}
		if !domain.ClaimOpen(claim, s.now()) {
			return domain.ErrClaimState
		}
		current = claim
		return nil
	})
	if err != nil {
		return domain.Claim{}, err
	}
	status := domain.ProofUnverified
	if s.GitHub != nil {
		if gist, err := s.GitHub.Gist(ctx, gistID); err == nil {
			if gist.Owner == current.GitHubLogin {
				for _, content := range gist.Files {
					if strings.Contains(content, current.Code) {
						status = domain.ProofVerified
						break
					}
				}
			}
		}
	}
	var out domain.Claim
	err = s.Store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = s.Store.SetClaimProof(ctx, tx, claimID, accountID, gistID, status, s.now())
		return err
	})
	return out, err
}

func (s *Service) WithdrawClaim(ctx context.Context, accountID, claimID string) (domain.Claim, error) {
	if !s.enabled() || !domain.ValidUUID(accountID) || !domain.ValidUUID(claimID) {
		return domain.Claim{}, domain.ErrInvalid
	}
	var out domain.Claim
	err := s.Store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		claim, err := s.Store.LockClaim(ctx, tx, claimID)
		if err != nil {
			return err
		}
		if claim.AccountID != accountID {
			return domain.ErrNotFound
		}
		out, err = s.Store.WithdrawClaim(ctx, tx, claimID, accountID, s.now())
		return err
	})
	return out, err
}

func (s *Service) AdminListClaims(ctx context.Context, filter domain.ClaimFilter) ([]domain.Claim, error) {
	if s == nil || s.Store == nil {
		return nil, domain.ErrUnavailable
	}
	var out []domain.Claim
	err := s.Store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.Store.ExpireAllClaims(ctx, tx, s.now()); err != nil {
			return domain.ErrUnavailable
		}
		var err error
		out, err = s.Store.ListAdminClaims(ctx, tx, filter)
		return err
	})
	return out, err
}

type ApproveResult struct {
	Claim domain.Claim        `json:"claim"`
	Grant *adminapp.GrantView `json:"grant"`
	Login string              `json:"login"`
}

// refuseOwn keeps a person from deciding for the app account linked to them
// (B-BR-CTB-15).
func (s *Service) refuseOwn(ctx context.Context, tx pgx.Tx, m adminapp.Mutation, accountID string) error {
	own, err := s.Runner.LinkedAccount(ctx, tx, m.SessionID)
	if err != nil {
		return err
	}
	if own == accountID {
		return domain.ErrForbidden
	}
	return nil
}

// ApproveClaim creates the CONTRIBUTOR grant and the GitHub link, when absent,
// in the same transaction as the claim decision and audit rows.
func (s *Service) ApproveClaim(ctx context.Context, m adminapp.Mutation, claimID string, override bool) (ApproveResult, error) {
	if s == nil || s.Store == nil || s.Runner == nil || s.Grants == nil || s.NewID == nil {
		return ApproveResult{}, domain.ErrUnavailable
	}
	if !domain.ValidUUID(claimID) {
		return ApproveResult{}, domain.ErrInvalid
	}
	now := s.now()
	snap, snapErr := s.snapshot(ctx, false)
	known := map[string]bool{}
	if snapErr == nil {
		for _, login := range snap.Logins {
			known[login] = true
		}
	}
	var result ApproveResult
	out, err := s.Runner.Mutate(ctx, m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		claim, err := s.Store.LockClaim(ctx, tx, claimID)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if err := s.refuseOwn(ctx, tx, m, claim.AccountID); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if claim.State != domain.ClaimPending || !domain.ClaimOpen(claim, now) {
			return adminapp.MutationResult{}, nil, domain.ErrClaimState
		}
		inSnapshot := known[claim.GitHubLogin]
		if (!inSnapshot || claim.ProofStatus != domain.ProofVerified) && !override {
			if snapErr != nil {
				return adminapp.MutationResult{}, nil, snapErr
			}
			return adminapp.MutationResult{}, nil, domain.ErrOverrideRequired
		}
		if _, err := s.Grants.LockEligibleAccount(ctx, tx, claim.AccountID); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		decided, err := s.Store.DecideClaim(ctx, tx, claimID, domain.ClaimApproved, m.Reason, override, now)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		events := []adminapp.AuditEvent{{
			Action: "contributor.claim.approve", TargetType: "contributor_claim", TargetID: claimID,
			Reason: m.Reason, Before: mustJSON(redactClaimForAudit(claim)), After: mustJSON(redactClaimForAudit(decided)),
		}}
		var grant *entdomain.Grant
		lapsed, err := s.Grants.SupersedeExpiredTx(ctx, tx, claim.AccountID, entdomain.TierContributor, now)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if lapsed != nil {
			events = append(events, adminapp.AuditEvent{
				Action: "admin.grant.revoke", TargetType: "entitlement_grant", TargetID: lapsed.ID,
				Reason: entdomain.ExpiredRevokeReason, After: mustJSON(adminapp.View(*lapsed)),
			})
		}
		active, err := s.Grants.ActiveTx(ctx, tx, claim.AccountID, now)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		for i := range active {
			if active[i].Tier == entdomain.TierContributor {
				grant = &active[i]
				break
			}
		}
		if grant == nil {
			id, err := s.NewID()
			if err != nil || !domain.ValidUUID(id) {
				return adminapp.MutationResult{}, nil, domain.ErrUnavailable
			}
			created, err := s.Grants.CreateTx(ctx, tx, entdomain.NewGrant{
				ID: id, AccountID: claim.AccountID, Tier: entdomain.TierContributor,
				Reason: m.Reason, CreatedSessionID: m.SessionID, Now: now,
			})
			if err != nil {
				return adminapp.MutationResult{}, nil, err
			}
			grant = &created
			events = append(events, adminapp.AuditEvent{
				Action: "admin.grant.create", TargetType: "entitlement_grant", TargetID: created.ID,
				Reason: m.Reason, After: mustJSON(adminapp.View(created)),
			})
		}
		// The account is locked, so nobody else links it meanwhile (B-BR-CTB-05).
		login, linked, err := s.Store.GetActiveLinkByAccount(ctx, tx, claim.AccountID)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if linked && login != claim.GitHubLogin {
			return adminapp.MutationResult{}, nil, domain.ErrConflict
		}
		if !linked {
			if login, err = s.Store.InsertGitHubLink(ctx, tx, claim.AccountID, claim.GitHubLogin, now); err != nil {
				return adminapp.MutationResult{}, nil, err
			}
			events = append(events, adminapp.AuditEvent{
				Action: "contributor.github.link", TargetType: "account", TargetID: claim.AccountID,
				Reason: m.Reason, After: mustJSON(map[string]string{"github_login": login}),
			})
		}
		grantView := adminapp.View(*grant)
		result = ApproveResult{Claim: decided, Grant: &grantView, Login: login}
		body, err := json.Marshal(result)
		if err != nil {
			return adminapp.MutationResult{}, nil, domain.ErrUnavailable
		}
		return adminapp.MutationResult{Status: 200, Body: body}, events, nil
	})
	if err != nil {
		return ApproveResult{}, err
	}
	if len(out.Body) > 0 {
		if json.Unmarshal(out.Body, &result) != nil {
			return ApproveResult{}, domain.ErrUnavailable
		}
	}
	return result, nil
}

func (s *Service) RejectClaim(ctx context.Context, m adminapp.Mutation, claimID string) (domain.Claim, error) {
	if s == nil || s.Store == nil || s.Runner == nil {
		return domain.Claim{}, domain.ErrUnavailable
	}
	if !domain.ValidUUID(claimID) {
		return domain.Claim{}, domain.ErrInvalid
	}
	now := s.now()
	var decided domain.Claim
	out, err := s.Runner.Mutate(ctx, m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		claim, err := s.Store.LockClaim(ctx, tx, claimID)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if err := s.refuseOwn(ctx, tx, m, claim.AccountID); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if claim.State != domain.ClaimPending || !domain.ClaimOpen(claim, now) {
			return adminapp.MutationResult{}, nil, domain.ErrClaimState
		}
		decided, err = s.Store.DecideClaim(ctx, tx, claimID, domain.ClaimRejected, m.Reason, false, now)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		body, err := json.Marshal(decided)
		if err != nil {
			return adminapp.MutationResult{}, nil, domain.ErrUnavailable
		}
		return adminapp.MutationResult{Status: 200, Body: body}, []adminapp.AuditEvent{{
			Action: "contributor.claim.reject", TargetType: "contributor_claim", TargetID: claimID,
			Reason: m.Reason, Before: mustJSON(redactClaimForAudit(claim)), After: mustJSON(redactClaimForAudit(decided)),
		}}, nil
	})
	if err != nil {
		return domain.Claim{}, err
	}
	if len(out.Body) > 0 {
		if json.Unmarshal(out.Body, &decided) != nil {
			return domain.Claim{}, domain.ErrUnavailable
		}
	}
	return decided, nil
}

func (s *Service) LinkGitHub(ctx context.Context, m adminapp.Mutation, accountID, login string, override bool) (string, error) {
	if s == nil || s.Store == nil || s.Runner == nil || s.Grants == nil {
		return "", domain.ErrUnavailable
	}
	login = domain.NormalizeGitHubLogin(login)
	if !domain.ValidUUID(accountID) || !domain.ValidGitHubLogin(login) {
		return "", domain.ErrInvalid
	}
	now := s.now()
	snap, snapErr := s.snapshot(ctx, false)
	inSnapshot := false
	if snapErr == nil {
		for _, candidate := range snap.Logins {
			if candidate == login {
				inSnapshot = true
				break
			}
		}
	}
	var linked string
	var mutationErr error
	var out adminapp.MutationResult
	out, mutationErr = s.Runner.Mutate(ctx, m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		if err := s.refuseOwn(ctx, tx, m, accountID); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if _, err := s.Grants.LockEligibleAccount(ctx, tx, accountID); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if !inSnapshot && !override {
			if snapErr != nil {
				return adminapp.MutationResult{}, nil, snapErr
			}
			return adminapp.MutationResult{}, nil, domain.ErrOverrideRequired
		}
		var err error
		linked, err = s.Store.InsertGitHubLink(ctx, tx, accountID, login, now)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		body, err := json.Marshal(map[string]string{"account_id": accountID, "github_login": linked})
		if err != nil {
			return adminapp.MutationResult{}, nil, domain.ErrUnavailable
		}
		return adminapp.MutationResult{Status: 201, Body: body}, []adminapp.AuditEvent{{
			Action: "contributor.github.link", TargetType: "account", TargetID: accountID,
			Reason: m.Reason, After: mustJSON(map[string]string{"github_login": linked}),
		}}, nil
	})
	if mutationErr != nil {
		return "", mutationErr
	}
	if len(out.Body) > 0 {
		var payload struct {
			GitHubLogin string `json:"github_login"`
		}
		if json.Unmarshal(out.Body, &payload) != nil {
			return "", domain.ErrUnavailable
		}
		linked = payload.GitHubLogin
	}
	return linked, nil
}

// profileHidden is all that a command about the visibility of a profile stores
// (B-BR-CTB-12). It has the field names of domain.Profile, which the release
// before this one stored whole and still reads.
type profileHidden struct {
	AccountID     string
	HiddenByAdmin bool
}

// HideProfile hides or shows a profile and answers it as it is now, with the
// visibility that this command gave.
func (s *Service) HideProfile(ctx context.Context, m adminapp.Mutation, accountID string, hidden bool) (domain.Profile, error) {
	if s == nil || s.Store == nil || s.Runner == nil {
		return domain.Profile{}, domain.ErrUnavailable
	}
	if !domain.ValidUUID(accountID) {
		return domain.Profile{}, domain.ErrInvalid
	}
	action, reason := "contributor.profile.unhide", ""
	if hidden {
		action, reason = "contributor.profile.hide", m.Reason
	}
	result, err := s.Runner.Mutate(ctx, m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		if err := s.refuseOwn(ctx, tx, m, accountID); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		before, err := s.Store.SetProfileHidden(ctx, tx, accountID, hidden, reason)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		return adminapp.MutationResult{Status: 200, Body: mustJSON(profileHidden{accountID, hidden})}, []adminapp.AuditEvent{{
			Action: action, TargetType: "contributor_profile", TargetID: accountID, Reason: m.Reason,
			Before: mustJSON(map[string]bool{"hidden_by_admin": before}), After: mustJSON(map[string]bool{"hidden_by_admin": hidden}),
		}}, nil
	})
	if err != nil {
		return domain.Profile{}, err
	}
	var stored profileHidden
	if json.Unmarshal(result.Body, &stored) != nil {
		return domain.Profile{}, domain.ErrUnavailable
	}
	var out domain.Profile
	err = s.Store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		profile, found, err := s.Store.GetProfile(ctx, tx, accountID)
		if err == nil && !found {
			err = domain.ErrNotFound
		}
		out = profile
		return err
	})
	if err != nil {
		return domain.Profile{}, err
	}
	out.Links, out.HiddenByAdmin = []domain.Link{}, stored.HiddenByAdmin
	return out, nil
}

const (
	// partialRetry is the pause between two questions while GitHub fails, or
	// still calculates its statistics and offers only the shorter list.
	partialRetry = 5 * time.Minute
	// questionTimeout ends a question below the time limit of a request.
	questionTimeout = 10 * time.Second
	// fullListLifetime bounds how long the last full list stands in for the
	// one that GitHub is calculating.
	fullListLifetime = 24 * time.Hour
)

func snapshotTTL(snap domain.Snapshot) time.Duration {
	if snap.StatsSource == domain.StatsSourceGitHubContributors {
		return partialRetry
	}
	return time.Hour
}

// keepsFullList reports whether the stored full list is better than the
// shorter one that GitHub offers while it calculates (CTB-01).
func keepsFullList(cached domain.Snapshot, source string, now time.Time) bool {
	return source == domain.StatsSourceGitHubContributors &&
		cached.StatsSource == domain.StatsSourceGitHubStats && len(cached.Stats) > 0 &&
		now.Sub(cached.FetchedAt) < fullListLifetime
}

func (s *Service) snapshot(ctx context.Context, refresh bool) (domain.Snapshot, error) {
	snap, _, err := s.fetchSnapshot(ctx, refresh, false)
	return snap, err
}

// storedList is the last stored snapshot and what a reader may do with it.
type storedList struct {
	snap  domain.Snapshot
	found bool
	stale bool // its time has passed
	ask   bool // GitHub may be asked for a newer one now
}

func (l storedList) answer() (domain.Snapshot, bool, error) {
	if !l.found {
		return domain.Snapshot{}, false, domain.ErrUnavailable
	}
	return l.snap, l.stale, nil
}

func (s *Service) readStored(ctx context.Context, refresh, requireStats bool) (storedList, error) {
	cached, found, err := s.Store.GetSnapshot(ctx, s.Repo)
	if err != nil {
		return storedList{}, err
	}
	now := s.now()
	usable := found && (!requireStats || len(cached.Stats) > 0)
	lifetime, pause := snapshotTTL(cached), partialRetry
	if refresh {
		lifetime = time.Minute
	}
	if usable && now.Sub(cached.FetchedAt) < lifetime {
		return storedList{snap: cached, found: true}, nil
	}
	if refresh || !usable {
		pause = time.Minute
	}
	return storedList{snap: cached, found: found, stale: true, ask: now.Sub(time.Unix(0, s.askedAt.Load())) >= pause}, nil
}

// fetchSnapshot answers the stored list, or asks GitHub when its time has
// passed. One question runs at a time, and each one starts the pause, whatever
// it brings; until the next one the readers get what is stored (CTB-01).
func (s *Service) fetchSnapshot(ctx context.Context, refresh, requireStats bool) (domain.Snapshot, bool, error) {
	if s == nil || s.Store == nil || s.GitHub == nil || s.Repo == "" {
		return domain.Snapshot{}, false, domain.ErrUnavailable
	}
	stored, err := s.readStored(ctx, refresh, requireStats)
	if err != nil {
		return domain.Snapshot{}, false, err
	}
	if !stored.ask || !s.asking.TryLock() {
		return stored.answer()
	}
	defer s.asking.Unlock()
	// Another question may have ended between the read and the lock.
	if stored, err = s.readStored(ctx, refresh, requireStats); err != nil {
		return domain.Snapshot{}, false, err
	}
	if !stored.ask {
		return stored.answer()
	}
	// The list serves every reader, so the one who asks may leave.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), questionTimeout)
	defer cancel()
	snap, err := s.askGitHub(ctx)
	s.askedAt.Store(s.now().UnixNano())
	if err != nil || (stored.found && keepsFullList(stored.snap, snap.StatsSource, snap.FetchedAt)) {
		return stored.answer()
	}
	if err := s.Store.SaveSnapshot(ctx, snap); err != nil {
		return domain.Snapshot{}, false, err
	}
	return snap, false, nil
}

func (s *Service) askGitHub(ctx context.Context) (domain.Snapshot, error) {
	snap := domain.Snapshot{Repo: s.Repo, FetchedAt: s.now()}
	statsClient, ok := s.GitHub.(GitHubStats)
	if !ok {
		var err error
		snap.Logins, snap.ETag, err = s.GitHub.Contributors(ctx)
		return snap, err
	}
	stats, source, etag, err := statsClient.ContributorStats(ctx)
	if err != nil {
		return snap, err
	}
	snap.Stats, snap.TotalCommits = domain.ComputeContributorStats(stats)
	snap.StatsSource, snap.ETag = source, etag
	snap.Logins = make([]string, 0, len(snap.Stats))
	for _, item := range snap.Stats {
		snap.Logins = append(snap.Logins, item.Login)
	}
	return snap, nil
}

type GitHubContributorState struct {
	Login            string
	DisplayName      string
	AvatarURL        string
	GitHubURL        string
	Type             string
	Commits          int
	Additions        int
	Deletions        int
	Percentage       float64
	LinkedAccountID  string
	ClaimID          string
	ClaimState       string
	ClaimProofStatus string
}

type GitHubSnapshotView struct {
	Repo         string
	FetchedAt    time.Time
	Stale        bool
	TotalCommits int
	Source       string
	Logins       []GitHubContributorState
}

type GitHubStatsView struct {
	Repo         string
	FetchedAt    time.Time
	Stale        bool
	TotalCommits int
	Source       string
	Contributors []domain.GitHubContributorStat
}

// PublicGitHubStats returns cached repository contributor statistics for public
// display in the app and web portal. While GitHub fails or calculates, the last
// stored snapshot answers (stale=true).
func (s *Service) PublicGitHubStats(ctx context.Context) (GitHubStatsView, error) {
	snap, stale, err := s.fetchSnapshot(ctx, false, true)
	if err != nil {
		return GitHubStatsView{}, err
	}
	computed, total := domain.ComputeContributorStats(snap.Stats)
	return GitHubStatsView{
		Repo:         snap.Repo,
		FetchedAt:    snap.FetchedAt,
		Stale:        stale,
		TotalCommits: total,
		Source:       snap.StatsSource,
		Contributors: computed,
	}, nil
}

// AdminGitHubContributors returns the cached snapshot plus link/claim state.
// GitHub failures fall back to the last snapshot (stale=true).
func (s *Service) AdminGitHubContributors(ctx context.Context, refresh bool) (GitHubSnapshotView, error) {
	snap, stale, err := s.fetchSnapshot(ctx, refresh, false)
	if err != nil {
		return GitHubSnapshotView{}, err
	}
	computed, total := domain.ComputeContributorStats(snap.Stats)
	statsByLogin := map[string]domain.GitHubContributorStat{}
	for _, st := range computed {
		statsByLogin[st.Login] = st
	}
	view := GitHubSnapshotView{
		Repo:         snap.Repo,
		FetchedAt:    snap.FetchedAt,
		Stale:        stale,
		TotalCommits: total,
		Source:       snap.StatsSource,
	}
	err = s.Store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		links, err := s.Store.ListActiveGitHubLinks(ctx, tx)
		if err != nil {
			return err
		}
		claims, err := s.Store.ListOpenClaims(ctx, tx, s.now())
		if err != nil {
			return err
		}
		byLogin := map[string]GitHubContributorState{}
		for _, link := range links {
			byLogin[link.Login] = GitHubContributorState{Login: link.Login, LinkedAccountID: link.AccountID}
		}
		for _, claim := range claims {
			state := byLogin[claim.GitHubLogin]
			state.Login = claim.GitHubLogin
			state.ClaimID, state.ClaimState, state.ClaimProofStatus = claim.ID, string(claim.State), string(claim.ProofStatus)
			byLogin[claim.GitHubLogin] = state
		}
		for _, login := range snap.Logins {
			state := byLogin[login]
			state.Login = login
			if st, ok := statsByLogin[login]; ok {
				state.DisplayName = st.DisplayName
				state.AvatarURL = st.AvatarURL
				state.GitHubURL = st.GitHubURL
				state.Type = st.Type
				state.Commits = st.Commits
				state.Additions = st.Additions
				state.Deletions = st.Deletions
				state.Percentage = st.Percentage
			}
			view.Logins = append(view.Logins, state)
		}
		return nil
	})
	return view, err
}
