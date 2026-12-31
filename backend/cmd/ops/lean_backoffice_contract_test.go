package main

import (
	"context"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

type sentNotices []alerts.Alert

func (s *sentNotices) Notify(_ context.Context, a alerts.Alert) error {
	*s = append(*s, a)
	return nil
}

// B-BR-BO-51: while photos wait near their end, the notice comes at once and
// again four hours later. The scheduled command says no other interval.
func TestPhotoReviewNoticeComesAgainAfterFourHours(t *testing.T) {
	scheduled, err := parseMonitoringArgs(nil)
	if err != nil {
		t.Fatal(err)
	}
	due := alerts.Rule{Name: "coin_reviews_due", Severity: alerts.SeverityWarning,
		Check: func(context.Context) (bool, string, error) { return true, "due=1", nil }}
	start := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	sent, ledger := &sentNotices{}, &alerts.Ledger{}
	for _, at := range []struct {
		minute, notices int
	}{{0, 1}, {5, 1}, {239, 1}, {240, 2}, {245, 2}, {479, 2}, {480, 3}} {
		now := func() time.Time { return start.Add(time.Duration(at.minute) * time.Minute) }
		if _, _, err := runChecks(t.Context(), []alerts.Rule{due}, sent, ledger, scheduled.repeat, now); err != nil {
			t.Fatal(err)
		}
		if len(*sent) != at.notices {
			t.Errorf("after %d minutes %d notices went out, want %d", at.minute, len(*sent), at.notices)
		}
	}
}
