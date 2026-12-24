package main

import (
	"context"
	"errors"
	"testing"
	"time"

	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
)

func TestAlertInboxPurgeDrainsInBoundedBatches(t *testing.T) {
	oldest := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name          string
		backlog       int64
		calls, purged int
	}{
		{"empty", 0, 1, 0},
		{"short batch ends the run", 1200, 3, 1200},
		{"bounded run", 1_000_000, alertPurgeBatches, alertPurgeBatches * privacyapp.RetentionBatch},
	} {
		left, calls := tc.backlog, 0
		purge := alertInboxPurge(func(_ context.Context, _ time.Time, limit int) (int64, time.Time, error) {
			calls++
			n := min(left, int64(limit))
			left -= n
			if n == 0 {
				return 0, time.Time{}, nil
			}
			return n, oldest.Add(time.Duration(calls) * time.Hour), nil
		})
		got, err := purge.Purge(context.Background())
		if err != nil || calls != tc.calls || got.Purged != int64(tc.purged) {
			t.Fatalf("%s: %+v %v calls %d", tc.name, got, err, calls)
		}
		if tc.purged > 0 && !got.OldestOverdue.Equal(oldest.Add(time.Hour)) {
			t.Fatalf("%s: oldest %s", tc.name, got.OldestOverdue)
		}
	}
	failing := alertInboxPurge(func(context.Context, time.Time, int) (int64, time.Time, error) {
		return 0, time.Time{}, errors.New("synthetic")
	})
	if _, err := failing.Purge(context.Background()); err == nil {
		t.Fatal("failure hidden")
	}
}
