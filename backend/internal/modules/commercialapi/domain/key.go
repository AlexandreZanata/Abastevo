package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	orgdata "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/domain"
)

const (
	ScopeStations = "stations.read"
	ScopePrices   = "prices.read"
	ScopeHistory  = "history.read"
	ScopeUsage    = "usage.read"
	ScopeRegional = "regional.read"
	ScopeRoads    = "roads.read"

	KeyActive   = "ACTIVE"
	KeyRotating = "ROTATING"
	KeyRevoked  = "REVOKED"
	KeyExpired  = "EXPIRED"

	MaxIPAllowlistEntries = 32
)

var (
	ErrInvalidKey   = errors.New("commercialapi: invalid key")
	ErrKeyDenied    = errors.New("commercialapi: key denied")
	ErrScopeDenied  = errors.New("commercialapi: insufficient scope")
	ErrIPDenied     = errors.New("commercialapi: source ip not allowed")
	ErrKeyConflict  = errors.New("commercialapi: key revision conflict")
	ErrInvalidTerms = errors.New("commercialapi: invalid terms acceptance")
	validScopes     = map[string]bool{
		ScopeStations: true,
		ScopePrices:   true,
		ScopeHistory:  true,
		ScopeUsage:    true,
		ScopeRegional: true,
		ScopeRoads:    true,
	}
)

// DefaultScopes returns the standard scopes granted on quick onboarding.
func DefaultScopes() []string {
	return []string{ScopeStations, ScopePrices, ScopeHistory, ScopeUsage, ScopeRegional, ScopeRoads}
}

// Bearer aliases orgdata's redacted abv_data_<uuid>.<64-hex> format.
type Bearer = orgdata.Bearer

func ParseBearer(raw string) (Bearer, error) {
	b, err := orgdata.ParseBearer(raw)
	if err != nil {
		return Bearer{}, ErrKeyDenied
	}
	return b, nil
}

func NewBearer(id, secret string) (Bearer, error) {
	b, err := orgdata.NewBearer(id, secret)
	if err != nil {
		return Bearer{}, ErrInvalidKey
	}
	return b, nil
}

// KeyVerifier signs and verifies API key secrets using a dedicated pepper
// (EMP-DATA-002) with optional overlap rotation through nextPepper.
type KeyVerifier struct {
	primary []byte
	next    []byte
}

func (KeyVerifier) String() string   { return "[redacted commercial API verifier]" }
func (KeyVerifier) GoString() string { return "[redacted commercial API verifier]" }
func (KeyVerifier) LogValue() slog.Value {
	return slog.StringValue("[redacted commercial API verifier]")
}

func derivePepper(base []byte) []byte {
	mac := hmac.New(sha256.New, base)
	mac.Write([]byte("abastevo.commercial-api-key.v1"))
	return mac.Sum(nil)
}

func NewKeyVerifier(primary, next []byte) (KeyVerifier, error) {
	if len(primary) < 32 {
		return KeyVerifier{}, ErrInvalidKey
	}
	v := KeyVerifier{primary: derivePepper(primary)}
	if len(next) > 0 {
		if len(next) < 32 {
			return KeyVerifier{}, ErrInvalidKey
		}
		v.next = derivePepper(next)
	}
	return v, nil
}

func computeDigest(pepper []byte, workspaceID string, key Bearer) string {
	mac := hmac.New(sha256.New, pepper)
	mac.Write([]byte(workspaceID + ":" + key.ID() + ":" + key.Reveal()))
	return hex.EncodeToString(mac.Sum(nil))
}

func (v KeyVerifier) Digest(workspaceID string, key Bearer) (string, error) {
	if len(v.primary) != sha256.Size || workspaceID == "" || key.Empty() {
		return "", ErrInvalidKey
	}
	return computeDigest(v.primary, workspaceID, key), nil
}

func (v KeyVerifier) Matches(workspaceID string, key Bearer, stored string) bool {
	if len(v.primary) != sha256.Size || workspaceID == "" || key.Empty() || len(stored) != 64 {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(computeDigest(v.primary, workspaceID, key)), []byte(stored)) == 1 {
		return true
	}
	if len(v.next) == sha256.Size {
		return subtle.ConstantTimeCompare([]byte(computeDigest(v.next, workspaceID, key)), []byte(stored)) == 1
	}
	return false
}

// KeyMetadata holds non-secret metadata safe for responses and caches.
type KeyMetadata struct {
	ID           string    `json:"id"`
	WorkspaceID  string    `json:"workspace_id"`
	FamilyID     string    `json:"family_id"`
	Label        string    `json:"label"`
	Scopes       []string  `json:"scopes"`
	IPAllowlist  []string  `json:"ip_allowlist"`
	State        string    `json:"state"`
	Revision     int64     `json:"revision"`
	IssuedAt     time.Time `json:"issued_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	OverlapUntil time.Time `json:"overlap_until,omitempty"`
	LastUsedAt   time.Time `json:"last_used_at,omitempty"`
}

func (k KeyMetadata) DisplayStateAt(now time.Time) string {
	if k.State != KeyRevoked && (!now.Before(k.ExpiresAt) || (k.State == KeyRotating && !now.Before(k.OverlapUntil))) {
		return KeyExpired
	}
	return k.State
}

func (k KeyMetadata) LiveAt(now time.Time) bool {
	if now.IsZero() || now.Before(k.IssuedAt) || !now.Before(k.ExpiresAt) {
		return false
	}
	return k.State == KeyActive || (k.State == KeyRotating && now.Before(k.OverlapUntil))
}

func (k KeyMetadata) HasAnyScope(required ...string) bool {
	for _, r := range required {
		if slices.Contains(k.Scopes, r) {
			return true
		}
	}
	return false
}

// AllowsIP checks clientIP against optional CIDR entries. Empty allowlist allows all IPs.
func (k KeyMetadata) AllowsIP(clientIP netip.Addr) bool {
	if len(k.IPAllowlist) == 0 {
		return true
	}
	if !clientIP.IsValid() {
		return false
	}
	addr := clientIP.Unmap()
	for _, raw := range k.IPAllowlist {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			continue
		}
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// ValidateLabel ensures safe printable label text of 1..100 bytes.
func ValidateLabel(label string) error {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" || trimmed != label || len(label) > 100 || !utf8.ValidString(label) || strings.ContainsFunc(label, unicode.IsControl) {
		return ErrInvalidKey
	}
	return nil
}

// NormalizeScopes deduplicates, validates and sorts requested scopes.
func NormalizeScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, ErrInvalidKey
	}
	seen := make(map[string]bool, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		if !validScopes[s] {
			return nil, ErrInvalidKey
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return out, nil
}

// IsSubsetScopes prevents key rotation from widening privileges (BR-API-005).
func IsSubsetScopes(parent, child []string) bool {
	for _, s := range child {
		if !slices.Contains(parent, s) {
			return false
		}
	}
	return true
}

// NormalizeCIDRs validates and canonicalizes optional IP/CIDR allowlist entries.
// Bare IPv4/IPv6 addresses are normalized to /32 or /128.
func NormalizeCIDRs(entries []string) ([]string, error) {
	if len(entries) > MaxIPAllowlistEntries {
		return nil, ErrInvalidKey
	}
	seen := make(map[string]bool, len(entries))
	out := make([]string, 0, len(entries))
	for _, raw := range entries {
		s := strings.TrimSpace(raw)
		if s == "" {
			return nil, ErrInvalidKey
		}
		var prefix netip.Prefix
		var err error
		if strings.Contains(s, "/") {
			prefix, err = netip.ParsePrefix(s)
		} else {
			var addr netip.Addr
			addr, err = netip.ParseAddr(s)
			if err == nil {
				prefix = netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen())
			}
		}
		if err != nil {
			return nil, ErrInvalidKey
		}
		canonical := prefix.Masked().String()
		if !seen[canonical] {
			seen[canonical] = true
			out = append(out, canonical)
		}
	}
	slices.Sort(out)
	return out, nil
}
