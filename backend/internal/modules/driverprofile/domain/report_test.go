package domain

import (
	"testing"
	"time"
)

// B-BR-DRIVER-PHOTO-02.
func TestReportReasonsAreFrozen(t *testing.T) {
	for _, reason := range []string{"SEXUAL", "VIOLENCE", "HATE", "HARASSMENT", "IMPERSONATION", "ILLEGAL", "SPAM", "OTHER"} {
		if !ValidReportReason(reason) {
			t.Errorf("%s refused", reason)
		}
	}
	for _, reason := range []string{"", "sexual", "SEXUAL ", "VOTE_GAMING", "free text"} {
		if ValidReportReason(reason) {
			t.Errorf("%q accepted", reason)
		}
	}
}

func TestReportQuotaRollsWithTheOldestReport(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	if got := ReportRetryAfter(ReportDailyQuota-1, now.Add(-time.Hour), now); got != 0 {
		t.Errorf("tenth report refused for %d s", got)
	}
	if got := ReportRetryAfter(ReportDailyQuota, now.Add(-23*time.Hour), now); got != 3600 {
		t.Errorf("retry after %d s, want 3600", got)
	}
	// Never tell the client to retry at once while the quota is spent.
	if got := ReportRetryAfter(ReportDailyQuota, now.Add(-24*time.Hour), now); got != 1 {
		t.Errorf("boundary retry after %d s, want 1", got)
	}
}
