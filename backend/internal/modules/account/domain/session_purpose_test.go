package domain

import "testing"

func TestParseSessionPurposeAcceptsOnlyKnownValues(t *testing.T) {
	for raw, want := range map[string]SessionPurpose{
		"standard":    SessionPurposeStandard,
		"company_web": SessionPurposeCompanyWeb,
	} {
		got, ok := ParseSessionPurpose(raw)
		if !ok || got != want {
			t.Errorf("ParseSessionPurpose(%q) = %q, %v; want %q, true", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"", "Standard", "COMPANY_WEB", "company-web", "company_web ", "admin", "web"} {
		if got, ok := ParseSessionPurpose(raw); ok {
			t.Errorf("ParseSessionPurpose(%q) = %q, accepted", raw, got)
		}
	}
}

func TestSessionBudgetCountsCompanyWebOnlyWhileAccessIsLive(t *testing.T) {
	const now = int64(1_700_000_000)
	live := SessionFamily{IssuedAt: now - 60, AccessExpires: now + 1}
	cases := []struct {
		name   string
		family func() SessionFamily
		counts bool
	}{
		{"standard live access", func() SessionFamily { f := live; f.Purpose = SessionPurposeStandard; return f }, true},
		{"standard expired access still counts", func() SessionFamily {
			f := live
			f.Purpose, f.AccessExpires = SessionPurposeStandard, now-1
			return f
		}, true},
		{"standard revoked", func() SessionFamily { f := live; f.Purpose, f.RevokedAt = SessionPurposeStandard, now; return f }, false},
		{"standard past absolute lifetime", func() SessionFamily {
			f := live
			f.Purpose, f.IssuedAt = SessionPurposeStandard, now-int64(RefreshAbsoluteLifetimeDays)*24*3600-1
			return f
		}, false},
		{"company web unexpired access", func() SessionFamily { f := live; f.Purpose = SessionPurposeCompanyWeb; return f }, true},
		{"company web consumed at now", func() SessionFamily {
			f := live
			f.Purpose, f.AccessExpires = SessionPurposeCompanyWeb, now
			return f
		}, false},
		{"company web expired access", func() SessionFamily {
			f := live
			f.Purpose, f.AccessExpires = SessionPurposeCompanyWeb, now-1
			return f
		}, false},
		{"company web revoked", func() SessionFamily { f := live; f.Purpose, f.RevokedAt = SessionPurposeCompanyWeb, now; return f }, false},
	}
	for _, tc := range cases {
		if got := tc.family().CountsTowardBudget(now); got != tc.counts {
			t.Errorf("%s: CountsTowardBudget = %v, want %v", tc.name, got, tc.counts)
		}
	}
}

func TestOnlyStandardFamiliesRefresh(t *testing.T) {
	if !(SessionFamily{Purpose: SessionPurposeStandard}).Refreshable() {
		t.Error("standard family must stay refreshable")
	}
	if (SessionFamily{Purpose: SessionPurposeCompanyWeb}).Refreshable() {
		t.Error("company web family must never refresh")
	}
}
