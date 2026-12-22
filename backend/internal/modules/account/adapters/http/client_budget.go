package http

import (
	"net/http"
	"strconv"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// ClientBudget spends one unit of a per-client allowance for r before any
// account work starts (domain.MaxKeyAccountsPerClientPerHour,
// domain.MaxCodesPerClientPerHour, domain.MaxRecoveriesPerClientPerHour). It
// returns a positive delay when the
// client's allowance is spent, an error when the allowance cannot be
// checked, and zero with no error when the request may proceed. The
// composition root derives the client from the trusted-proxy resolver and
// keeps only keyed digests of it.
type ClientBudget func(r *http.Request) (retryAfter time.Duration, err error)

// spend applies budget to r and answers the refusal itself. A refusal is
// 429 account.client-rate-limited with the window remainder in
// Retry-After; it depends on the client alone, so it reveals nothing about
// an address or username. A budget that cannot be checked fails closed
// with 503. A nil budget admits (tests and compositions without a pool).
func spend(w http.ResponseWriter, r *http.Request, budget ClientBudget) bool {
	if budget == nil {
		return true
	}
	retry, err := budget(r)
	if err != nil {
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "account.unavailable", "account service unavailable", nil)
		return false
	}
	if retry > 0 {
		seconds := int64((retry + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		httpapi.WriteError(w, r, http.StatusTooManyRequests, "account.client-rate-limited", "too many requests from this client, retry later", nil)
		return false
	}
	return true
}
