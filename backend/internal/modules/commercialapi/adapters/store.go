// Package adapters implements PostgreSQL persistence, caching, rate limiting,
// Stripe Payment Link billing and operator commands for Abastevo Commercial API.
package adapters

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	accounts "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const usageShards = 16

var (
	ErrWorkspaceExists    = errors.New("commercialapi: workspace already exists for account")
	ErrWorkspaceNotFound  = errors.New("commercialapi: workspace not found")
	ErrWorkspaceClosed    = errors.New("commercialapi: workspace suspended or closed")
	ErrKeyLimitReached    = errors.New("commercialapi: active key ceiling reached")
	ErrAllowlistNotInPlan = errors.New("commercialapi: ip allowlist requires Business or Scale plan")
	ErrRightsWithdrawn    = errors.New("commercialapi: source rights withdrawn")
	ErrBillingConflict    = errors.New("commercialapi: billing conflict")
	ErrUnavailable        = errors.New("commercialapi: unavailable")
)

type Workspace struct {
	ID            string    `json:"workspace_id"`
	AccountID     string    `json:"-"`
	Name          string    `json:"name"`
	CNPJ          *string   `json:"cnpj"`
	UseCase       string    `json:"use_case"`
	State         string    `json:"state"`
	PlanCode      string    `json:"plan_code"`
	PilotPlanCode *string   `json:"pilot_plan_code,omitempty"`
	PilotUntil    *string   `json:"pilot_until,omitempty"`
	TermStart     time.Time `json:"term_start"`
	TermEnd       time.Time `json:"term_end"`
	CreatedAt     time.Time `json:"created_at"`
}

type DailyUsagePoint struct {
	Day           string `json:"day"`
	EndpointGroup string `json:"endpoint_group"`
	StatusClass   string `json:"status_class"`
	Calls         int64  `json:"calls"`
}

type UsageSummary struct {
	WorkspaceID     string            `json:"workspace_id"`
	Plan            string            `json:"plan"`
	TermStart       time.Time         `json:"term_start"`
	TermEnd         time.Time         `json:"term_end"`
	CallsUsed       int64             `json:"calls_used"`
	CallsLimit      int64             `json:"calls_limit"`
	RateLimitPerMin int               `json:"rate_limit_per_min"`
	Burst           int               `json:"burst"`
	HistoryMonths   *int              `json:"history_months"`
	MaxActiveKeys   int               `json:"max_active_keys"`
	Daily           []DailyUsagePoint `json:"daily"`
}

type Store struct {
	Pool      *pgxpool.Pool
	Verifier  domain.KeyVerifier
	Billing   *BillingService
	AuthCache *AuthCache
	Now       func() time.Time
	shardSeq  atomic.Uint64
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func parseUUID(raw string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(raw); err != nil || !id.Valid || id.String() != raw || id.Bytes == [16]byte{} {
		return pgtype.UUID{}, ErrUnavailable
	}
	return id, nil
}

func newUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	hx := hex.EncodeToString(b[:])
	return hx[0:8] + "-" + hx[8:12] + "-" + hx[12:16] + "-" + hx[16:20] + "-" + hx[20:32], nil
}

func cleanCNPJ(raw string) (*string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		if r == '.' || r == '/' || r == '-' {
			return -1
		}
		return 'X'
	}, trimmed)
	if len(digits) != 14 || strings.ContainsRune(digits, 'X') {
		return nil, domain.ErrInvalidKey
	}
	return &digits, nil
}

// CreateWorkspace creates the single free developer workspace for an authenticated
// account and records immutable acceptance of the exact terms SHA-256 (BR-API-008).
func (s *Store) CreateWorkspace(ctx context.Context, accountID, name, cnpjRaw, useCase, termsVersion, termsSHA256 string) (Workspace, error) {
	if s.Pool == nil {
		return Workspace{}, ErrUnavailable
	}
	name = strings.TrimSpace(name)
	useCase = strings.TrimSpace(useCase)
	if len(name) < 2 || len(name) > 120 || len(useCase) > 64 {
		return Workspace{}, domain.ErrInvalidKey
	}
	if termsVersion != domain.TermsVersion || termsSHA256 != domain.TermsDigest() {
		return Workspace{}, domain.ErrInvalidTerms
	}
	cnpj, err := cleanCNPJ(cnpjRaw)
	if err != nil {
		return Workspace{}, err
	}
	accID, err := parseUUID(accountID)
	if err != nil {
		return Workspace{}, err
	}
	now := s.now()
	termStart, termEnd := domain.NextMonthTerm(now)

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Workspace{}, ErrUnavailable
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ws Workspace
	var wsID pgtype.UUID
	var cnpjOut pgtype.Text
	err = tx.QueryRow(ctx, `
		INSERT INTO commercial_api_workspaces (account_id, name, cnpj, use_case, term_start, term_end)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, account_id, name, cnpj, use_case, state, term_start, term_end, created_at
	`, accID, name, cnpj, useCase, termStart, termEnd).Scan(
		&wsID, &accID, &ws.Name, &cnpjOut, &ws.UseCase, &ws.State, &ws.TermStart, &ws.TermEnd, &ws.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Workspace{}, ErrWorkspaceExists
		}
		return Workspace{}, ErrUnavailable
	}
	ws.ID = wsID.String()
	ws.AccountID = accID.String()
	ws.PlanCode = domain.PlanDeveloper
	if cnpjOut.Valid {
		v := cnpjOut.String
		ws.CNPJ = &v
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_terms_acceptances (account_id, workspace_id, terms_version, terms_sha256)
		VALUES ($1, $2, $3, $4)
	`, accID, wsID, termsVersion, termsSHA256); err != nil {
		return Workspace{}, ErrUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return Workspace{}, ErrUnavailable
	}
	return ws, nil
}

// GetWorkspaceByAccount loads the active/suspended workspace and resolves the
// effective plan across Stripe subscription, pilot override and free developer tier.
func (s *Store) GetWorkspaceByAccount(ctx context.Context, accountID string) (Workspace, error) {
	if s.Pool == nil {
		return Workspace{}, ErrUnavailable
	}
	accID, err := parseUUID(accountID)
	if err != nil {
		return Workspace{}, err
	}
	var ws Workspace
	var wsID pgtype.UUID
	var cnpjOut, pilotCode pgtype.Text
	var pilotUntil pgtype.Timestamptz
	err = s.Pool.QueryRow(ctx, `
		SELECT id, account_id, name, cnpj, use_case, state, pilot_plan_code, pilot_until, term_start, term_end, created_at
		FROM commercial_api_workspaces
		WHERE account_id = $1 AND state <> 'CLOSED'
	`, accID).Scan(
		&wsID, &accID, &ws.Name, &cnpjOut, &ws.UseCase, &ws.State, &pilotCode, &pilotUntil, &ws.TermStart, &ws.TermEnd, &ws.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workspace{}, ErrWorkspaceNotFound
	}
	if err != nil {
		return Workspace{}, ErrUnavailable
	}
	ws.ID = wsID.String()
	ws.AccountID = accID.String()
	if cnpjOut.Valid {
		v := cnpjOut.String
		ws.CNPJ = &v
	}
	if pilotCode.Valid {
		v := pilotCode.String
		ws.PilotPlanCode = &v
	}
	if pilotUntil.Valid {
		v := pilotUntil.Time.UTC().Format(time.RFC3339)
		ws.PilotUntil = &v
	}
	plan, termStart, termEnd, err := s.resolveEffectivePlan(ctx, s.Pool, ws.ID, ws.TermStart, ws.TermEnd, pilotCode, pilotUntil)
	if err != nil {
		return Workspace{}, err
	}
	ws.PlanCode = plan.Code
	ws.TermStart = termStart
	ws.TermEnd = termEnd
	return ws, nil
}

func (s *Store) resolveEffectivePlan(ctx context.Context, db rowQuerier, workspaceID string, wsStart, wsEnd time.Time, pilotCode pgtype.Text, pilotUntil pgtype.Timestamptz) (domain.Plan, time.Time, time.Time, error) {
	now := s.now()
	plan, _ := domain.LookupPlan(domain.PlanDeveloper)
	termStart, termEnd := domain.NextMonthTerm(now)
	if !wsStart.IsZero() && !now.Before(wsStart) && now.Before(wsEnd) {
		termStart, termEnd = wsStart.UTC(), wsEnd.UTC()
	}
	if pilotCode.Valid && pilotUntil.Valid && now.Before(pilotUntil.Time.UTC()) {
		if p, err := domain.LookupPlan(pilotCode.String); err == nil {
			plan = p
		}
	}
	if s.Billing != nil {
		st, err := s.Billing.statusByWorkspace(ctx, db, workspaceID)
		if err == nil && st.Active {
			if p, perr := domain.LookupPlan(st.PlanCode); perr == nil {
				if p.MonthlyCalls >= plan.MonthlyCalls {
					plan = p
					if !st.Start.IsZero() && st.End.After(st.Start) {
						termStart, termEnd = st.Start.UTC(), st.End.UTC()
					}
				}
			}
		}
	}
	return plan, termStart, termEnd, nil
}

// ListKeys returns safe key metadata (never secrets) for a workspace.
func (s *Store) ListKeys(ctx context.Context, workspaceID string) ([]domain.KeyMetadata, error) {
	if s.Pool == nil {
		return nil, ErrUnavailable
	}
	wsID, err := parseUUID(workspaceID)
	if err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT k.id, k.workspace_id, k.family_id, k.label, k.scopes, k.ip_allowlist,
		       k.state, k.revision, k.issued_at, k.expires_at, k.overlap_until,
		       a.last_used_at
		FROM commercial_api_keys k
		LEFT JOIN commercial_api_key_activity a ON a.key_id = k.id
		WHERE k.workspace_id = $1
		ORDER BY k.issued_at DESC
		LIMIT 100
	`, wsID)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer rows.Close()
	now := s.now()
	out := make([]domain.KeyMetadata, 0)
	for rows.Next() {
		var k domain.KeyMetadata
		var overlap, lastUsed pgtype.Timestamptz
		var id, wid, fid pgtype.UUID
		if err := rows.Scan(&id, &wid, &fid, &k.Label, &k.Scopes, &k.IPAllowlist,
			&k.State, &k.Revision, &k.IssuedAt, &k.ExpiresAt, &overlap, &lastUsed); err != nil {
			return nil, ErrUnavailable
		}
		k.ID = id.String()
		k.WorkspaceID = wid.String()
		k.FamilyID = fid.String()
		k.IssuedAt = k.IssuedAt.UTC()
		k.ExpiresAt = k.ExpiresAt.UTC()
		if overlap.Valid {
			k.OverlapUntil = overlap.Time.UTC()
		}
		if lastUsed.Valid {
			k.LastUsedAt = lastUsed.Time.UTC()
		}
		k.State = k.DisplayStateAt(now)
		out = append(out, k)
	}
	if rows.Err() != nil {
		return nil, ErrUnavailable
	}
	return out, nil
}

// IssueKey creates a new API key and returns the bearer secret once.
func (s *Store) IssueKey(ctx context.Context, workspaceID, label string, scopes, allowlist []string, expiresAt time.Time) (domain.KeyMetadata, string, error) {
	if s.Pool == nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	label = strings.TrimSpace(label)
	if err := domain.ValidateLabel(label); err != nil {
		return domain.KeyMetadata{}, "", err
	}
	normScopes, err := domain.NormalizeScopes(scopes)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	normCIDRs, err := domain.NormalizeCIDRs(allowlist)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	now := s.now()
	if expiresAt.IsZero() {
		expiresAt = now.AddDate(1, 0, 0)
	}
	expiresAt = expiresAt.UTC().Truncate(time.Microsecond)
	if !expiresAt.After(now.Add(time.Hour)) || expiresAt.After(now.AddDate(2, 0, 0)) {
		return domain.KeyMetadata{}, "", domain.ErrInvalidKey
	}

	wsID, err := parseUUID(workspaceID)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var state string
	var pilotCode pgtype.Text
	var pilotUntil pgtype.Timestamptz
	var wsStart, wsEnd time.Time
	err = tx.QueryRow(ctx, `
		SELECT state, pilot_plan_code, pilot_until, term_start, term_end
		FROM commercial_api_workspaces
		WHERE id = $1
		FOR UPDATE
	`, wsID).Scan(&state, &pilotCode, &pilotUntil, &wsStart, &wsEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.KeyMetadata{}, "", ErrWorkspaceNotFound
	}
	if err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	if state != "ACTIVE" {
		return domain.KeyMetadata{}, "", ErrWorkspaceClosed
	}
	plan, _, _, err := s.resolveEffectivePlan(ctx, tx, workspaceID, wsStart, wsEnd, pilotCode, pilotUntil)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	if len(normCIDRs) > 0 && !plan.IPAllowlistEnabled {
		return domain.KeyMetadata{}, "", ErrAllowlistNotInPlan
	}

	// A rotation adds one overlapping key to its family, not a place in the
	// plan. A family keeps its place while any of its keys still works.
	var liveFamilies int
	if err := tx.QueryRow(ctx, `
		SELECT count(DISTINCT family_id) FROM commercial_api_keys
		WHERE workspace_id = $1 AND expires_at > $2
		  AND (state = 'ACTIVE' OR (state = 'ROTATING' AND overlap_until > $2))
	`, wsID, now).Scan(&liveFamilies); err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	if liveFamilies >= plan.MaxActiveKeys {
		return domain.KeyMetadata{}, "", ErrKeyLimitReached
	}

	keyID, err := newUUIDv4()
	if err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	secret, err := accounts.GenerateToken()
	if err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	bearer, err := domain.NewBearer(keyID, secret)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	digest, err := s.Verifier.Digest(workspaceID, bearer)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	kUUID, err := parseUUID(keyID)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_keys (
			id, workspace_id, family_id, label, scopes, verifier, ip_allowlist, state, issued_at, expires_at
		) VALUES ($1, $2, $1, $3, $4, $5, $6, 'ACTIVE', $7, $8)
	`, kUUID, wsID, label, normScopes, digest, normCIDRs, now, expiresAt); err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	meta := domain.KeyMetadata{
		ID: keyID, WorkspaceID: workspaceID, FamilyID: keyID, Label: label,
		Scopes: normScopes, IPAllowlist: normCIDRs, State: domain.KeyActive,
		Revision: 1, IssuedAt: now, ExpiresAt: expiresAt,
	}
	return meta, bearer.Reveal(), nil
}

// RotateKey creates a replacement key sharing family_id so rate budgets carry over.
func (s *Store) RotateKey(ctx context.Context, workspaceID, keyID, label string, scopes, allowlist []string, overlapUntil, expiresAt time.Time) (domain.KeyMetadata, string, error) {
	if s.Pool == nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	label = strings.TrimSpace(label)
	if err := domain.ValidateLabel(label); err != nil {
		return domain.KeyMetadata{}, "", err
	}
	normScopes, err := domain.NormalizeScopes(scopes)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	normCIDRs, err := domain.NormalizeCIDRs(allowlist)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	wsID, err := parseUUID(workspaceID)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	oldID, err := parseUUID(keyID)
	if err != nil {
		return domain.KeyMetadata{}, "", domain.ErrKeyDenied
	}
	now := s.now()
	if overlapUntil.IsZero() {
		overlapUntil = now.Add(24 * time.Hour)
	}
	if expiresAt.IsZero() {
		expiresAt = now.AddDate(1, 0, 0)
	}
	overlapUntil = overlapUntil.UTC().Truncate(time.Microsecond)
	expiresAt = expiresAt.UTC().Truncate(time.Microsecond)

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var wsState string
	var pilotCode pgtype.Text
	var pilotUntil pgtype.Timestamptz
	var wsStart, wsEnd time.Time
	if err := tx.QueryRow(ctx, `
		SELECT state, pilot_plan_code, pilot_until, term_start, term_end
		FROM commercial_api_workspaces WHERE id = $1 FOR UPDATE
	`, wsID).Scan(&wsState, &pilotCode, &pilotUntil, &wsStart, &wsEnd); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.KeyMetadata{}, "", ErrWorkspaceNotFound
		}
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	if wsState != "ACTIVE" {
		return domain.KeyMetadata{}, "", ErrWorkspaceClosed
	}
	plan, _, _, err := s.resolveEffectivePlan(ctx, tx, workspaceID, wsStart, wsEnd, pilotCode, pilotUntil)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	if len(normCIDRs) > 0 && !plan.IPAllowlistEnabled {
		return domain.KeyMetadata{}, "", ErrAllowlistNotInPlan
	}

	var familyID pgtype.UUID
	var oldScopes []string
	var oldState string
	var oldRev int64
	var oldExpires time.Time
	err = tx.QueryRow(ctx, `
		SELECT family_id, scopes, state, revision, expires_at
		FROM commercial_api_keys
		WHERE id = $1 AND workspace_id = $2
		FOR UPDATE
	`, oldID, wsID).Scan(&familyID, &oldScopes, &oldState, &oldRev, &oldExpires)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.KeyMetadata{}, "", domain.ErrKeyDenied
	}
	if err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	if oldState != domain.KeyActive || !now.Before(oldExpires) || !now.Before(expiresAt) || overlapUntil.Before(now) {
		return domain.KeyMetadata{}, "", domain.ErrKeyConflict
	}
	if !domain.IsSubsetScopes(oldScopes, normScopes) {
		return domain.KeyMetadata{}, "", domain.ErrScopeDenied
	}
	// One overlap at a time: the family has at most two working keys. The
	// owner can revoke the replaced key to rotate again at once.
	var overlapping bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM commercial_api_keys
			WHERE workspace_id = $1 AND family_id = $2 AND state = 'ROTATING' AND overlap_until > $3
		)
	`, wsID, familyID, now).Scan(&overlapping); err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	if overlapping {
		return domain.KeyMetadata{}, "", domain.ErrKeyConflict
	}
	if overlapUntil.After(oldExpires) {
		overlapUntil = oldExpires
	}
	if overlapUntil.After(expiresAt) {
		overlapUntil = expiresAt
	}

	newID, err := newUUIDv4()
	if err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	secret, err := accounts.GenerateToken()
	if err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	bearer, err := domain.NewBearer(newID, secret)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	digest, err := s.Verifier.Digest(workspaceID, bearer)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	newUUID, err := parseUUID(newID)
	if err != nil {
		return domain.KeyMetadata{}, "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_keys (
			id, workspace_id, family_id, label, scopes, verifier, ip_allowlist, state, issued_at, expires_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, 'ACTIVE', $8, $9)
	`, newUUID, wsID, familyID, label, normScopes, digest, normCIDRs, now, expiresAt); err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	if _, err := tx.Exec(ctx, `
		UPDATE commercial_api_keys
		SET state = 'ROTATING', revision = revision + 1, overlap_until = $3, replacement_id = $4
		WHERE id = $1 AND workspace_id = $2 AND revision = $5
	`, oldID, wsID, overlapUntil, newUUID, oldRev); err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.KeyMetadata{}, "", ErrUnavailable
	}
	s.AuthCache.InvalidateKey(keyID)
	meta := domain.KeyMetadata{
		ID: newID, WorkspaceID: workspaceID, FamilyID: familyID.String(), Label: label,
		Scopes: normScopes, IPAllowlist: normCIDRs, State: domain.KeyActive,
		Revision: 1, IssuedAt: now, ExpiresAt: expiresAt,
	}
	return meta, bearer.Reveal(), nil
}

// RevokeKey immediately marks a key REVOKED and purges it from the auth cache.
func (s *Store) RevokeKey(ctx context.Context, workspaceID, keyID string) error {
	if s.Pool == nil {
		return ErrUnavailable
	}
	wsID, err := parseUUID(workspaceID)
	if err != nil {
		return err
	}
	kID, err := parseUUID(keyID)
	if err != nil {
		return domain.ErrKeyDenied
	}
	tag, err := s.Pool.Exec(ctx, `
		UPDATE commercial_api_keys
		SET state = 'REVOKED', revision = revision + 1, revoked_at = $3
		WHERE id = $1 AND workspace_id = $2 AND state IN ('ACTIVE', 'ROTATING')
	`, kID, wsID, s.now())
	if err != nil {
		return ErrUnavailable
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrKeyDenied
	}
	s.AuthCache.InvalidateKey(keyID)
	return nil
}

// UpdateKeyAllowlist updates CIDR allowlist entries for an active key of an
// active workspace (Business/Scale).
func (s *Store) UpdateKeyAllowlist(ctx context.Context, workspaceID, keyID string, allowlist []string) error {
	if s.Pool == nil {
		return ErrUnavailable
	}
	normCIDRs, err := domain.NormalizeCIDRs(allowlist)
	if err != nil {
		return err
	}
	wsID, err := parseUUID(workspaceID)
	if err != nil {
		return err
	}
	kID, err := parseUUID(keyID)
	if err != nil {
		return domain.ErrKeyDenied
	}
	var state string
	var pilotCode pgtype.Text
	var pilotUntil pgtype.Timestamptz
	var wsStart, wsEnd time.Time
	if err := s.Pool.QueryRow(ctx, `
		SELECT state, pilot_plan_code, pilot_until, term_start, term_end FROM commercial_api_workspaces WHERE id = $1
	`, wsID).Scan(&state, &pilotCode, &pilotUntil, &wsStart, &wsEnd); err != nil {
		return ErrWorkspaceNotFound
	}
	if state != "ACTIVE" {
		return ErrWorkspaceClosed
	}
	plan, _, _, err := s.resolveEffectivePlan(ctx, s.Pool, workspaceID, wsStart, wsEnd, pilotCode, pilotUntil)
	if err != nil {
		return err
	}
	if len(normCIDRs) > 0 && !plan.IPAllowlistEnabled {
		return ErrAllowlistNotInPlan
	}
	tag, err := s.Pool.Exec(ctx, `
		UPDATE commercial_api_keys
		SET ip_allowlist = $3, revision = revision + 1
		WHERE id = $1 AND workspace_id = $2 AND state = 'ACTIVE'
		  AND EXISTS (SELECT 1 FROM commercial_api_workspaces w WHERE w.id = $2 AND w.state = 'ACTIVE')
	`, kID, wsID, normCIDRs)
	if err != nil {
		return ErrUnavailable
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrKeyConflict
	}
	s.AuthCache.InvalidateKey(keyID)
	return nil
}

// AuthenticateKey validates a Bearer secret, checks workspace state, expiry,
// overlap, optional IP allowlist and scopes using the bounded short-TTL auth cache.
func (s *Store) AuthenticateKey(ctx context.Context, bearer domain.Bearer, clientIP netip.Addr, requiredScopes ...string) (AuthEntry, error) {
	if s.Pool == nil {
		return AuthEntry{}, ErrUnavailable
	}
	if bearer.Empty() {
		return AuthEntry{}, domain.ErrKeyDenied
	}
	now := s.now()
	entry, ok := s.AuthCache.Get(bearer.ID())
	if !ok {
		loaded, err := s.loadAuthEntry(ctx, bearer.ID())
		if err != nil {
			return AuthEntry{}, err
		}
		s.AuthCache.Put(bearer.ID(), loaded)
		entry = loaded
	}
	if entry.WorkspaceState != "ACTIVE" {
		return AuthEntry{}, domain.ErrKeyDenied
	}
	if !s.Verifier.Matches(entry.Key.WorkspaceID, bearer, entry.Verifier) {
		return AuthEntry{}, domain.ErrKeyDenied
	}
	if !entry.Key.LiveAt(now) {
		return AuthEntry{}, domain.ErrKeyDenied
	}
	if !entry.Key.AllowsIP(clientIP) {
		return AuthEntry{}, domain.ErrIPDenied
	}
	if len(requiredScopes) > 0 && !entry.Key.HasAnyScope(requiredScopes...) {
		return AuthEntry{}, domain.ErrScopeDenied
	}
	return entry, nil
}

func (s *Store) loadAuthEntry(ctx context.Context, keyID string) (AuthEntry, error) {
	kID, err := parseUUID(keyID)
	if err != nil {
		return AuthEntry{}, domain.ErrKeyDenied
	}
	var entry AuthEntry
	var wid, fid pgtype.UUID
	var overlap pgtype.Timestamptz
	var pilotCode pgtype.Text
	var pilotUntil pgtype.Timestamptz
	var wsStart, wsEnd time.Time
	err = s.Pool.QueryRow(ctx, `
		SELECT k.id, k.workspace_id, k.family_id, k.label, k.scopes, k.verifier,
		       k.ip_allowlist, k.state, k.revision, k.issued_at, k.expires_at, k.overlap_until,
		       CASE WHEN a.status = 'active' THEN w.state ELSE 'SUSPENDED' END,
		       w.pilot_plan_code, w.pilot_until, w.term_start, w.term_end
		FROM commercial_api_keys k
		JOIN commercial_api_workspaces w ON w.id = k.workspace_id
		JOIN accounts a ON a.id = w.account_id
		WHERE k.id = $1
	`, kID).Scan(
		&kID, &wid, &fid, &entry.Key.Label, &entry.Key.Scopes, &entry.Verifier,
		&entry.Key.IPAllowlist, &entry.Key.State, &entry.Key.Revision,
		&entry.Key.IssuedAt, &entry.Key.ExpiresAt, &overlap,
		&entry.WorkspaceState, &pilotCode, &pilotUntil, &wsStart, &wsEnd,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AuthEntry{}, domain.ErrKeyDenied
	}
	if err != nil {
		return AuthEntry{}, ErrUnavailable
	}
	entry.Key.ID = kID.String()
	entry.Key.WorkspaceID = wid.String()
	entry.Key.FamilyID = fid.String()
	entry.Key.IssuedAt = entry.Key.IssuedAt.UTC()
	entry.Key.ExpiresAt = entry.Key.ExpiresAt.UTC()
	if overlap.Valid {
		entry.Key.OverlapUntil = overlap.Time.UTC()
	}
	plan, termStart, termEnd, err := s.resolveEffectivePlan(ctx, s.Pool, entry.Key.WorkspaceID, wsStart, wsEnd, pilotCode, pilotUntil)
	if err != nil {
		return AuthEntry{}, err
	}
	entry.Plan = plan
	entry.TermStart = termStart
	entry.TermEnd = termEnd
	var used int64
	if err := s.Pool.QueryRow(ctx, `
		SELECT COALESCE(sum(calls), 0)::bigint
		FROM commercial_api_usage_buckets
		WHERE workspace_id = $1 AND term_start = $2
	`, wid, termStart).Scan(&used); err != nil {
		return AuthEntry{}, ErrUnavailable
	}
	entry.CallsUsed = used
	return entry, nil
}

// RecordCall increments a sharded bucket and daily aggregate without holding
// a single hot-row lock on the workspace. units is what the answer costs in
// monthly calls; zero records the request in the daily breakdown only.
func (s *Store) RecordCall(ctx context.Context, entry AuthEntry, endpointGroup, statusClass string, units int64) {
	if s.Pool == nil {
		return
	}
	wsID, err := parseUUID(entry.Key.WorkspaceID)
	if err != nil {
		return
	}
	now := s.now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if units > 0 {
		shard := int16(s.shardSeq.Add(1) % usageShards)
		if _, err := s.Pool.Exec(ctx, `
			INSERT INTO commercial_api_usage_buckets (workspace_id, term_start, shard, calls)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (workspace_id, term_start, shard)
			DO UPDATE SET calls = commercial_api_usage_buckets.calls + EXCLUDED.calls
		`, wsID, entry.TermStart, shard, units); err == nil {
			s.AuthCache.AddLocalUsage(entry.Key.ID, units)
		}
	}
	_, _ = s.Pool.Exec(ctx, `
		INSERT INTO commercial_api_usage_daily (workspace_id, term_start, day, endpoint_group, status_class, calls)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (workspace_id, term_start, day, endpoint_group, status_class)
		DO UPDATE SET calls = commercial_api_usage_daily.calls + EXCLUDED.calls
	`, wsID, entry.TermStart, day, endpointGroup, statusClass, max(units, 1))
	if kID, kErr := parseUUID(entry.Key.ID); kErr == nil {
		_, _ = s.Pool.Exec(ctx, `
			INSERT INTO commercial_api_key_activity (key_id, last_used_at)
			VALUES ($1, $2)
			ON CONFLICT (key_id)
			DO UPDATE SET last_used_at = EXCLUDED.last_used_at
			WHERE EXCLUDED.last_used_at - commercial_api_key_activity.last_used_at > interval '60 seconds'
		`, kID, now)
	}
}

// Usage returns the current term quota consumption and recent daily breakdown.
func (s *Store) Usage(ctx context.Context, workspaceID string) (UsageSummary, error) {
	if s.Pool == nil {
		return UsageSummary{}, ErrUnavailable
	}
	wsID, err := parseUUID(workspaceID)
	if err != nil {
		return UsageSummary{}, err
	}
	var pilotCode pgtype.Text
	var pilotUntil pgtype.Timestamptz
	var wsStart, wsEnd time.Time
	err = s.Pool.QueryRow(ctx, `
		SELECT pilot_plan_code, pilot_until, term_start, term_end
		FROM commercial_api_workspaces WHERE id = $1
	`, wsID).Scan(&pilotCode, &pilotUntil, &wsStart, &wsEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		return UsageSummary{}, ErrWorkspaceNotFound
	}
	if err != nil {
		return UsageSummary{}, ErrUnavailable
	}
	plan, termStart, termEnd, err := s.resolveEffectivePlan(ctx, s.Pool, workspaceID, wsStart, wsEnd, pilotCode, pilotUntil)
	if err != nil {
		return UsageSummary{}, err
	}
	var used int64
	if err := s.Pool.QueryRow(ctx, `
		SELECT COALESCE(sum(calls), 0)::bigint
		FROM commercial_api_usage_buckets
		WHERE workspace_id = $1 AND term_start = $2
	`, wsID, termStart).Scan(&used); err != nil {
		return UsageSummary{}, ErrUnavailable
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT day, endpoint_group, status_class, calls
		FROM commercial_api_usage_daily
		WHERE workspace_id = $1 AND term_start = $2
		ORDER BY day DESC, endpoint_group ASC, status_class ASC
		LIMIT 120
	`, wsID, termStart)
	if err != nil {
		return UsageSummary{}, ErrUnavailable
	}
	defer rows.Close()
	daily := make([]DailyUsagePoint, 0)
	for rows.Next() {
		var d pgtype.Date
		var pt DailyUsagePoint
		if err := rows.Scan(&d, &pt.EndpointGroup, &pt.StatusClass, &pt.Calls); err != nil {
			return UsageSummary{}, ErrUnavailable
		}
		pt.Day = d.Time.Format("2006-01-02")
		daily = append(daily, pt)
	}
	if rows.Err() != nil {
		return UsageSummary{}, ErrUnavailable
	}
	return UsageSummary{
		WorkspaceID:     workspaceID,
		Plan:            plan.Code,
		TermStart:       termStart,
		TermEnd:         termEnd,
		CallsUsed:       used,
		CallsLimit:      plan.MonthlyCalls,
		RateLimitPerMin: plan.RateLimitPerMin,
		Burst:           plan.Burst,
		HistoryMonths:   plan.HistoryMonths,
		MaxActiveKeys:   plan.MaxActiveKeys,
		Daily:           daily,
	}, nil
}

// ValidateActiveScope is exported for tests ensuring scope lists match domain.
func ValidateActiveScope(scopes []string) bool {
	return len(scopes) > 0 && slices.ContainsFunc(scopes, func(s string) bool { return s != "" })
}
