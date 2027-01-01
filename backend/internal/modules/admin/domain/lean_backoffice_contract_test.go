package domain

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/Backoffice*.lean.

// B-BR-BO-01 and 80.
func TestLeanBackofficeRoutePermission(t *testing.T) {
	type in struct{ Method, Pattern string }
	type out struct {
		Need  Permission
		Known bool
	}
	leancontract.Replay(t, "backoffice/route-permission", func(c in) out {
		need, known := RoutePermission(c.Method, c.Pattern)
		return out{need, known}
	})
	// A route added after the model still belongs to the owner in these areas.
	for _, route := range Routes() {
		method, pattern, _ := strings.Cut(route, " ")
		area, _, _ := strings.Cut(strings.TrimPrefix(pattern, "/v1/admin/"), "/")
		need, _ := RoutePermission(method, pattern)
		switch area {
		case "defense", "team", "sessions", "owner-overview", "pauta":
			if need != OwnerOnly {
				t.Errorf("%s asks for %q, and it is the owner's only", route, need)
			}
		case "session", "overview", "second-factor":
		default:
			if need == OwnSession {
				t.Errorf("%s asks for no permission", route)
			}
		}
	}
}

// B-BR-BO-01 and 80.
func TestLeanBackofficeAllowed(t *testing.T) {
	type in struct {
		Owner bool
		Held  []Permission
		Need  Permission
	}
	leancontract.Replay(t, "backoffice/allowed", func(c in) bool { return Allowed(c.Owner, c.Held, c.Need) })
}

// B-BR-BO-09.
func TestLeanBackofficeRolePermissions(t *testing.T) {
	type in struct{ Names []string }
	type out struct {
		Accepted bool
		Held     []Permission
	}
	leancontract.Replay(t, "backoffice/role-permissions", func(c in) out {
		held, err := ParsePermissions(c.Names)
		if err != nil {
			return out{Held: []Permission{}}
		}
		return out{true, held}
	})
}

// B-BR-BO-61. The case says how far the typed code is from the step of now.
func TestLeanBackofficeTOTPStep(t *testing.T) {
	type in struct {
		Now, Offset, Last int64
		Digits            int
	}
	secret := []byte("12345678901234567890")
	leancontract.Replay(t, "backoffice/totp-step", func(c in) int64 {
		now := time.Unix(c.Now, 0)
		codes := []string{}
		for offset := int64(-2); offset <= 2; offset++ {
			codes = append(codes, TOTPCode(secret, TOTPStep(now)+offset))
		}
		// Equal codes of neighbour steps would make the case mean another one.
		if len(slices.Compact(slices.Sorted(slices.Values(codes)))) != len(codes) {
			t.Fatalf("the secret repeats a code around %d", c.Now)
		}
		typed := (codes[c.Offset+2] + "000")[:c.Digits]
		step, found := MatchTOTP(secret, typed, now, c.Last)
		if found != (step != 0) {
			t.Errorf("step %d with found=%v", step, found)
		}
		return step
	})
}

// B-BR-BO-65. Ages are milliseconds.
func TestLeanBackofficeCodeLock(t *testing.T) {
	type in struct{ Ago []int64 }
	type out struct {
		Kept   []int64
		Locked bool
		Wait   int64
	}
	now := time.UnixMilli(1_000_000_000_000)
	leancontract.Replay(t, "backoffice/code-lock", func(c in) out {
		failures := make([]time.Time, 0, len(c.Ago))
		for _, ago := range c.Ago {
			failures = append(failures, now.Add(-time.Duration(ago)*time.Millisecond))
		}
		kept := []int64{}
		for _, at := range RecentFailures(failures, now) {
			kept = append(kept, now.Sub(at).Milliseconds())
		}
		wait, locked := SecondFactorLocked(failures, now)
		return out{kept, locked, wait.Milliseconds()}
	})
}

// The numbers that the documents write. The database tests of these rules use
// the constants, so a changed limit would pass there: ADM-05, B-BR-BO-05, 11,
// 62 and 64.
func TestLeanBackofficeWrittenLimits(t *testing.T) {
	for _, limit := range []struct {
		rule      string
		got, want time.Duration
	}{
		{"ADM-05: a session without activity", IdleTimeout, 30 * time.Minute},
		{"ADM-05: a session", AbsoluteLifetime, 8 * time.Hour},
		{"B-BR-BO-05: an invitation", InviteLifetime, 72 * time.Hour},
	} {
		if limit.got != limit.want {
			t.Errorf("%s lasts %v, and the document says %v", limit.rule, limit.got, limit.want)
		}
	}
	for _, limit := range []struct {
		rule      string
		got, want int
	}{
		{"ADM-05: bytes of a session", SessionTokenBytes, 32},
		{"B-BR-BO-11: people", MaxMembers, 200},
		{"B-BR-BO-11: active roles", MaxRoles, 50},
		{"B-BR-BO-62: bytes of the secret", TOTPSecretBytes, 20},
		{"B-BR-BO-64: recovery codes", RecoveryCodeCount, 10},
		{"B-BR-BO-64: bits of a recovery code", RecoveryCodeBytes * 8, 80},
	} {
		if limit.got != limit.want {
			t.Errorf("%s: %d, and the document says %d", limit.rule, limit.got, limit.want)
		}
	}
}
