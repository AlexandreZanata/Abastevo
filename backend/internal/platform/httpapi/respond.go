package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Pagination bounds (API_PLAN): default 20, maximum 100.
const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// Detail is one machine-readable error field.
type Detail struct {
	Field string `json:"field"`
	Code  string `json:"code"`
	// Count is an optional exact decimal category count from a source-owned error.
	Count string `json:"count,omitempty"`
	// Instant is an optional exact RFC 3339 UTC instant from a source-owned
	// error (a reservation conflict window bound, EMP-FLEET-007).
	Instant string `json:"instant,omitempty"`
	// Budget is what a person confirms to pass a budget (B-BR-EMP-795).
	Budget *BudgetOverrun `json:"budget,omitempty"`
}

// BudgetOverrun is the overrun rule in force and each line that an approval
// passes. Amounts are exact centavos, and a maximum of "0" is none.
type BudgetOverrun struct {
	PolicyRevision int64               `json:"policy_revision"`
	Maximum        string              `json:"maximum_centavos"`
	Lines          []BudgetOverrunLine `json:"lines"`
}

type BudgetOverrunLine struct {
	LineID      string `json:"line_id"`
	PeriodStart string `json:"period_start"`
	PeriodEnd   string `json:"period_end"`
	Dimension   string `json:"dimension"`
	TargetID    string `json:"target_id"`
	Category    string `json:"category"`
	Limit       string `json:"limit_centavos"`
	Over        string `json:"over_centavos"`
}

// Match the existing JSON member order even on the busiest refusal paths.
type errorBody struct {
	Code    string   `json:"code"`
	Details []Detail `json:"details"`
	Message string   `json:"message"`
	TraceID string   `json:"trace_id"`
}

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

// WriteError renders the ApiError envelope with a safe display message.
// Coordinates, raw input, SQL and keys never belong in code/message/details;
// callers pass machine codes plus a static safe message.
func WriteError(w http.ResponseWriter, r *http.Request, status int, code, message string, details []Detail) {
	if details == nil {
		details = []Detail{}
	}
	body, _ := json.Marshal(errorEnvelope{Error: errorBody{
		Code: code, Details: details, Message: message, TraceID: r.Header.Get("X-Request-ID"),
	}})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// ParseLimit validates the limit query value with the plan default.
func ParseLimit(raw string) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return DefaultLimit, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 || n > MaxLimit {
		return 0, fmt.Errorf("limit must be 1..%d", MaxLimit)
	}
	return n, nil
}

// ParseCursor opens an optional cursor token against the current filters.
func ParseCursor(secret []byte, raw, filterHash string, now time.Time) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	return Open(secret, strings.TrimSpace(raw), filterHash, now)
}

// ETag returns the quoted entity tag for a response body.
func ETag(body []byte) string {
	sum := sha256.Sum256(body)
	var tag [len(`W/""`) + sha256.Size*2]byte
	copy(tag[:], `W/"`)
	hex.Encode(tag[3:len(tag)-1], sum[:])
	tag[len(tag)-1] = '"'
	return string(tag[:])
}

// IfNoneMatch reports whether the client already holds etag. The comparison
// is weak (RFC 9110, 13.1.2): an edge that compresses a body also weakens its
// tag.
func IfNoneMatch(r *http.Request, etag string) bool {
	etag = strings.TrimPrefix(etag, "W/")
	for tag := range strings.SplitSeq(r.Header.Get("If-None-Match"), ",") {
		tag = strings.TrimSpace(tag)
		if tag == "*" || strings.TrimPrefix(tag, "W/") == etag {
			return true
		}
	}
	return false
}

// WriteJSON renders a body with ETag handling: matching If-None-Match
// short-circuits to 304 without a body. cacheControl is explicit per route.
func WriteJSON(w http.ResponseWriter, r *http.Request, status int, cacheControl string, body []byte) {
	WriteJSONWithETag(w, r, status, cacheControl, body, ETag(body))
}

// WriteJSONWithETag renders body but keys conditional handling off etag,
// which must summarize the stable content. Use it when the envelope carries
// volatile fields (timestamps, minted page cursors) that must not defeat
// shared caching: identical stable content revalidates to 304 even though
// the wire bytes differ.
func WriteJSONWithETag(w http.ResponseWriter, r *http.Request, status int, cacheControl string, body []byte, etag string) {
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", cacheControl)
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && status == http.StatusOK && strings.HasPrefix(cacheControl, "public,") && IfNoneMatch(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
