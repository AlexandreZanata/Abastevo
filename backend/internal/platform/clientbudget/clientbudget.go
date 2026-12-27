// Package clientbudget spends per-client allowances on anonymous routes. The
// client is the address chosen by the trusted-proxy resolver (SEC02-B), so a
// direct caller cannot pick another client's subject with forwarding headers.
// Only an HMAC digest of the address under the cursor secret reaches the
// identity rate windows. It covers the budget class and the UTC day, so digests
// of two classes or of two days cannot be matched.
// An IPv6 client is its /64 network, with a second budget per /48.
package clientbudget

import (
	"errors"
	"net/http"
	"net/netip"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	identitypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	identityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/http"
	identity "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
)

// Account budget classes. Changing a class name starts every client with a
// fresh window, so names change only with a reviewed policy version.
const (
	AccountCreationClass = "account-create.v1"
	AccountCodeClass     = "account-code.v1"
	AccountRecoveryClass = "account-recovery.v1"
)

var classPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,40}\.v[0-9]+$`)

var errPolicy = errors.New("clientbudget: invalid budget policy")

// Budget is one per-client allowance: at most limit requests per client in
// each fixed window. The identity limiter's capped upsert keeps parallel
// requests from one client within the limit.
type Budget struct {
	limiter  *identitypg.AddressLimiter
	resolver identityhttp.Resolver
	key      []byte
	class    string
	now      func() time.Time
}

// New builds one budget class. key is the deployment cursor secret (at least
// 32 bytes) and trusted the validated ANPFUEL_TRUSTED_PROXIES allowlist.
func New(pool *pgxpool.Pool, key []byte, trusted []netip.Prefix, class string, limit int32, window time.Duration) (*Budget, error) {
	if pool == nil || len(key) < 32 || !classPattern.MatchString(class) || limit <= 0 || window <= 0 {
		return nil, errPolicy
	}
	policy := identity.QuotaPolicy{Version: 1, Ops: map[string]identity.OperationQuota{
		identity.OperationRegister: {Limit: limit, Window: window},
	}}
	return &Budget{
		limiter:  identitypg.NewAddressLimiter(pool, policy, policy.Widened()),
		resolver: identityhttp.Resolver{TrustedProxies: append([]netip.Prefix(nil), trusted...)},
		key:      append([]byte(nil), key...),
		class:    class,
		now:      time.Now,
	}, nil
}

// Account builds the account routes' allowances: account creation and email
// code requests per client per hour (account domain policy).
func Account(pool *pgxpool.Pool, key []byte, trusted []netip.Prefix) (creation, codes *Budget, err error) {
	creation, err = New(pool, key, trusted, AccountCreationClass, accountdomain.MaxKeyAccountsPerClientPerHour, time.Hour)
	if err != nil {
		return nil, nil, err
	}
	codes, err = New(pool, key, trusted, AccountCodeClass, accountdomain.MaxCodesPerClientPerHour, time.Hour)
	if err != nil {
		return nil, nil, err
	}
	return creation, codes, nil
}

// Recovery builds the allowance of email key recovery requests per client per
// hour. Recovery accepts a six-digit code, so guesses must not be cheap.
func Recovery(pool *pgxpool.Pool, key []byte, trusted []netip.Prefix) (*Budget, error) {
	return New(pool, key, trusted, AccountRecoveryClass, accountdomain.MaxRecoveriesPerClientPerHour, time.Hour)
}

// Spend consumes one unit for r's client. It returns the time until the
// client's window resets when the allowance is spent, an error when the
// client or the store cannot be resolved, and zero otherwise. The unit
// commits on its own: a request refused later still counts.
func (b *Budget) Spend(r *http.Request) (time.Duration, error) {
	client, err := b.resolver.ClientIP(r)
	if err != nil {
		return 0, err
	}
	// The windows are whole UTC hours, so a new day begins with a new window and
	// adds no allowance.
	day := b.now().UTC().Format(time.DateOnly)
	retry, err := b.limiter.Check(r.Context(), b.class+"."+day, b.key, client, identity.OperationRegister)
	if errors.Is(err, identity.ErrQuotaExceeded) {
		if retry <= 0 {
			retry = time.Second
		}
		return retry, nil
	}
	if err != nil {
		return 0, err
	}
	return 0, nil
}
