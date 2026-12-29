package application

import (
	"context"
	"sort"
	"sync"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// MemStore is the mutex-guarded memory Store for unit tests and local-only
// runs. It honors the exact atomicity contract Postgres implements in
// P13-T02B: TryConsume and Rotate complete under one lock so the same
// interleavings are covered here first.
type MemStore struct {
	mu            sync.Mutex
	codes         []domain.EmailCode
	byAddr        map[string][]int
	accounts      map[string]domain.Account
	accountIDs    map[string]string
	accountsByID  map[string]domain.Account
	recoveryHints map[string]string
	families      map[string]*domain.SessionFamily
	links         map[string]map[string]domain.ProviderLink
	bySubject     map[string]string
	nonces        map[string]bool
	bindings      map[string]map[string]domain.ContributorBinding
	byContributor map[string]string
	audit         map[string][]domain.BindingAudit
	keyCreds      map[string]domain.KeyCredential
	keyAdmissions []int64
	keyByUsername map[string]string
	keyByLookup   map[string]string
	// intents holds durable account-erasure intents (SEC04-B):
	// contributor IDs captured at deletion for scope cleanup.
	intents         map[erasureIntentKey]int64
	erasureRequests map[string]int64
	// refreshHist holds bounded hashed rotation histories (SEC07-A):
	// newest superseded verifiers first, at most
	// domain.MaxRefreshHistory per family. Salted hashes only.
	refreshHist map[string][]domain.RotatedVerifier
	// grants holds sealed provider refresh tokens per account, keyed by
	// provider and subject; revocations is the deletion-time queue
	// (P13-T05).
	grants      map[string]map[string]domain.ProviderGrant
	revocations map[string]*memRevocation
}

type memRevocation struct {
	rev         domain.GrantRevocation
	nextAttempt int64
	leaseUntil  int64
}

type erasureIntentKey struct {
	accountID     string
	contributorID string
}

// NewMemStore returns an empty memory store.
func NewMemStore() *MemStore {
	return &MemStore{
		byAddr:          map[string][]int{},
		accounts:        map[string]domain.Account{},
		accountIDs:      map[string]string{},
		accountsByID:    map[string]domain.Account{},
		recoveryHints:   map[string]string{},
		families:        map[string]*domain.SessionFamily{},
		links:           map[string]map[string]domain.ProviderLink{},
		bySubject:       map[string]string{},
		nonces:          map[string]bool{},
		bindings:        map[string]map[string]domain.ContributorBinding{},
		byContributor:   map[string]string{},
		audit:           map[string][]domain.BindingAudit{},
		keyCreds:        map[string]domain.KeyCredential{},
		keyByUsername:   map[string]string{},
		keyByLookup:     map[string]string{},
		intents:         map[erasureIntentKey]int64{},
		erasureRequests: map[string]int64{},
		refreshHist:     map[string][]domain.RotatedVerifier{},
		grants:          map[string]map[string]domain.ProviderGrant{},
		revocations:     map[string]*memRevocation{},
	}
}

func (m *MemStore) SaveCode(_ context.Context, rec domain.EmailCode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.codes = append(m.codes, rec)
	m.byAddr[rec.AddressHash] = append(m.byAddr[rec.AddressHash], len(m.codes)-1)
	return nil
}

func (m *MemStore) CountCodesSince(_ context.Context, addressHash string, sinceUnix int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, i := range m.byAddr[addressHash] {
		if m.codes[i].IssuedAt >= sinceUnix {
			n++
		}
	}
	return n, nil
}

// CountAllCodesSince counts issued codes across all addresses since
// sinceUnix (SEC01-C aggregate mail admission). Storage accounting
// stays hashed: only counts travel, never addresses.
func (m *MemStore) CountAllCodesSince(_ context.Context, sinceUnix int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, rec := range m.codes {
		if rec.IssuedAt >= sinceUnix {
			n++
		}
	}
	return n, nil
}

// CountKeyAccountsSince counts key-account creations since sinceUnix
// (SEC01-C aggregate username admission).
func (m *MemStore) CountKeyAccountsSince(_ context.Context, sinceUnix int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, admittedAt := range m.keyAdmissions {
		if admittedAt >= sinceUnix {
			n++
		}
	}
	return n, nil
}

// CountLiveFamiliesByAccount counts the session families of one account
// that occupy the SEC01-C per-account session budget at nowUnix
// (domain.SessionFamily.CountsTowardBudget).
func (m *MemStore) CountLiveFamiliesByAccount(_ context.Context, accountID string, nowUnix int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.liveFamiliesLocked(accountID, nowUnix), nil
}

func (m *MemStore) liveFamiliesLocked(accountID string, nowUnix int64) int {
	n := 0
	for _, fam := range m.families {
		if fam.AccountID == accountID && fam.CountsTowardBudget(nowUnix) {
			n++
		}
	}
	return n
}

// PurgeExpiredCodes deletes code verifiers older than beforeUnix and
// reports the removed rows (SEC01-C bounded retention). Callers pass
// now-(CodeTTL+CodePurgeGrace); audit history inside the window stays.
func (m *MemStore) PurgeExpiredCodes(_ context.Context, beforeUnix int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.codes[:0]
	purged := 0
	for _, rec := range m.codes {
		if rec.IssuedAt < beforeUnix {
			purged++
			continue
		}
		kept = append(kept, rec)
	}
	m.codes = kept
	m.byAddr = map[string][]int{}
	for i, rec := range m.codes {
		m.byAddr[rec.AddressHash] = append(m.byAddr[rec.AddressHash], i)
	}
	return purged, nil
}

// PurgeExpiredFamilies deletes absolutely-expired families older than
// beforeUnix and reports the removed rows (SEC01-C bounded
// retention). Revoked families stay.
func (m *MemStore) PurgeExpiredFamilies(_ context.Context, beforeUnix int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	purged := 0
	for id, fam := range m.families {
		if fam.RevokedAt == 0 && fam.IssuedAt < beforeUnix && domain.RefreshExpired(fam.IssuedAt, beforeUnix) {
			delete(m.families, id)
			purged++
		}
	}
	return purged, nil
}

// TryIssueCode atomically admits one code issuance (SEC01-C,
// B-BR-A02/A05): suspended/deleted, per-address quota, aggregate
// ceiling and resend cooldown all refuse with admitted=false (no
// oracle, no rows), otherwise the verifier persists and admitted=true.
// One mutex guards check+insert so parallel floods cannot overshoot.
func (m *MemStore) TryIssueCode(_ context.Context, rec domain.EmailCode, nowUnix int64) (admitted, hasAccount bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if acc, ok := m.accounts[rec.AddressHash]; ok {
		if acc.Status != domain.StatusActive {
			return false, false, nil
		}
		hasAccount = true
	}
	perAddr := 0
	for _, i := range m.byAddr[rec.AddressHash] {
		if m.codes[i].IssuedAt >= nowUnix-3600 {
			perAddr++
		}
	}
	if perAddr >= domain.MaxCodesPerAddressPerHour {
		return false, false, nil
	}
	agg := 0
	for _, c := range m.codes {
		if c.IssuedAt >= nowUnix-3600 {
			agg++
		}
	}
	if agg >= domain.MaxAggregateCodesPerHour {
		return false, false, nil
	}
	if idx := m.byAddr[rec.AddressHash]; len(idx) > 0 {
		latest := m.codes[idx[len(idx)-1]]
		if latest.ConsumedAt == 0 && !domain.CodeExpired(latest.IssuedAt, nowUnix) &&
			!domain.ResendAllowed(latest.IssuedAt, nowUnix) {
			return false, false, nil
		}
	}
	m.codes = append(m.codes, rec)
	m.byAddr[rec.AddressHash] = append(m.byAddr[rec.AddressHash], len(m.codes)-1)
	return true, hasAccount, nil
}

// TryCreateKeyAccount atomically admits one key-account creation
// (SEC01-C, B-BR-A01/A05): aggregate hourly ceiling refuses with
// ErrAggregateExhausted; username/key races keep their frozen
// verdicts. One lock covers count+insert.
func (m *MemStore) TryCreateKeyAccount(_ context.Context, acc domain.Account, cred domain.KeyCredential, nowUnix int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.createKeyAccountLocked(acc, cred, nowUnix)
}

func (m *MemStore) createKeyAccountLocked(acc domain.Account, cred domain.KeyCredential, nowUnix int64) error {
	n := 0
	live := m.keyAdmissions[:0]
	for _, admittedAt := range m.keyAdmissions {
		if admittedAt >= nowUnix-3600 {
			live = append(live, admittedAt)
			n++
		}
	}
	m.keyAdmissions = live
	if n >= domain.MaxKeyAccountsPerHour {
		return domain.ErrAggregateExhausted
	}
	if owner, ok := m.keyByUsername[cred.UsernameHash]; ok && owner != acc.ID {
		return domain.ErrUsernameTaken
	}
	if owner, ok := m.keyByLookup[cred.KeyLookup]; ok && owner != acc.ID {
		return domain.ErrKeyCollision
	}
	m.keyAdmissions = append(m.keyAdmissions, nowUnix)
	m.accountsByID[acc.ID] = acc
	m.keyCreds[acc.ID] = cred
	m.keyByUsername[cred.UsernameHash] = acc.ID
	m.keyByLookup[cred.KeyLookup] = acc.ID
	return nil
}

// TryCreateFamily atomically admits one session family (SEC01-C,
// B-BR-A04): live families at cap refuse with
// ErrSessionBudgetExhausted. Revoked and absolutely-expired rows do
// not consume budget.
func (m *MemStore) TryCreateFamily(_ context.Context, fam domain.SessionFamily, nowUnix int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.admitFamilyLocked(fam, nowUnix)
}

func (m *MemStore) admitFamilyLocked(fam domain.SessionFamily, nowUnix int64) error {
	if m.liveFamiliesLocked(fam.AccountID, nowUnix) >= domain.MaxLiveSessionsPerAccount {
		return domain.ErrSessionBudgetExhausted
	}
	cp := fam
	m.families[fam.ID] = &cp
	return nil
}

// DeleteCode compensates one issued code by ID (SEC01-D quota
// rollback). Unknown IDs converge no-op so compensating a
// never-persisted issuance stays safe under races.
func (m *MemStore) DeleteCode(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.codes[:0]
	for _, rec := range m.codes {
		if rec.ID == id {
			if rec.Attempts == 0 {
				continue
			}
			if rec.ConsumedAt == 0 {
				rec.ConsumedAt = rec.IssuedAt
			}
		}
		kept = append(kept, rec)
	}
	m.codes = kept
	m.byAddr = map[string][]int{}
	for i, rec := range m.codes {
		m.byAddr[rec.AddressHash] = append(m.byAddr[rec.AddressHash], i)
	}
	return nil
}

func (m *MemStore) LatestCode(_ context.Context, addressHash string) (domain.EmailCode, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := m.byAddr[addressHash]
	if len(idx) == 0 {
		return domain.EmailCode{}, false, nil
	}
	return m.codes[idx[len(idx)-1]], true, nil
}

func (m *MemStore) TryConsume(_ context.Context, addressHash, code string, hasher domain.CodeHasher, nowUnix int64) (domain.EmailCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.consumeCodeLocked(addressHash, code, hasher, nowUnix, true)
}

func (m *MemStore) consumeCodeLocked(addressHash, code string, hasher domain.CodeHasher, nowUnix int64, legacyLockVerdict bool) (domain.EmailCode, error) {
	rec, err := m.verifyCodeLocked(addressHash, code, hasher, nowUnix, legacyLockVerdict)
	if err != nil {
		return domain.EmailCode{}, err
	}
	rec.ConsumedAt = nowUnix
	return *rec, nil
}

func (m *MemStore) verifyCodeLocked(addressHash, code string, hasher domain.CodeHasher, nowUnix int64, legacyLockVerdict bool) (*domain.EmailCode, error) {
	idx := m.byAddr[addressHash]
	// Match-first: a presented code decides its own row, so same-second
	// issuance never burns attempts on a sibling row.
	var match *domain.EmailCode
	failed := 0
	for i := len(idx) - 1; i >= 0; i-- {
		rec := &m.codes[idx[i]]
		if hasher.Equal(rec.Hash, rec.Salt, code) && match == nil {
			match = rec
		}
		if rec.IssuedAt >= nowUnix-domain.CodeGuessWindowSeconds {
			failed += rec.Attempts
		}
	}
	if domain.CodeGuessBudgetSpent(failed) {
		return nil, domain.ErrCodeUnknown
	}
	if match != nil {
		if match.ConsumedAt != 0 {
			return nil, domain.ErrCodeConsumed
		}
		if domain.CodeExpired(match.IssuedAt, nowUnix) {
			return nil, domain.ErrCodeExpired
		}
		if !domain.AttemptAllowed(match.Attempts) {
			return nil, domain.ErrCodeAttemptsExhausted
		}
		return match, nil
	}
	// No match: wrong codes stay indistinguishable from unknown addresses.
	// States surface only on hash match (proof of possession). Every live
	// code loses an attempt; the newest one gives the legacy lock verdict.
	verdict := domain.ErrCodeUnknown
	newest := true
	for i := len(idx) - 1; i >= 0; i-- {
		rec := &m.codes[idx[i]]
		if !rec.Live(nowUnix) {
			continue
		}
		rec.Attempts++
		if newest && legacyLockVerdict && !domain.AttemptAllowed(rec.Attempts) {
			verdict = domain.ErrCodeAttemptsExhausted
		}
		newest = false
	}
	return nil, verdict
}

func (m *MemStore) FindAccount(_ context.Context, addressHash string) (domain.Account, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	acc, ok := m.accounts[addressHash]
	return acc, ok, nil
}

func (m *MemStore) CreateAccount(_ context.Context, acc domain.Account, addressHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.accounts[addressHash]; ok && existing.ID != acc.ID {
		return domain.ErrAddressLinked
	}
	m.accounts[addressHash] = acc
	m.accountIDs[acc.ID] = addressHash
	m.accountsByID[acc.ID] = acc
	return nil
}

func (m *MemStore) CreateFamily(_ context.Context, fam domain.SessionFamily) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := fam
	m.families[fam.ID] = &cp
	return nil
}

func (m *MemStore) Family(_ context.Context, familyID string) (domain.SessionFamily, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fam, ok := m.families[familyID]
	if !ok {
		return domain.SessionFamily{}, false, nil
	}
	return *fam, true, nil
}

func (m *MemStore) Rotate(_ context.Context, familyID, expectedRefreshHash, refreshSalt, refreshHash, accessSalt, accessHash string, accessExpires, _ int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	fam, ok := m.families[familyID]
	if !ok {
		return domain.ErrCodeUnknown
	}
	if !fam.Refreshable() {
		return domain.ErrSessionInvalid
	}
	if !domain.EqualHash(fam.RefreshHash, expectedRefreshHash) {
		return domain.ErrSessionReuse
	}
	// SEC07-A: archive the superseded verifier before swapping, newest
	// first, bounded so history cannot grow without limit.
	hist := append([]domain.RotatedVerifier{{Salt: fam.RefreshSalt, Hash: fam.RefreshHash}}, m.refreshHist[familyID]...)
	if len(hist) > domain.MaxRefreshHistory {
		hist = hist[:domain.MaxRefreshHistory]
	}
	m.refreshHist[familyID] = hist
	fam.RefreshSalt, fam.RefreshHash = refreshSalt, refreshHash
	fam.AccessSalt, fam.AccessHash = accessSalt, accessHash
	fam.AccessExpires = accessExpires
	return nil
}

// RefreshHistory returns the bounded hashed rotation history, newest
// first (SEC07-A). Callers compare with the token hasher; the memory
// copy stays internal.
func (m *MemStore) RefreshHistory(_ context.Context, familyID string) ([]domain.RotatedVerifier, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.RotatedVerifier(nil), m.refreshHist[familyID]...), nil
}

func (m *MemStore) RevokeFamily(_ context.Context, familyID string, nowUnix int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if fam, ok := m.families[familyID]; ok {
		fam.RevokedAt = nowUnix
	}
	return nil
}

func (m *MemStore) RevokeAccount(_ context.Context, accountID string, nowUnix int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, fam := range m.families {
		if fam.AccountID == accountID {
			fam.RevokedAt = nowUnix
		}
	}
	return nil
}

func subjectKey(provider, subject string) string {
	return provider + "\x00" + subject
}

// linkProviderLocked binds a verified subject, refusing cross-account binds.
// Same-account relinks converge; same-account provider rotation updates
// the stored subject.
func (m *MemStore) linkProviderLocked(link domain.ProviderLink) error {
	if !domain.ValidProvider(link.Provider) || link.Issuer == "" || link.Subject == "" {
		return domain.ErrOIDCWrongAudience
	}
	acc, ok := m.accountsByID[link.AccountID]
	if !ok {
		return domain.ErrAccountNotFound
	}
	if err := accountUsable(acc); err != nil {
		return err
	}
	key := subjectKey(link.Provider, link.Subject)
	if owner, ok := m.bySubject[key]; ok && owner != link.AccountID {
		return domain.ErrLinkCrossAccount
	}
	if m.links[link.AccountID] == nil {
		m.links[link.AccountID] = map[string]domain.ProviderLink{}
	}
	if existing, ok := m.links[link.AccountID][link.Provider]; ok {
		if existing.Subject != link.Subject {
			delete(m.bySubject, subjectKey(link.Provider, existing.Subject))
		}
	}
	m.links[link.AccountID][link.Provider] = link
	m.bySubject[key] = link.AccountID
	return nil
}

// UnlinkProvider removes one binding, refusing the last login method.
func (m *MemStore) UnlinkProvider(_ context.Context, accountID, provider string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !domain.ValidProvider(provider) {
		return domain.ErrOIDCUnknownIssuer
	}
	acc, ok := m.accountsByID[accountID]
	if !ok {
		return domain.ErrAccountNotFound
	}
	if err := accountUsable(acc); err != nil {
		return err
	}
	set := m.links[accountID]
	existing, ok := set[provider]
	if !ok {
		return domain.ErrProviderNotLinked
	}
	addresses := 0
	for _, acc := range m.accounts {
		if acc.ID == accountID {
			addresses++
		}
	}
	if len(set)+addresses <= 1 {
		return domain.ErrLastLoginMethod
	}
	delete(set, provider)
	delete(m.bySubject, subjectKey(provider, existing.Subject))
	return nil
}

// ListProviders returns the provider bindings of one account.
func (m *MemStore) ListProviders(_ context.Context, accountID string) ([]domain.ProviderLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := m.links[accountID]
	out := make([]domain.ProviderLink, 0, len(set))
	for _, l := range set {
		out = append(out, l)
	}
	return out, nil
}

// FindProviderOwner resolves the account owning a provider subject.
func (m *MemStore) FindProviderOwner(_ context.Context, provider, subject string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	owner, ok := m.bySubject[subjectKey(provider, subject)]
	return owner, ok, nil
}

// ResolveProviderAccount returns the owner of link's subject or creates
// candidate bound to it, under one lock (P13-T05).
func (m *MemStore) ResolveProviderAccount(_ context.Context, link domain.ProviderLink, candidate domain.Account) (domain.Account, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.resolveProviderAccountLocked(link, candidate, domain.RecoveryAddress{})
}

func (m *MemStore) ResolveGoogleAccount(_ context.Context, link domain.ProviderLink, candidate domain.Account, recovery domain.RecoveryAddress) (domain.Account, bool, error) {
	if link.Provider != "google" || link.Issuer != domain.IssuerGoogle {
		return domain.Account{}, false, domain.ErrOIDCUnknownIssuer
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.resolveProviderAccountLocked(link, candidate, recovery)
}

func (m *MemStore) resolveProviderAccountLocked(link domain.ProviderLink, candidate domain.Account, recovery domain.RecoveryAddress) (domain.Account, bool, error) {
	if !domain.ValidProvider(link.Provider) || link.Issuer == "" || link.Subject == "" || link.AccountID != candidate.ID {
		return domain.Account{}, false, domain.ErrOIDCWrongAudience
	}
	key := subjectKey(link.Provider, link.Subject)
	if owner, ok := m.bySubject[key]; ok {
		if m.links[owner][link.Provider].Issuer != link.Issuer {
			return domain.Account{}, false, domain.ErrOIDCUnknownIssuer
		}
		acc, ok := m.accountsByID[owner]
		if !ok {
			return domain.Account{}, false, domain.ErrAccountNotFound
		}
		return acc, false, nil
	}
	if _, taken := m.accountsByID[candidate.ID]; taken {
		return domain.Account{}, false, domain.ErrKeyCollision
	}
	if recovery.Hash != "" {
		if _, bound := m.accounts[recovery.Hash]; bound {
			return domain.Account{}, false, domain.ErrProviderEmailInUse
		}
		m.bindRecoveryAddressLocked(candidate, recovery)
	}
	m.accountsByID[candidate.ID] = candidate
	m.links[candidate.ID] = map[string]domain.ProviderLink{link.Provider: link}
	m.bySubject[key] = candidate.ID
	return candidate, true, nil
}

// CountAddresses counts email bindings of one account.
func (m *MemStore) CountAddresses(_ context.Context, accountID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, acc := range m.accounts {
		if acc.ID == accountID {
			n++
		}
	}
	return n, nil
}

// TryConsumeNonce reserves a login nonce exactly once across callers.
func (m *MemStore) TryConsumeNonce(_ context.Context, nonce string, _ int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if nonce == "" {
		return false, nil
	}
	if m.nonces[nonce] {
		return false, nil
	}
	m.nonces[nonce] = true
	return true, nil
}

// GetAccount resolves an account by ID, including suspended/deleted rows.
func (m *MemStore) GetAccount(_ context.Context, accountID string) (domain.Account, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	acc, ok := m.accountsByID[accountID]
	return acc, ok, nil
}

func (m *MemStore) setStatusLocked(accountID, status string) error {
	acc, ok := m.accountsByID[accountID]
	if !ok {
		return domain.ErrAccountNotFound
	}
	acc.Status = status
	m.accountsByID[accountID] = acc
	for hash, a := range m.accounts {
		if a.ID == accountID {
			a.Status = status
			m.accounts[hash] = a
		}
	}
	return nil
}

func (m *MemStore) revokeAccountLocked(accountID string, nowUnix int64) {
	for _, fam := range m.families {
		if fam.AccountID == accountID {
			fam.RevokedAt = nowUnix
		}
	}
}

// SuspendAccount marks the account suspended and revokes every session
// family immediately. New and rotated sessions fail closed afterwards.
func (m *MemStore) SuspendAccount(_ context.Context, accountID string, nowUnix int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.setStatusLocked(accountID, domain.StatusSuspended); err != nil {
		return err
	}
	m.revokeAccountLocked(accountID, nowUnix)
	return nil
}

// ReactivateAccount returns a suspended account to active. Revoked
// sessions stay revoked; the owner logs in again for fresh families.
func (m *MemStore) ReactivateAccount(_ context.Context, accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	acc, ok := m.accountsByID[accountID]
	if !ok {
		return domain.ErrAccountNotFound
	}
	if acc.Status == domain.StatusDeleted {
		return domain.ErrAccountDeleted
	}
	return m.setStatusLocked(accountID, domain.StatusActive)
}

// DeleteAccount marks the account deleted, revokes every session family,
// captures contributor bindings into durable erasure intents BEFORE
// dropping them, and drops address and provider bindings — all under
// one lock, so revocation and intent are atomic. The account row stays
// as an audit record; a later signup with the same address mints a new
// account without reputation carryover. It returns the captured
// contributor IDs for scope cleanup.
func (m *MemStore) DeleteAccount(_ context.Context, accountID string, nowUnix int64) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.setStatusLocked(accountID, domain.StatusDeleted); err != nil {
		return nil, err
	}
	m.revokeAccountLocked(accountID, nowUnix)
	acc := m.accountsByID[accountID]
	acc.DisplayName = ""
	m.accountsByID[accountID] = acc
	delete(m.recoveryHints, accountID)
	if _, ok := m.erasureRequests[accountID]; !ok {
		m.erasureRequests[accountID] = nowUnix
	}
	var contributors []string
	if set, ok := m.bindings[accountID]; ok {
		for contributor := range set {
			contributors = append(contributors, contributor)
			delete(m.byContributor, contributor)
			m.audit[accountID] = append(m.audit[accountID], domain.BindingAudit{
				ID: "erasure-" + accountID + "-" + contributor, AccountID: accountID,
				ContributorID: contributor, Action: domain.BindingActionUnbind, OccurredAt: nowUnix,
			})
			m.intents[erasureIntentKey{accountID: accountID, contributorID: contributor}] = nowUnix
		}
		delete(m.bindings, accountID)
	}
	sort.Strings(contributors)
	for hash, a := range m.accounts {
		if a.ID == accountID {
			delete(m.accounts, hash)
		}
	}
	delete(m.accountIDs, accountID)
	if set, ok := m.links[accountID]; ok {
		for provider, l := range set {
			delete(m.bySubject, subjectKey(provider, l.Subject))
		}
		delete(m.links, accountID)
	}
	// SEC04-C: key verifiers never survive the owner.
	if cred, ok := m.keyCreds[accountID]; ok {
		delete(m.keyByUsername, cred.UsernameHash)
		delete(m.keyByLookup, cred.KeyLookup)
		delete(m.keyCreds, accountID)
	}
	// P13-T05: sealed provider grants move to the revocation queue.
	for _, g := range m.grants[accountID] {
		m.queueRevocationLocked(g, nowUnix)
	}
	delete(m.grants, accountID)
	return contributors, nil
}

func (m *MemStore) queueRevocationLocked(g domain.ProviderGrant, nowUnix int64) {
	if _, ok := m.revocations[g.ID]; ok {
		return
	}
	m.revocations[g.ID] = &memRevocation{
		rev:         domain.GrantRevocation{ID: g.ID, Provider: g.Provider, Sealed: append([]byte(nil), g.Sealed...), RequestedAt: nowUnix},
		nextAttempt: nowUnix,
	}
}

// SaveProviderGrant stores one sealed grant, replacing the account's
// previous grant for the subject; a grant for a deleted account is
// queued for revocation instead (P13-T05).
func (m *MemStore) SaveProviderGrant(_ context.Context, g domain.ProviderGrant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if g.ID == "" || g.Provider != "apple" || g.Subject == "" || len(g.Sealed) == 0 {
		return domain.ErrProviderProofMalformed
	}
	acc, ok := m.accountsByID[g.AccountID]
	if !ok {
		return domain.ErrAccountNotFound
	}
	if acc.Status == domain.StatusDeleted {
		m.queueRevocationLocked(g, g.CapturedAt)
		return nil
	}
	if m.grants[g.AccountID] == nil {
		m.grants[g.AccountID] = map[string]domain.ProviderGrant{}
	}
	g.Sealed = append([]byte(nil), g.Sealed...)
	m.grants[g.AccountID][subjectKey(g.Provider, g.Subject)] = g
	return nil
}

// ClaimGrantRevocation leases the oldest due revocation.
func (m *MemStore) ClaimGrantRevocation(_ context.Context, nonce string, nowUnix int64) (domain.GrantRevocation, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best *memRevocation
	for _, r := range m.revocations {
		if r.nextAttempt > nowUnix || r.leaseUntil > nowUnix {
			continue
		}
		if best == nil || r.nextAttempt < best.nextAttempt || (r.nextAttempt == best.nextAttempt && r.rev.ID < best.rev.ID) {
			best = r
		}
	}
	if best == nil {
		return domain.GrantRevocation{}, false, nil
	}
	best.rev.LeaseNonce = nonce
	best.leaseUntil = nowUnix + domain.GrantRevocationLeaseSeconds
	out := best.rev
	out.Sealed = append([]byte(nil), best.rev.Sealed...)
	return out, true, nil
}

// FinishGrantRevocation settles a leased revocation; a stale lease is a
// no-op.
func (m *MemStore) FinishGrantRevocation(_ context.Context, rev domain.GrantRevocation, outcome GrantOutcome, nowUnix int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.revocations[rev.ID]
	if !ok || r.rev.LeaseNonce != rev.LeaseNonce || rev.LeaseNonce == "" {
		return nil
	}
	if outcome == GrantRetry {
		r.rev.Attempts++
		r.nextAttempt = nowUnix + domain.GrantRevocationBackoff(r.rev.Attempts)
		r.rev.LeaseNonce, r.leaseUntil = "", 0
		return nil
	}
	delete(m.revocations, rev.ID)
	return nil
}

// ListErasureIntents returns the durable contributor intents of one
// account for enqueue replay after a crash between revocation and
// scope cleanup (SEC04-B/D).
func (m *MemStore) ListErasureIntents(_ context.Context, accountID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for k := range m.intents {
		if k.accountID == accountID {
			out = append(out, k.contributorID)
		}
	}
	sort.Strings(out)
	return out, nil
}

// BindContributor records a verified contributor binding, refusing
// stolen-ID binds. Same-account relinks converge idempotently; every
// accepted bind appends an audit row.
func (m *MemStore) BindContributor(_ context.Context, binding domain.ContributorBinding, auditID string) (domain.ContributorBinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if binding.AccountID == "" || binding.ContributorID == "" || binding.KeyFingerprint == "" {
		return domain.ContributorBinding{}, domain.ErrBindingInvalid
	}
	acc, ok := m.accountsByID[binding.AccountID]
	if !ok {
		return domain.ContributorBinding{}, domain.ErrAccountNotFound
	}
	if err := accountUsable(acc); err != nil {
		return domain.ContributorBinding{}, err
	}
	if owner, ok := m.byContributor[binding.ContributorID]; ok && owner != binding.AccountID {
		return domain.ContributorBinding{}, domain.ErrBindingCrossAccount
	}
	if m.bindings[binding.AccountID] == nil {
		m.bindings[binding.AccountID] = map[string]domain.ContributorBinding{}
	}
	occurredAt := binding.BoundAt
	if prior, ok := m.bindings[binding.AccountID][binding.ContributorID]; ok && prior.KeyFingerprint == binding.KeyFingerprint {
		binding.BoundAt = prior.BoundAt
	}
	m.bindings[binding.AccountID][binding.ContributorID] = binding
	m.byContributor[binding.ContributorID] = binding.AccountID
	m.audit[binding.AccountID] = append(m.audit[binding.AccountID], domain.BindingAudit{
		ID:            auditID,
		AccountID:     binding.AccountID,
		ContributorID: binding.ContributorID,
		Action:        domain.BindingActionBind,
		OccurredAt:    occurredAt,
	})
	return binding, nil
}

// UnbindContributor removes one binding, auditing the removal.
// Unknown bindings refuse without touching the ledger.
func (m *MemStore) UnbindContributor(_ context.Context, accountID, contributorID, auditID string, nowUnix int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if accountID == "" || contributorID == "" {
		return domain.ErrBindingInvalid
	}
	acc, ok := m.accountsByID[accountID]
	if !ok {
		return domain.ErrAccountNotFound
	}
	if err := accountUsable(acc); err != nil {
		return err
	}
	set := m.bindings[accountID]
	if _, ok := set[contributorID]; !ok {
		return domain.ErrBindingNotFound
	}
	delete(set, contributorID)
	delete(m.byContributor, contributorID)
	m.audit[accountID] = append(m.audit[accountID], domain.BindingAudit{
		ID:            auditID,
		AccountID:     accountID,
		ContributorID: contributorID,
		Action:        domain.BindingActionUnbind,
		OccurredAt:    nowUnix,
	})
	return nil
}

// ListBindings returns the contributor bindings of one account.
func (m *MemStore) ListBindings(_ context.Context, accountID string) ([]domain.ContributorBinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := m.bindings[accountID]
	out := make([]domain.ContributorBinding, 0, len(set))
	for _, b := range set {
		out = append(out, b)
	}
	return out, nil
}

// FindBindingOwner resolves the account owning a contributor binding.
func (m *MemStore) FindBindingOwner(_ context.Context, contributorID string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	owner, ok := m.byContributor[contributorID]
	return owner, ok, nil
}

// ListBindingAudit returns the recovery audit trail of one account.
func (m *MemStore) ListBindingAudit(_ context.Context, accountID string) ([]domain.BindingAudit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.BindingAudit(nil), m.audit[accountID]...), nil
}

// CreateKeyAccount stores the account and its key credential under one
// lock. Username races refuse with ErrUsernameTaken, key races with
// ErrKeyCollision so the caller mints a fresh key and retries.
func (m *MemStore) CreateKeyAccount(ctx context.Context, acc domain.Account, cred domain.KeyCredential) error {
	return m.TryCreateKeyAccount(ctx, acc, cred, cred.CreatedAt)
}

// FindKeyCredentialByUsername returns the credential for a username hash,
// or false when no account uses it.
func (m *MemStore) FindKeyCredentialByUsername(_ context.Context, usernameHash string) (domain.KeyCredential, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.keyByUsername[usernameHash]
	if !ok {
		return domain.KeyCredential{}, false, nil
	}
	return m.keyCreds[id], true, nil
}

// FindKeyCredentialByLookup returns the credential for a key lookup, or
// false when no account holds it.
func (m *MemStore) FindKeyCredentialByLookup(_ context.Context, lookup string) (domain.KeyCredential, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.keyByLookup[lookup]
	if !ok {
		return domain.KeyCredential{}, false, nil
	}
	return m.keyCreds[id], true, nil
}
