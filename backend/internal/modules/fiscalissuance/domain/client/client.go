// Package client owns the private Fiscal grant, request proof and metered
// scopes. Only the integration keeps the private key.
package client

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

const (
	MaxBody    = 8192
	MaxClients = 20

	// StatusAction confirms one operation (B-BR-FIS-193). Every grant may ask.
	// The answer still depends on what the grant covers.
	StatusAction = "operations/read"
	AnyScope     = "any"
)

func Limit(plan string) int64 {
	switch plan {
	case "STARTER":
		return 25000
	case "BUSINESS":
		return 150000
	case "SCALE":
		return 1000000
	}
	return 0
}

// DocumentLimit is how many documents one term of a plan includes
// (B-BR-FIS-245). It is zero for an unknown plan.
func DocumentLimit(plan string) int64 {
	switch plan {
	case "STARTER":
		return 100
	case "BUSINESS":
		return 1000
	case "SCALE":
		return 5000
	}
	return 0
}

// DocumentFits reports room for one more document. A pending one holds its
// place until the journal knows its end.
func DocumentFits(plan string, confirmed, pending int64) bool {
	limit := DocumentLimit(plan)
	return confirmed >= 0 && pending >= 0 && confirmed < limit && pending < limit-confirmed
}

func RequiredScope(path string) string {
	switch path {
	case StatusAction:
		return AnyScope
	case "overview/read", "report/read", "stock/history", "stock/read":
		return "ledger.read"
	case "entries/post", "drafts/create":
		return "ledger.write"
	case "cash/read", "cash/movements", "cash/history":
		return "cash.read"
	case "cash/terms", "cash/agenda":
		return "schedule.read"
	case "cash/schedule":
		return "schedule.write"
	case "cash/record":
		return "cash.write"
	}
	return ""
}

// Allowed reports whether a grant may call an action.
func Allowed(granted []string, action string) bool {
	scope := RequiredScope(action)
	return scope == AnyScope && len(granted) > 0 || scope != "" && slices.Contains(granted, scope)
}

// Covers reports whether a grant reads or writes the area of a write action,
// and may therefore learn that the company recorded it.
func Covers(granted []string, action string) bool {
	area, _, ok := strings.Cut(RequiredScope(action), ".")
	return ok && slices.ContainsFunc(granted, func(scope string) bool { return strings.HasPrefix(scope, area+".") })
}

func ValidGrant(scopes []string, days int) bool {
	if days < 1 || days > 90 || len(scopes) < 1 || len(scopes) > 6 {
		return false
	}
	seen := map[string]bool{}
	for _, s := range scopes {
		switch s {
		case "ledger.read", "ledger.write", "cash.read", "cash.write", "schedule.read", "schedule.write":
		default:
			return false
		}
		if seen[s] {
			return false
		}
		seen[s] = true
	}
	return true
}

func decoded(raw string, n int) ([]byte, bool) {
	enc := base64.RawURLEncoding
	if len(raw) != enc.EncodedLen(n) {
		return nil, false
	}
	b, err := enc.Strict().DecodeString(raw)
	return b, err == nil && len(b) == n && enc.EncodeToString(b) == raw
}

func DecodeKey(value string) ([]byte, bool) {
	raw, ok := strings.CutPrefix(value, "ed25519:")
	if !ok {
		return nil, false
	}
	key, ok := decoded(raw, ed25519.PublicKeySize)
	return key, ok && !bytes.Equal(key, make([]byte, ed25519.PublicKeySize)) && !bytes.Equal(key, append([]byte{1}, make([]byte, ed25519.PublicKeySize-1)...))
}

// Proof is parsed once from the single authorization header. A caller still
// needs a current client record, verified signature, time and replay checks.
type Proof struct {
	Client, Request string
	Unix            int64
	signature       []byte
}

func (Proof) String() string         { return "[private fiscal proof]" }
func (p Proof) GoString() string     { return p.String() }
func (p Proof) LogValue() slog.Value { return slog.StringValue(p.String()) }

func Parse(header string) (Proof, bool) {
	raw, ok := strings.CutPrefix(header, "Fiscal-Ed25519 ")
	if !ok || len(raw) > 192 {
		return Proof{}, false
	}
	v := strings.Split(raw, ".")
	if len(v) != 4 || !audit.ValidID(v[0]) || !audit.ValidID(v[2]) {
		return Proof{}, false
	}
	sec, err := strconv.ParseInt(v[1], 10, 64)
	sig, valid := decoded(v[3], ed25519.SignatureSize)
	if err != nil || sec <= 0 || strconv.FormatInt(sec, 10) != v[1] || !valid {
		return Proof{}, false
	}
	return Proof{Client: v[0], Request: v[2], Unix: sec, signature: sig}, true
}
func (p Proof) Current(now int64) bool {
	return now > 0 && p.Unix > 0 && p.Unix-now >= -60 && p.Unix-now <= 60
}
func (p Proof) Verify(key []byte, origin, path string, body []byte) bool {
	if len(key) != ed25519.PublicKeySize || len(body) == 0 || len(body) > MaxBody || !strings.HasPrefix(origin, "https://") || strings.ContainsAny(origin+path, "\r\n") {
		return false
	}
	preamble := fmt.Sprintf("abastevo-fiscal-v1\n%s\n%d\n%s\nPOST\n%s\n%s\n", p.Client, p.Unix, p.Request, origin, path)
	return ed25519.Verify(key, append([]byte(preamble), body...), p.signature)
}
