package domain

import (
	"context"
	"errors"
)

// Stable account verdict codes shared by fixtures, handlers and audit
// (P13-T01). Unknown addresses and wrong codes share "code-unknown" so
// responses never reveal registration.
const (
	VerdictOK = "ok"
)

var (
	ErrCodeExpired                 = errors.New("account: code expired")
	ErrCodeConsumed                = errors.New("account: code already consumed")
	ErrCodeAttemptsExhausted       = errors.New("account: code attempts exhausted")
	ErrCodeResendCooldown          = errors.New("account: resend cooldown active")
	ErrCodeUnknown                 = errors.New("account: unknown code or address")
	ErrOIDCUnknownIssuer           = errors.New("account: unknown OIDC issuer")
	ErrOIDCWrongAudience           = errors.New("account: OIDC audience mismatch")
	ErrOIDCExpired                 = errors.New("account: OIDC token expired")
	ErrOIDCNonceReused             = errors.New("account: OIDC nonce already consumed")
	ErrOIDCNonceMismatch           = errors.New("account: OIDC nonce mismatch")
	ErrOIDCUnavailable             = errors.New("account: provider unavailable")
	ErrLinkCrossAccount            = errors.New("account: proof belongs to another account")
	ErrLinkEmailOnly               = errors.New("account: email match is not linking proof")
	ErrLastLoginMethod             = errors.New("account: last login method cannot be removed")
	ErrProviderNotLinked           = errors.New("account: provider not linked")
	ErrAccountNotFound             = errors.New("account: unknown account")
	ErrAccountSuspended            = errors.New("account: account suspended")
	ErrAccountDeleted              = errors.New("account: account deleted")
	ErrEnterpriseLastOwner         = errors.New("account: enterprise last owner protected")
	ErrEnterprisePolicyUnavailable = errors.New("account: enterprise access policy unavailable")
	ErrBindingCrossAccount         = errors.New("account: contributor bound to another account")
	ErrBindingNotFound             = errors.New("account: contributor binding not found")
	ErrBindingInvalid              = errors.New("account: invalid binding request")
	ErrKeyUnavailable              = errors.New("account: key verifier unavailable")
	ErrKeyProofDenied              = errors.New("account: key proof denied")
	ErrUsernameTaken               = errors.New("account: username already taken")
	ErrUsernameInvalid             = errors.New("account: invalid username")
	ErrKeyInvalid                  = errors.New("account: unknown key or account")
	ErrKeyCollision                = errors.New("account: key collision, retry")
	ErrAddressLinked               = errors.New("account: address already linked")
	ErrAddressBusy                 = errors.New("account: address busy with other requests")
	ErrSessionReuse                = errors.New("account: refresh token reused")
	ErrSessionInvalid              = errors.New("account: invalid refresh credential")
	ErrSessionRevoked              = errors.New("account: session family revoked")
	ErrSessionExpired              = errors.New("account: session expired")
	ErrAggregateExhausted          = errors.New("account: aggregate admission exhausted")
	ErrSessionBudgetExhausted      = errors.New("account: session budget exhausted")
	ErrErasureWiringMissing        = errors.New("account: erasure wiring missing")
	ErrRevendasRenewal             = errors.New("account: cancel Revendas renewal before deletion")
	ErrMarketRenewal               = errors.New("account: close Mercado Pro checkout or renewal before deletion")
	ErrPautaRenewal                = errors.New("account: cancel Pauta renewal before deletion")
	ErrBillingExitWiringMissing    = errors.New("account: billing exit wiring missing")
	ErrProviderLoginUnavailable    = errors.New("account: provider sign-in unavailable")
	ErrProviderProofMalformed      = errors.New("account: malformed provider proof")
	ErrSessionPurposeInvalid       = errors.New("account: unknown session purpose")
)

// Clock is the only time source portable logic may use; tests inject a fake.
type Clock interface {
	NowUnix() int64
}

// CodeHasher stores email codes as salted hashes, never plaintext. Compare
// must run in constant time over the hash bytes.
type CodeHasher interface {
	// NewSalt returns 16 random bytes encoded for storage.
	NewSalt() (string, error)
	// Hash derives the stored verifier for salt+code.
	Hash(salt, code string) string
	// Equal compares a stored verifier against a candidate code.
	Equal(storedHash, salt, code string) bool
}

// MailSender delivers access codes. Failures are redacted upstream; the
// sender never logs addresses or codes.
type MailSender interface {
	SendCode(ctx context.Context, address, code string) error
}

// ProviderSubject is the verified identity a provider token binds: issuer
// plus subject. Email claims never resolve or merge accounts.
type ProviderSubject struct {
	Issuer        string
	Subject       string
	Email         string
	EmailVerified bool
	HostedDomain  string
}

// ProviderVerifier checks issuer, audience, signature/JWKS, expiry, nonce
// and replay for one raw token. Unlisted issuers, audience mismatch,
// expiry past skew, consumed nonces and provider outage all fail closed.
type ProviderVerifier interface {
	Verify(ctx context.Context, provider, rawToken, audience, nonce string) (ProviderSubject, error)
}

// KeyProver checks a contributor device-key proof for the binding
// ceremony (P13-T04B/C, B-BR-A04). The production proof is
// "<fingerprint>.<expiry-unix>.<base64url-signature>" where the
// signature covers "anpfuel-bind.v1\n<accountID>\n<contributorID>\n
// <expiry>": binding the ceremony account keeps a proof minted for one
// account from authorizing another, on top of the stolen-ID ownership
// refusal. Success returns the proven fingerprint. Unknown keys,
// contributor mismatch, revoked keys, expired windows and malformed
// proofs fail closed with ErrKeyProofDenied (uniform, no oracle).
type KeyProver interface {
	VerifyKeyProof(ctx context.Context, accountID, contributorID, proof string) (string, error)
}

// VerdictCode maps a domain error to the stable fixture/audit code so
// nothing fails without an explainable reason.
func VerdictCode(err error) string {
	switch {
	case errors.Is(err, ErrProviderEmailInUse):
		return "provider-email-in-use"
	case errors.Is(err, ErrMailDelivery):
		return "mail-delivery-unavailable"
	case err == nil:
		return VerdictOK
	case errors.Is(err, ErrCodeExpired):
		return "code-expired"
	case errors.Is(err, ErrCodeConsumed):
		return "code-consumed"
	case errors.Is(err, ErrCodeAttemptsExhausted):
		return "code-attempts-exhausted"
	case errors.Is(err, ErrCodeResendCooldown):
		return "code-resend-cooldown"
	case errors.Is(err, ErrCodeUnknown):
		return "code-unknown"
	case errors.Is(err, ErrOIDCUnknownIssuer):
		return "oidc-unknown-issuer"
	case errors.Is(err, ErrOIDCWrongAudience):
		return "oidc-wrong-audience"
	case errors.Is(err, ErrOIDCExpired):
		return "oidc-expired"
	case errors.Is(err, ErrOIDCNonceReused):
		return "oidc-nonce-reused"
	case errors.Is(err, ErrOIDCNonceMismatch):
		return "oidc-nonce-mismatch"
	case errors.Is(err, ErrOIDCUnavailable):
		return "oidc-unavailable"
	case errors.Is(err, ErrLinkCrossAccount):
		return "link-cross-account-refused"
	case errors.Is(err, ErrLinkEmailOnly):
		return "link-email-only-refused"
	case errors.Is(err, ErrLastLoginMethod):
		return "link-last-method-refused"
	case errors.Is(err, ErrProviderNotLinked):
		return "link-provider-not-linked"
	case errors.Is(err, ErrAccountNotFound):
		return "account-unknown"
	case errors.Is(err, ErrAccountSuspended):
		return "account-suspended"
	case errors.Is(err, ErrAccountDeleted):
		return "account-deleted"
	case errors.Is(err, ErrEnterpriseLastOwner):
		return "enterprise-last-owner"
	case errors.Is(err, ErrEnterprisePolicyUnavailable):
		return "enterprise-policy-unavailable"
	case errors.Is(err, ErrBindingCrossAccount):
		return "binding-cross-account-refused"
	case errors.Is(err, ErrBindingNotFound):
		return "binding-not-found"
	case errors.Is(err, ErrBindingInvalid):
		return "binding-invalid"
	case errors.Is(err, ErrKeyUnavailable):
		return "key-unavailable"
	case errors.Is(err, ErrKeyProofDenied):
		return "key-proof-denied"
	case errors.Is(err, ErrUsernameTaken):
		return "username-taken"
	case errors.Is(err, ErrUsernameInvalid):
		return "username-invalid"
	case errors.Is(err, ErrKeyInvalid):
		return "key-invalid"
	case errors.Is(err, ErrKeyCollision):
		return "key-collision"
	case errors.Is(err, ErrAddressBusy):
		return "address-busy"
	case errors.Is(err, ErrAddressLinked):
		return "address-linked"
	case errors.Is(err, ErrNameInvalid):
		return "name-invalid"
	case errors.Is(err, ErrEmailInvalid):
		return "email-invalid"
	case errors.Is(err, ErrRecoveryNoAccount):
		return "recovery-no-account"
	case errors.Is(err, ErrReauthenticationRequired):
		return "reauthentication-required"
	case errors.Is(err, ErrEmailLoginRetired):
		return "email-login-retired"
	case errors.Is(err, ErrSessionReuse):
		return "session-reuse-revoked"
	case errors.Is(err, ErrSessionInvalid):
		return "session-invalid"
	case errors.Is(err, ErrSessionRevoked):
		return "session-revoked"
	case errors.Is(err, ErrSessionExpired):
		return "session-expired"
	case errors.Is(err, ErrAggregateExhausted):
		return "admission-exhausted"
	case errors.Is(err, ErrSessionBudgetExhausted):
		return "session-budget-exhausted"
	case errors.Is(err, ErrErasureWiringMissing):
		return "erasure-wiring-missing"
	case errors.Is(err, ErrBillingExitWiringMissing):
		return "billing-exit-wiring-missing"
	case errors.Is(err, ErrProviderLoginUnavailable):
		return "provider-unavailable"
	case errors.Is(err, ErrProviderProofMalformed):
		return "provider-proof-malformed"
	case errors.Is(err, ErrSessionPurposeInvalid):
		return "session-purpose-invalid"
	default:
		return "invalid-value"
	}
}
