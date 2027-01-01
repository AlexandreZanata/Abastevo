// Package application orchestrates administrative login, session checks and
// audited mutations. Credentials are hashed before crossing the store port;
// the raw key, session token and CSRF token never enter persistence.
package application

import (
	"context"
	"encoding/json"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	entdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/domain"
	"github.com/jackc/pgx/v5"
)

// Session is the authenticated administrative principal. CSRF fields stay
// server-side and never serialize into a response.
type Session struct {
	ID             string
	KeyFingerprint string
	CSRFSalt       string
	CSRFHash       string
	CreatedAt      time.Time
	LastSeenAt     time.Time
	ExpiresAt      time.Time
	// MemberID is empty for the owner. Permissions are the current ones of
	// the person, read with the session on every request (B-BR-BO-02).
	MemberID    string
	MemberName  string
	Permissions []domain.Permission
}

// Owner reports a session opened with the owner key.
func (s Session) Owner() bool { return s.ID != "" && s.MemberID == "" }

// Allows reports whether the session may use one power.
func (s Session) Allows(need domain.Permission) bool {
	return s.ID != "" && domain.Allowed(s.Owner(), s.Permissions, need)
}

type LoginResult struct {
	Token       string
	CSRFToken   string
	Fingerprint string
	ExpiresAt   time.Time
}

type LoginInput struct {
	PresentedHash string
	IPHash        string
	RequestID     string
	Now           time.Time
	Verify        func() (fingerprint string, ok bool)
	// MemberKey says that the presented value has the shape of a personal
	// key, so the store looks for the person who holds it.
	MemberKey bool
	// Code is the one-time or recovery code of an enrolled person.
	Code string
	// Replaces is the lookup digest of the session that the same browser
	// still holds, or empty. A completed login ends it (B-BR-ADM-05).
	Replaces string
}

// Mutation is one audited command. Need is the power of the route; the store
// checks it again inside the transaction (B-BR-BO-03) and refuses an employee
// when it is empty.
type Mutation struct {
	SessionID    string
	Need         domain.Permission
	Action       string
	TargetType   string
	TargetID     string
	Reason       string
	Key          string
	RequestHash  string
	RequestID    string
	ClientIPHash string
	Now          time.Time
}

type MutationResult struct {
	Status   int
	Body     []byte
	Replayed bool
}

// AuditEvent is one append-only row written by the mutation helper.
type AuditEvent struct {
	Action, TargetType, TargetID, Reason string
	Before, After                        []byte
}

type Account struct {
	ID          string
	Alias       string
	DisplayName string
	Status      string
	CreatedAt   time.Time
}

type PaidSummary struct {
	State      string
	ValidUntil *time.Time
}

type AccountDetail struct {
	Account Account
	Grants  []entdomain.Grant
	Paid    PaidSummary
}

type AuditRecord struct {
	ID           int64           `json:"id"`
	At           time.Time       `json:"at"`
	SessionID    string          `json:"session_id,omitempty"`
	MemberID     string          `json:"member_id,omitempty"`
	MemberName   string          `json:"member_name,omitempty"`
	Action       string          `json:"action"`
	TargetType   string          `json:"target_type"`
	TargetID     string          `json:"target_id"`
	Reason       string          `json:"reason"`
	Before       json.RawMessage `json:"before"`
	After        json.RawMessage `json:"after"`
	RequestID    string          `json:"request_id"`
	ClientIPHash string          `json:"client_ip_hash"`
}

// AuditByOwner asks for what the owner did, who has no member ID.
const AuditByOwner = "owner"

type AuditFilter struct {
	Action   string
	TargetID string
	// Member is empty, AuditByOwner or the ID of one person.
	Member   string
	BeforeAt time.Time
	BeforeID int64
	Limit    int
}

// GrantsPort is the entitlement-owned persistence surface. Every method joins
// the caller transaction.
type GrantsPort interface {
	LockEligibleAccount(context.Context, pgx.Tx, string) (entdomain.Grant, error)
	ActiveTx(context.Context, pgx.Tx, string, time.Time) ([]entdomain.Grant, error)
	SupersedeExpiredTx(context.Context, pgx.Tx, string, entdomain.Tier, time.Time) (*entdomain.Grant, error)
	CreateTx(context.Context, pgx.Tx, entdomain.NewGrant) (entdomain.Grant, error)
	RevokeTx(context.Context, pgx.Tx, string, time.Time, string) (entdomain.Grant, error)
	GetTx(context.Context, pgx.Tx, string) (entdomain.Grant, error)
	ListTx(context.Context, pgx.Tx, entdomain.GrantFilter) ([]entdomain.Grant, error)
	ListByAccountTx(context.Context, pgx.Tx, string) ([]entdomain.Grant, error)
}

type Store interface {
	Login(context.Context, LoginInput) (LoginResult, error)
	Authenticate(context.Context, string, time.Time) (Session, error)
	Logout(context.Context, Session, Mutation) (MutationResult, error)
	RevokeAll(context.Context, Session, Mutation) (MutationResult, error)
	Mutate(context.Context, Mutation, func(context.Context, pgx.Tx) (MutationResult, []AuditEvent, error)) (MutationResult, error)
	RunInTx(context.Context, func(context.Context, pgx.Tx) error) error
	SearchAccounts(context.Context, string) ([]Account, error)
	GetAccountTx(context.Context, pgx.Tx, string) (Account, error)
	PaidSummaryTx(context.Context, pgx.Tx, string) (PaidSummary, error)
	ListAudit(context.Context, AuditFilter) ([]AuditRecord, error)
}

type Service struct {
	Store  Store
	Team   TeamStore
	Grants GrantsPort
	// Factors is nil while the second factor does not exist (B-BR-BO-60).
	Factors SecondFactorStore
	Keys    []domain.ConfiguredKey
	Clock   func() time.Time
	NewID   func() (string, error)
}

func (s *Service) Enabled() bool { return s != nil && s.Store != nil && len(s.Keys) > 0 }

func (s *Service) now() time.Time {
	if s != nil && s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}

// Login validates the presented key against the configured hashes. The store
// enforces limits before invoking Verify, so even a malformed key consumes
// the same failure accounting.
func (s *Service) Login(ctx context.Context, rawKey, ipHash, requestID string) (LoginResult, error) {
	return s.LoginWithCode(ctx, rawKey, "", "", ipHash, requestID)
}

// LoginWithCode is Login for a person who confirmed a second factor. held is
// the session token that the browser sent, if any.
func (s *Service) LoginWithCode(ctx context.Context, rawKey, code, held, ipHash, requestID string) (LoginResult, error) {
	if !s.Enabled() {
		return LoginResult{}, domain.ErrDenied
	}
	if !domain.ValidHash(ipHash) {
		return LoginResult{}, domain.ErrInvalid
	}
	presented := domain.HashKey(rawKey)
	replaces := ""
	if domain.ValidToken(held) {
		replaces = domain.LookupDigest(held)
	}
	return s.Store.Login(ctx, LoginInput{
		Replaces:      replaces,
		PresentedHash: presented,
		Code:          code,
		IPHash:        ipHash,
		RequestID:     requestID,
		Now:           s.now(),
		MemberKey:     s.Team != nil && domain.ValidSecret(domain.MemberKeyPrefix, rawKey),
		Verify: func() (string, bool) {
			key, ok := domain.MatchKey(presented, s.Keys)
			return key.Fingerprint, ok
		},
	})
}

// Authenticate resolves one cookie token and rejects owner sessions whose key
// hash was removed by rotation. The store already refused a person who may not
// work; their key changes only together with their sessions (B-BR-BO-08).
func (s *Service) Authenticate(ctx context.Context, token string) (Session, error) {
	if !s.Enabled() || !domain.ValidToken(token) {
		return Session{}, domain.ErrUnauthorized
	}
	session, err := s.Store.Authenticate(ctx, token, s.now())
	if err != nil {
		return Session{}, err
	}
	if session.Owner() && !domain.FingerprintAllowed(session.KeyFingerprint, s.Keys) {
		return Session{}, domain.ErrUnauthorized
	}
	return session, nil
}

func (s *Service) Logout(ctx context.Context, session Session, m Mutation) (MutationResult, error) {
	if err := validateMutation(m); err != nil {
		return MutationResult{}, err
	}
	if session.ID == "" || session.ID != m.SessionID {
		return MutationResult{}, domain.ErrUnauthorized
	}
	m.Now = s.now()
	return s.Store.Logout(ctx, session, m)
}

func (s *Service) RevokeAll(ctx context.Context, session Session, m Mutation) (MutationResult, error) {
	if err := validateMutation(m); err != nil {
		return MutationResult{}, err
	}
	if session.ID == "" || session.ID != m.SessionID {
		return MutationResult{}, domain.ErrUnauthorized
	}
	m.Now = s.now()
	return s.Store.RevokeAll(ctx, session, m)
}

func validateMutation(m Mutation) error {
	if !domain.ValidReason(m.Reason) || !domain.ValidUUID(m.Key) || !domain.ValidHash(m.RequestHash) {
		return domain.ErrInvalid
	}
	if m.Action == "" || m.TargetType == "" || m.SessionID == "" {
		return domain.ErrInvalid
	}
	return nil
}

// AdminListAudit returns append-only audit rows with the requested filters.
func (s *Service) AdminListAudit(ctx context.Context, filter AuditFilter) ([]AuditRecord, error) {
	if s == nil || s.Store == nil {
		return nil, domain.ErrUnavailable
	}
	return s.Store.ListAudit(ctx, filter)
}
