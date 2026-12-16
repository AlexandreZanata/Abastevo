package domain

import (
	"math"
	"time"
)

// Photo report bounds (B-BR-DRIVER-PHOTO-02).
const (
	ReportDailyQuota  = 10
	ReportQuotaWindow = 24 * time.Hour
)

// ValidReportReason accepts exactly the frozen codes. There is no free text,
// so a report can never carry personal data into the moderation queue.
func ValidReportReason(value string) bool {
	switch value {
	case "SEXUAL", "VIOLENCE", "HATE", "HARASSMENT", "IMPERSONATION", "ILLEGAL", "SPAM", "OTHER":
		return true
	}
	return false
}

// ReportRetryAfter returns zero when a new report is admitted. Otherwise it
// returns the seconds until the oldest report leaves the rolling window.
func ReportRetryAfter(recent int, oldest, now time.Time) int {
	if recent < ReportDailyQuota {
		return 0
	}
	return max(1, int(math.Ceil(oldest.Add(ReportQuotaWindow).Sub(now).Seconds())))
}
