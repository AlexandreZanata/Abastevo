package domain

// Frozen OTP policy (P13-T01, B-BR-A02). Six digits over a 10-minute TTL with
// five attempts: guessing odds stay 5/10^6 per code while legitimate typos
// survive; resend cooldown plus the hourly issuance cap bound mail cost and
// SMS-style bombing. A wrong guess costs an attempt on every live code of the
// address, so several open codes do not add up to more guesses per code.
// Values change only with a new threat analysis, never to make a failing test
// pass.
const (
	CodeDigits                = 6
	CodeTTLSeconds            = 600
	CodeMaxAttempts           = 5
	ResendCooldownSeconds     = 60
	MaxCodesPerAddressPerHour = 5
	// MaxFailedCodeChecks bounds the wrong guesses against one address in
	// CodeGuessWindowSeconds, whatever number of codes was requested. One
	// guess against three live codes counts three. An account has one
	// recovery address, so this is also the bound per account. Thirty is six
	// codes full of typing mistakes for the owner and about 0.014 % per day
	// for somebody who guesses without pause. The window is the longest a
	// stranger can keep the owner out of email recovery after the last guess;
	// the account key, provider sign-in and open sessions are not affected.
	MaxFailedCodeChecks    = 30
	CodeGuessWindowSeconds = 6 * 3600
)

// Frozen session policy (P13-T01, B-BR-A04). Short-lived access with rotating
// refresh families and a 30-day absolute ceiling; refresh reuse revokes the
// whole family (P13-T02). Suspension, deletion, device loss and provider
// change invalidate the appropriate scope immediately (P13-T04).
const (
	SessionAccessTTLSeconds     = 900
	RefreshAbsoluteLifetimeDays = 30
)

// Frozen admission policy (SEC01-C, B-BR-A01/A02/A04/A05). Aggregate and
// per-account ceilings bound durable and in-memory growth while keeping
// free registration and social participation free. Values change only
// with a new threat analysis, never to make a failing test pass.
const (
	// MaxAggregateCodesPerHour is the default rolling-hour mail cap.
	// Deployments can match a provider quota in the allowed range while
	// retaining the fixed per-address cap against targeted floods.
	MaxAggregateCodesPerHour           = 200
	MinAggregateCodesPerHour           = 20
	MaxConfiguredAggregateCodesPerHour = 2000
	// MaxKeyAccountsPerHour is the default rolling-hour cap of anonymous
	// key-account creations for the whole country, and deployments can choose
	// another one in the allowed range. The per-client allowance below stops
	// one attacker; this ceiling bounds what many networks do together, about
	// 24,000 small rows a day. It stays far above a campaign, because at the
	// ceiling nobody can sign up with an email or a username.
	MaxKeyAccountsPerHour           = 1000
	MinKeyAccountsPerHour           = 100
	MaxConfiguredKeyAccountsPerHour = 10000
	// MaxKeyAccountsPerClientPerHour caps account-creating requests
	// (legacy username and email sign-up) from one client per clock hour:
	// one IPv4 address or one IPv6 /64, with four times as much for a whole
	// IPv6 /48 (identity domain, WideClientFactor). Spent before any
	// creation work, so a refusal never touches MaxKeyAccountsPerHour.
	// Five covers a household or a carrier NAT address at launch volume.
	// The client window is a clock hour and the shared budgets roll, so
	// around a full hour one client counts twice in them. Draining the
	// default 1,000 creations takes at least 100 IPv4 addresses or 25 IPv6
	// /48 networks.
	MaxKeyAccountsPerClientPerHour = 5
	// MaxCodesPerClientPerHour caps email code requests from one client in
	// the same way, spent before the per-address and aggregate mail
	// budgets. Ten covers one user's full per-address resend budget plus a
	// recovery. Draining the default 200 codes takes at least ten IPv4
	// addresses or three IPv6 /48 networks.
	MaxCodesPerClientPerHour = 10
	// MaxRecoveriesPerClientPerHour caps key recovery requests from one
	// client in the same way, spent before the code is checked. Twenty
	// covers several people with typing mistakes behind one address, while
	// guessing for many addresses at once needs many networks.
	MaxRecoveriesPerClientPerHour = 20
	// MaxLiveSessionsPerAccount caps live (non-revoked,
	// non-absolutely-expired) session families per account.
	MaxLiveSessionsPerAccount = 10
	// CodePurgeGraceSeconds retains expired/consumed code verifiers
	// briefly for audit, then PurgeExpiredCodes removes them.
	// Inventory: purged <=24h after expiry (FREE_ACCOUNT_ACCESS).
	CodePurgeGraceSeconds = 24 * 3600
	// SessionPurgeGraceSeconds retains absolutely-expired families
	// briefly, then the daily PurgeExpiredFamilies removes them.
	SessionPurgeGraceSeconds = 7 * 24 * 3600
	// NoncePurgeGraceSeconds retains consumed sign-in nonces. The verifier
	// sets no upper limit on a token's expiry, so a nonce must outlive by
	// far the tokens that the providers issue.
	NoncePurgeGraceSeconds = 7 * 24 * 3600
)

// Frozen OIDC verification bounds (P13-T01, B-BR-A03). Only the two listed
// issuers, exact audience match, mandatory nonce and a 120s skew allowance;
// JWKS responses cache for one hour. Provider outage or key rotation yields
// an explicit refusal, never a weaker fallback proof.
const (
	OIDCClockSkewSeconds = 120
	JWKSCacheTTLSeconds  = 3600
)

// Allowed OIDC issuers. Apple relay addresses are accepted as subjects;
// accounts never merge on equal email strings without linking proof.
const (
	IssuerGoogle = "https://accounts.google.com"
	IssuerApple  = "https://appleid.apple.com"
)

// CodeExpired reports whether a code issued at issuedUnix is past its TTL at
// nowUnix. The TTL boundary itself is still live; one second more is not.
func CodeExpired(issuedUnix, nowUnix int64) bool {
	return nowUnix-issuedUnix > CodeTTLSeconds
}

// AttemptAllowed reports whether another guess fits inside the attempt bound.
func AttemptAllowed(attemptsUsed int) bool {
	return attemptsUsed < CodeMaxAttempts
}

// CodeGuessBudgetSpent reports whether an address used up its wrong guesses.
func CodeGuessBudgetSpent(failedChecks int) bool {
	return failedChecks >= MaxFailedCodeChecks
}

// ResendAllowed reports whether the cooldown since lastIssuedUnix has passed.
func ResendAllowed(lastIssuedUnix, nowUnix int64) bool {
	return nowUnix-lastIssuedUnix >= ResendCooldownSeconds
}

// RefreshExpired reports whether a refresh family issued at issuedUnix is
// past its absolute lifetime at nowUnix. The boundary itself stays live.
func RefreshExpired(issuedUnix, nowUnix int64) bool {
	return nowUnix-issuedUnix > int64(RefreshAbsoluteLifetimeDays)*24*3600
}
