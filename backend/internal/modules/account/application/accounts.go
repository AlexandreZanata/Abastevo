package application

import (
	"context"
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// Store is the persistence port behind every account use case. Atomicity
// lives here: TryConsume checks and marks a code in one step, Rotate swaps
// a family's tokens in one step, so concurrent retries cannot double-spend
// a code or fork a refresh chain. SEC01-C adds TryIssueCode,
// TryCreateKeyAccount and TryCreateFamily: aggregate/per-account
// admission and row insertion complete under one lock/transaction, so
// parallel floods cannot overshoot ceilings. The memory implementation
// guards with a mutex; the Postgres one uses advisory xact locks plus
// single-transaction check+insert. Provider links (P13-T03B) share the
// same contract: LinkProviderWithProof refuses cross-account binds,
// UnlinkProvider refuses the last login method.
type Store interface {
	SaveCode(ctx context.Context, rec domain.EmailCode) error
	CountCodesSince(ctx context.Context, addressHash string, sinceUnix int64) (int, error)
	CountAllCodesSince(ctx context.Context, sinceUnix int64) (int, error)
	CountKeyAccountsSince(ctx context.Context, sinceUnix int64) (int, error)
	CountLiveFamiliesByAccount(ctx context.Context, accountID string, nowUnix int64) (int, error)
	PurgeExpiredCodes(ctx context.Context, beforeUnix int64) (int, error)
	PurgeExpiredFamilies(ctx context.Context, beforeUnix int64) (int, error)
	// TryIssueCode also tells whether the address already opens an account.
	TryIssueCode(ctx context.Context, rec domain.EmailCode, nowUnix int64) (admitted, hasAccount bool, err error)
	TryCreateKeyAccount(ctx context.Context, acc domain.Account, cred domain.KeyCredential, nowUnix int64) error
	TryCreateFamily(ctx context.Context, fam domain.SessionFamily, nowUnix int64) error
	// DeleteCode compensates one issued code when downstream delivery
	// fails (SEC01-D quota rollback), so failed sends retain nothing. A code
	// that took a guess stays, dead, and keeps its count.
	DeleteCode(ctx context.Context, id string) error
	LatestCode(ctx context.Context, addressHash string) (domain.EmailCode, bool, error)
	TryConsume(ctx context.Context, addressHash, code string, hasher domain.CodeHasher, nowUnix int64) (domain.EmailCode, error)
	FindAccount(ctx context.Context, addressHash string) (domain.Account, bool, error)
	CreateAccount(ctx context.Context, acc domain.Account, addressHash string) error
	CreateFamily(ctx context.Context, fam domain.SessionFamily) error
	Family(ctx context.Context, familyID string) (domain.SessionFamily, bool, error)
	Rotate(ctx context.Context, familyID, expectedRefreshHash, refreshSalt, refreshHash, accessSalt, accessHash string, accessExpires, nowUnix int64) error
	// RefreshHistory returns the bounded hashed rotation history for
	// proven-reuse detection (SEC07-A): newest superseded verifiers
	// first, at most domain.MaxRefreshHistory. Never plaintext.
	RefreshHistory(ctx context.Context, familyID string) ([]domain.RotatedVerifier, error)
	RevokeFamily(ctx context.Context, familyID string, nowUnix int64) error
	RevokeAccount(ctx context.Context, accountID string, nowUnix int64) error
	GetAccount(ctx context.Context, accountID string) (domain.Account, bool, error)
	SuspendAccount(ctx context.Context, accountID string, nowUnix int64) error
	ReactivateAccount(ctx context.Context, accountID string) error
	// DeleteAccount revokes, captures contributor bindings into
	// durable erasure intents, queues sealed provider grants for
	// revocation and unlinks — atomically — returning the captured
	// contributor IDs for scope cleanup (SEC04-B, P13-T05).
	DeleteAccount(ctx context.Context, accountID string, nowUnix int64) ([]string, error)
	// ListErasureIntents replays durable intents after a crash
	// between revocation and scope cleanup (SEC04-B/D).
	ListErasureIntents(ctx context.Context, accountID string) ([]string, error)
	BindContributor(ctx context.Context, binding domain.ContributorBinding, auditID string) (domain.ContributorBinding, error)
	UnbindContributor(ctx context.Context, accountID, contributorID, auditID string, nowUnix int64) error
	ListBindings(ctx context.Context, accountID string) ([]domain.ContributorBinding, error)
	FindBindingOwner(ctx context.Context, contributorID string) (string, bool, error)
	ListBindingAudit(ctx context.Context, accountID string) ([]domain.BindingAudit, error)
	// LinkProviderWithProof checks the session proof, with a recent sign-in,
	// under the same lock as the write.
	LinkProviderWithProof(ctx context.Context, proof domain.SessionProof, link domain.ProviderLink) (domain.ProviderLink, error)
	UnlinkProvider(ctx context.Context, accountID, provider string) error
	ListProviders(ctx context.Context, accountID string) ([]domain.ProviderLink, error)
	FindProviderOwner(ctx context.Context, provider, subject string) (string, bool, error)
	// ResolveProviderAccount returns the account owning link's
	// provider subject or, when none does, creates candidate bound to
	// link in one transaction (P13-T05 native sign-in). Concurrent
	// first sign-ins for one subject converge on exactly one account;
	// only the creator observes created=true. The returned account
	// carries its stored status for the caller's usability check.
	ResolveProviderAccount(ctx context.Context, link domain.ProviderLink, candidate domain.Account) (domain.Account, bool, error)
	ResolveGoogleAccount(ctx context.Context, link domain.ProviderLink, candidate domain.Account, recovery domain.RecoveryAddress) (domain.Account, bool, error)
	// SaveProviderGrant stores one sealed provider refresh token,
	// replacing the account's previous grant for the same subject. It
	// serializes with DeleteAccount on the account row: a grant that
	// arrives after deletion is queued for revocation instead.
	SaveProviderGrant(ctx context.Context, grant domain.ProviderGrant) error
	CreateKeyAccount(ctx context.Context, acc domain.Account, cred domain.KeyCredential) error
	FindKeyCredentialByUsername(ctx context.Context, usernameHash string) (domain.KeyCredential, bool, error)
	FindKeyCredentialByLookup(ctx context.Context, lookup string) (domain.KeyCredential, bool, error)
	CountAddresses(ctx context.Context, accountID string) (int, error)
	TryConsumeNonce(ctx context.Context, nonce string, nowUnix int64) (bool, error)

	SignUpWithCode(ctx context.Context, proof EmailProof, hasher domain.CodeHasher, acc domain.Account, cred domain.KeyCredential, fam domain.SessionFamily) error
	RecoverWithCode(ctx context.Context, proof EmailProof, hasher domain.CodeHasher, cred domain.KeyCredential, fam domain.SessionFamily, auditID string) (domain.Account, error)
	TryCreateKeyFamily(ctx context.Context, fam domain.SessionFamily, verified domain.KeyCredential) (domain.Account, error)
	ReadProfile(ctx context.Context, proof domain.SessionProof) (domain.AccountProfile, error)
	UpdateProfileName(ctx context.Context, proof domain.SessionProof, name string) (domain.AccountProfile, error)
	AttachRecoveryEmail(ctx context.Context, proof domain.SessionProof, emailProof EmailProof, hasher domain.CodeHasher, auditID string) (domain.AccountProfile, error)
}

// Session is one issued login: opaque bearer tokens plus their lifetimes.
// Tokens are shown once here; only their salted hashes persist.
type Session struct {
	FamilyID        string
	AccountID       string
	AccessToken     string
	RefreshToken    string
	AccessExpires   int64
	AbsoluteExpires int64
}

// AuthResult is the outcome of a successful code consume.
type AuthResult struct {
	Account domain.Account
	Session Session
	Created bool
}

// DeletionReceipt is the safe acknowledgment for account deletion
// (SEC04-A): the recorded erasure intent, not completion. Scope
// execution follows in the worker through the deletion ledger;
// ContributorIDs stay server-side (intents table + scope ports) and
// never travel to the client beyond the requested flag.
type DeletionReceipt struct {
	AccountID        string
	ContributorIDs   []string
	ErasureRequested bool
}

// Service wires frozen policy to the Store and MailSender ports.
type Service struct {
	Clock  domain.Clock
	Hasher domain.CodeHasher
	Mail   domain.MailSender
	// MailEnabled gates code issuance on deployed delivery. Off by
	// default: with no delivery configured, RequestCode answers nil
	// before any store write, so unavailable dependencies leave no
	// retained issuances. Tests opt in explicitly.
	MailEnabled bool
	// OnCodeDeliveryFailure observes failures without message or address data.
	OnCodeDeliveryFailure func(ctx context.Context, compensationFailed bool)
	Store                 Store
	Verifier              domain.ProviderVerifier
	// NativeAudiences maps a native sign-in provider to the
	// server-configured client audience its identity tokens carry
	// (Apple: the app bundle ID). A missing or empty entry refuses
	// native sign-in closed with ErrProviderLoginUnavailable.
	NativeAudiences       map[string]string
	CompanyGoogleAudience string
	// Grants redeems native authorization codes into sealed provider
	// refresh tokens for revocation on deletion (App Store 5.1.1(v)).
	// Nil disables capture: sign-in still works and deletion queues
	// nothing to revoke.
	Grants GrantExchanger
	// OnGrantFailure observes best-effort capture failures. It never
	// receives the code or any token.
	OnGrantFailure func(ctx context.Context, provider string, err error)
	KeyProver      domain.KeyProver
	// RequestErasure enqueues owned scope cleanup for the captured
	// contributor IDs plus account-social erasure after revocation
	// (SEC04-B). Nil refuses deletion closed: unwired deletion would
	// repeat the AUD-05 disconnect. Tests set an explicit fake; the
	// composition root wires privacy jobs plus feedback erasure.
	RequestErasure func(ctx context.Context, accountID string, contributorIDs []string) error
	// RequestBillingExit records a durable stop-renewal intent before the
	// account is marked deleted. Nil refuses deletion closed until the
	// payment composition is wired (PAY-19).
	RequestBillingExit func(ctx context.Context, accountID string) error
	CodeGen            func() (string, error)
	TokenGen           func() (string, error)
	AliasGen           func() (string, error)
	KeyGen             func() (string, error)
	IDGen              func() (string, error)
}

// RequestCode issues a code when quota and cooldown allow. Unknown
// addresses, cooldown hits and quota exhaustion all answer nil: the caller
// cannot distinguish them, so no oracle leaks registration or limits.
// SEC01-C (B-BR-A02/A05): malformed shapes refuse before any store IO;
// per-address quota, aggregate ceiling and cooldown admit atomically via
// TryIssueCode before any row or mail exists.
func (s *Service) RequestCode(ctx context.Context, address string) error {
	return s.RequestCodeWithPurpose(ctx, address, domain.CodePurposeSignup, "")
}

func (s *Service) RequestCodeWithPurpose(ctx context.Context, address string, purpose domain.CodePurpose, locale string) error {
	// Delivery off answers nil before any store write: identical to
	// quota/cooldown/unknown, so no oracle leaks status and no rows
	// accumulate for a dependency that cannot deliver.
	if !s.MailEnabled {
		return nil
	}
	// Invalid shapes cost zero store IO: identical nil, no oracle.
	if !domain.ValidEmail(address) || !purpose.Valid() {
		return nil
	}
	now := s.Clock.NowUnix()
	hash := domain.AddressHash(address)
	code, err := s.CodeGen()
	if err != nil {
		return err
	}
	salt, err := s.Hasher.NewSalt()
	if err != nil {
		return err
	}
	id, err := s.IDGen()
	if err != nil {
		return err
	}
	rec := domain.EmailCode{
		ID:          id,
		AddressHash: hash,
		Salt:        salt,
		Hash:        s.Hasher.Hash(salt, code),
		IssuedAt:    now,
	}
	admitted, hasAccount, err := s.Store.TryIssueCode(ctx, rec, now)
	if err != nil {
		return err
	}
	if !admitted {
		return nil
	}
	// SEC01-D quota rollback: a failed send compensates the admitted
	// row, so failed deliveries consume no budget. The client can cause
	// the failure by hanging up, so guesses made meanwhile stay counted.
	if sender, ok := s.Mail.(domain.LocalizedMailSender); ok {
		err = sender.SendCodeWithPurpose(ctx, address, code, purpose.CopyFor(hasAccount), locale)
	} else {
		err = s.Mail.SendCode(ctx, address, code)
	}
	if err != nil {
		// Client cancellation can itself interrupt SMTP. Use a bounded
		// independent context to clear the undelivered code and its quota.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		cleanupErr := s.Store.DeleteCode(cleanup, rec.ID)
		if s.OnCodeDeliveryFailure != nil {
			s.OnCodeDeliveryFailure(ctx, cleanupErr != nil)
		}
		return domain.ErrMailDelivery
	}
	return nil
}

// ConsumeCode redeems one code for a session, creating the FREE account on
// first login. The store matches by hash across the address rows, so same-
// second issuance never misattributes a guess; wrong codes and unknown
// addresses share ErrCodeUnknown.
func (s *Service) ConsumeCode(ctx context.Context, address, code string) (AuthResult, error) {
	now := s.Clock.NowUnix()
	hash := domain.AddressHash(address)
	if acc, found, err := s.Store.FindAccount(ctx, hash); err != nil {
		return AuthResult{}, err
	} else if found {
		// Pre-check refuses suspended accounts without burning the
		// presented code. Deleted addresses are already unlinked, so a
		// later signup with the same address mints a new account.
		if err := accountUsable(acc); err != nil {
			return AuthResult{}, err
		}
	}
	if _, err := s.Store.TryConsume(ctx, hash, code, s.Hasher, now); err != nil {
		return AuthResult{}, err
	}
	acc, found, err := s.Store.FindAccount(ctx, hash)
	if err != nil {
		return AuthResult{}, err
	}
	created := false
	if !found {
		alias, err := s.AliasGen()
		if err != nil {
			return AuthResult{}, err
		}
		id, err := s.IDGen()
		if err != nil {
			return AuthResult{}, err
		}
		acc = domain.Account{ID: id, Alias: alias, Status: domain.StatusActive, CreatedAt: now}
		if err := s.Store.CreateAccount(ctx, acc, hash); err != nil {
			if errors.Is(err, domain.ErrAddressLinked) {
				// Lost race with a parallel signup: log into the winner.
				acc, found, err = s.Store.FindAccount(ctx, hash)
				if err != nil || !found {
					return AuthResult{}, domain.ErrAddressLinked
				}
			} else {
				return AuthResult{}, err
			}
		} else {
			created = true
		}
	}
	sess, err := s.newSession(ctx, acc.ID, now)
	if err != nil {
		return AuthResult{}, err
	}
	// Race guard: a suspension or deletion interleaved with issuance must
	// not leave a live session behind. The fresh family is revoked before
	// refusing, so the outcome is identical to a pre-issue suspension.
	if live, found, err := s.Store.GetAccount(ctx, acc.ID); err != nil {
		_ = s.Store.RevokeFamily(ctx, sess.FamilyID, now)
		return AuthResult{}, err
	} else if !found {
		_ = s.Store.RevokeFamily(ctx, sess.FamilyID, now)
		return AuthResult{}, domain.ErrAccountNotFound
	} else if err := accountUsable(live); err != nil {
		_ = s.Store.RevokeAccount(ctx, acc.ID, now)
		return AuthResult{}, err
	}
	return AuthResult{Account: acc, Session: sess, Created: created}, nil
}

// Refresh rotates a family's tokens. A superseded refresh token revokes the
// whole family before failing: token theft cannot fork a parallel chain.
func (s *Service) Refresh(ctx context.Context, familyID, refreshToken string) (Session, error) {
	now := s.Clock.NowUnix()
	fam, found, err := s.Store.Family(ctx, familyID)
	if err != nil {
		return Session{}, err
	}
	if !found {
		// Retention removes expired families only (PurgeExpiredFamilies). On
		// this answer an app signs in again with the account key it saved; on
		// ErrCodeUnknown it would discard the key.
		return Session{}, domain.ErrSessionExpired
	}
	// Status leads: suspended and deleted accounts refuse before token
	// checks, so moderation/erasure takes effect with stable verdicts.
	acc, found, err := s.Store.GetAccount(ctx, fam.AccountID)
	if err != nil {
		return Session{}, err
	}
	if !found {
		return Session{}, domain.ErrAccountNotFound
	}
	if err := accountUsable(acc); err != nil {
		return Session{}, err
	}
	if fam.RevokedAt != 0 {
		return Session{}, domain.ErrSessionRevoked
	}
	if domain.RefreshExpired(fam.IssuedAt, now) {
		return Session{}, domain.ErrSessionExpired
	}
	if !fam.Refreshable() {
		// A company_web family never rotates. Any presented token gets
		// the invalid-credential refusal, so the purpose leaks nothing.
		return Session{}, domain.ErrSessionInvalid
	}
	if !s.Hasher.Equal(fam.RefreshHash, fam.RefreshSalt, refreshToken) {
		// SEC07-A proof-based reuse: only a token matching the bounded
		// hashed rotation history proves theft and revokes the family.
		// A random invalid credential refuses fail-closed with a
		// distinct verdict and leaves the live family untouched.
		// Neither branch logs tokens or family identifiers.
		hist, herr := s.Store.RefreshHistory(ctx, familyID)
		if herr != nil {
			return Session{}, herr
		}
		for _, v := range hist {
			if s.Hasher.Equal(v.Hash, v.Salt, refreshToken) {
				if err := s.Store.RevokeFamily(ctx, familyID, now); err != nil {
					return Session{}, err
				}
				return Session{}, domain.ErrSessionReuse
			}
		}
		return Session{}, domain.ErrSessionInvalid
	}
	sess, err := s.rotate(ctx, fam, now)
	if err != nil {
		return Session{}, err
	}
	// Race guard: a suspension or deletion interleaved with rotation must
	// not leave fresh tokens behind. The rotated family is revoked
	// before refusing.
	if live, found, err := s.Store.GetAccount(ctx, fam.AccountID); err != nil {
		_ = s.Store.RevokeFamily(ctx, fam.ID, now)
		return Session{}, err
	} else if !found {
		_ = s.Store.RevokeFamily(ctx, fam.ID, now)
		return Session{}, domain.ErrAccountNotFound
	} else if err := accountUsable(live); err != nil {
		_ = s.Store.RevokeFamily(ctx, fam.ID, now)
		return Session{}, err
	}
	return sess, nil
}

// ValidateAccess checks one access token for transport guards.
func (s *Service) ValidateAccess(ctx context.Context, familyID, accessToken string) (string, error) {
	now := s.Clock.NowUnix()
	fam, found, err := s.Store.Family(ctx, familyID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", domain.ErrSessionExpired
	}
	// Status leads here as well, covering every session-authenticated
	// transport (revoke, unlink, list, delete) in one place.
	acc, found, err := s.Store.GetAccount(ctx, fam.AccountID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", domain.ErrAccountNotFound
	}
	if err := accountUsable(acc); err != nil {
		return "", err
	}
	if fam.RevokedAt != 0 {
		return "", domain.ErrSessionRevoked
	}
	if now > fam.AccessExpires {
		return "", domain.ErrSessionExpired
	}
	if !s.Hasher.Equal(fam.AccessHash, fam.AccessSalt, accessToken) {
		return "", domain.ErrCodeUnknown
	}
	return fam.AccountID, nil
}

// RevokeAll revokes every session family of an account (logout everywhere,
// device loss, provider change, deletion).
func (s *Service) RevokeAll(ctx context.Context, accountID string) error {
	return s.Store.RevokeAccount(ctx, accountID, s.Clock.NowUnix())
}

func (s *Service) newSession(ctx context.Context, accountID string, now int64) (Session, error) {
	familyID, err := s.IDGen()
	if err != nil {
		return Session{}, err
	}
	return s.storeSession(ctx, accountID, familyID, now)
}

func (s *Service) rotate(ctx context.Context, fam domain.SessionFamily, now int64) (Session, error) {
	access, refresh, accessSalt, refreshSalt, err := s.mintTokens()
	if err != nil {
		return Session{}, err
	}
	accessExpires := now + domain.SessionAccessTTLSeconds
	if err := s.Store.Rotate(ctx, fam.ID, fam.RefreshHash, refreshSalt, s.Hasher.Hash(refreshSalt, refresh),
		accessSalt, s.Hasher.Hash(accessSalt, access), accessExpires, now); err != nil {
		if errors.Is(err, domain.ErrSessionReuse) {
			// Lost a rotation race after the check: fail closed.
			if rerr := s.Store.RevokeFamily(ctx, fam.ID, now); rerr != nil {
				return Session{}, rerr
			}
		}
		return Session{}, err
	}
	return Session{
		FamilyID:        fam.ID,
		AccountID:       fam.AccountID,
		AccessToken:     access,
		RefreshToken:    refresh,
		AccessExpires:   accessExpires,
		AbsoluteExpires: fam.IssuedAt + int64(domain.RefreshAbsoluteLifetimeDays)*24*3600,
	}, nil
}

func (s *Service) storeSession(ctx context.Context, accountID, familyID string, now int64) (Session, error) {
	return s.storeSessionPurpose(ctx, accountID, familyID, now, domain.SessionPurposeStandard)
}
func (s *Service) storeSessionPurpose(ctx context.Context, accountID, familyID string, now int64, purpose domain.SessionPurpose) (Session, error) {
	fam, session, err := s.mintSession(accountID, familyID, now)
	fam.Purpose = purpose
	if err != nil {
		return Session{}, err
	}
	// SEC01-C per-account session budget admits atomically before any
	// row exists; over-budget refuses with a stable budget error.
	if err := s.Store.TryCreateFamily(ctx, fam, now); err != nil {
		return Session{}, err
	}
	return session, nil
}

func (s *Service) mintSession(accountID, familyID string, now int64) (domain.SessionFamily, Session, error) {
	access, refresh, accessSalt, refreshSalt, err := s.mintTokens()
	if err != nil {
		return domain.SessionFamily{}, Session{}, err
	}
	accessExpires := now + domain.SessionAccessTTLSeconds
	fam := domain.SessionFamily{
		ID:            familyID,
		AccountID:     accountID,
		RefreshSalt:   refreshSalt,
		RefreshHash:   s.Hasher.Hash(refreshSalt, refresh),
		AccessSalt:    accessSalt,
		AccessHash:    s.Hasher.Hash(accessSalt, access),
		AccessExpires: accessExpires,
		IssuedAt:      now,
		Purpose:       domain.SessionPurposeStandard,
	}
	return fam, Session{
		FamilyID:        familyID,
		AccountID:       accountID,
		AccessToken:     access,
		RefreshToken:    refresh,
		AccessExpires:   accessExpires,
		AbsoluteExpires: now + int64(domain.RefreshAbsoluteLifetimeDays)*24*3600,
	}, nil
}

func (s *Service) mintTokens() (access, refresh, accessSalt, refreshSalt string, err error) {
	if access, err = s.TokenGen(); err != nil {
		return "", "", "", "", err
	}
	if refresh, err = s.TokenGen(); err != nil {
		return "", "", "", "", err
	}
	if accessSalt, err = s.Hasher.NewSalt(); err != nil {
		return "", "", "", "", err
	}
	if refreshSalt, err = s.Hasher.NewSalt(); err != nil {
		return "", "", "", "", err
	}
	return access, refresh, accessSalt, refreshSalt, nil
}
