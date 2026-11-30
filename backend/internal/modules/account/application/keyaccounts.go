package application

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// KeyAccount is the outcome of a key-account signup: the account plus the
// account key shown exactly once. Only the salted verifier persists.
type KeyAccount struct {
	Account domain.Account
	Key     string
}

// keyCreateAttempts bounds key-collision retries; 158-bit entropy makes
// even one retry near-impossible, three keeps failure explainable.
const keyCreateAttempts = 3

// CreateKeyAccount mints an anonymous account for username and returns the
// single-display account key. Usernames collide visibly (409) so the
// contributor can pick another; keys never collide observably.
// SEC01-C (B-BR-A01/A05): aggregate hourly ceiling admits atomically via
// TryCreateKeyAccount before any row exists; over-budget refuses with
// ErrAggregateExhausted so distinct-username floods cannot bypass it.
func (s *Service) CreateKeyAccount(ctx context.Context, username string) (KeyAccount, error) {
	if !domain.ValidUsername(username) {
		return KeyAccount{}, domain.ErrUsernameInvalid
	}
	name := domain.NormalizeUsername(username)
	usernameHash := domain.UsernameHash(name)
	if _, found, err := s.Store.FindKeyCredentialByUsername(ctx, usernameHash); err != nil {
		return KeyAccount{}, err
	} else if found {
		return KeyAccount{}, domain.ErrUsernameTaken
	}
	now := s.Clock.NowUnix()
	id, err := s.IDGen()
	if err != nil {
		return KeyAccount{}, err
	}
	acc := domain.Account{ID: id, Alias: name, Status: domain.StatusActive, CreatedAt: now}
	for attempt := 0; attempt < keyCreateAttempts; attempt++ {
		canonical, cred, err := s.mintKey(now)
		if err != nil {
			return KeyAccount{}, err
		}
		cred.AccountID = id
		cred.UsernameHash = usernameHash
		if err := s.Store.TryCreateKeyAccount(ctx, acc, cred, now); err != nil {
			if err == domain.ErrKeyCollision {
				continue
			}
			return KeyAccount{}, err
		}
		return KeyAccount{Account: acc, Key: canonical}, nil
	}
	return KeyAccount{}, domain.ErrKeyCollision
}

// LoginWithKey authenticates with the account key alone: the lookup finds
// the candidate row and the salted verifier confirms. Unknown keys, wrong
// keys and dead accounts share ErrKeyInvalid-shaped failures with no
// oracle; sessions reuse the standard rotating family machinery.
func (s *Service) LoginWithKey(ctx context.Context, rawKey string) (AuthResult, error) {
	return s.LoginWithKeyPurpose(ctx, rawKey, domain.SessionPurposeStandard)
}

// LoginWithKeyPurpose is LoginWithKey for a stated family purpose. The
// company web app asks for a company_web family: single-use proof for its
// cookie exchange that never refreshes and leaves the session budget once
// its access token expires or is exchanged. Admission is unchanged.
func (s *Service) LoginWithKeyPurpose(ctx context.Context, rawKey string, purpose domain.SessionPurpose) (AuthResult, error) {
	if _, ok := domain.ParseSessionPurpose(string(purpose)); !ok {
		return AuthResult{}, domain.ErrSessionPurposeInvalid
	}
	canonical, err := domain.CanonicalKey(rawKey)
	if err != nil {
		return AuthResult{}, domain.ErrKeyInvalid
	}
	cred, found, err := s.Store.FindKeyCredentialByLookup(ctx, domain.KeyLookup(canonical))
	if err != nil {
		return AuthResult{}, err
	}
	if !found {
		return AuthResult{}, domain.ErrKeyInvalid
	}
	if !s.Hasher.Equal(cred.KeyHash, cred.KeySalt, canonical) {
		return AuthResult{}, domain.ErrKeyInvalid
	}
	familyID, err := s.IDGen()
	if err != nil {
		return AuthResult{}, err
	}
	fam, session, err := s.mintSession(cred.AccountID, familyID, s.Clock.NowUnix())
	if err != nil {
		return AuthResult{}, err
	}
	fam.Purpose = purpose
	acc, err := s.Store.TryCreateKeyFamily(ctx, fam, cred)
	if err != nil {
		return AuthResult{}, err
	}
	return AuthResult{Account: acc, Session: session}, nil
}

func (s *Service) mintKey(now int64) (string, domain.KeyCredential, error) {
	raw, err := s.KeyGen()
	if err != nil {
		return "", domain.KeyCredential{}, err
	}
	canonical, err := domain.CanonicalKey(raw)
	if err != nil {
		return "", domain.KeyCredential{}, err
	}
	salt, err := s.Hasher.NewSalt()
	if err != nil {
		return "", domain.KeyCredential{}, err
	}
	return canonical, domain.KeyCredential{
		KeyLookup: domain.KeyLookup(canonical),
		KeySalt:   salt,
		KeyHash:   s.Hasher.Hash(salt, canonical),
		CreatedAt: now,
	}, nil
}
