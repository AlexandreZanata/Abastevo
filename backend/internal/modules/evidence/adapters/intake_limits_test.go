package adapters

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

func TestIntakeLimitsKeepTheDeletionPromise(t *testing.T) {
	if config.MaxEvidencePendingPhotos != MaxPendingPhotos {
		t.Fatalf("config allows %d stored photos, the store %d", config.MaxEvidencePendingPhotos, MaxPendingPhotos)
	}
	passes := (MaxPendingPhotos + application.FinalCleanupBatch - 1) / application.FinalCleanupBatch
	if time.Duration(passes)*time.Minute > application.CleanupMargin {
		t.Fatalf("a full store needs %d one-minute passes, more than the margin before 24 h", passes)
	}
	if application.IntakeGrace <= time.Minute || application.IntakeGrace >= application.CleanupMargin {
		t.Fatal("intake must close after missed passes and before the deadline")
	}
}

func TestContributorShareIsSmallAtEveryConfiguredLimit(t *testing.T) {
	for limit, want := range map[int]int64{1: 1, 4: 1, 40: 10, config.MinEvidencePendingPhotos: 20, MaxPendingPhotos: 20} {
		if got := NewIntakeStore(nil, limit).contributorPlaces(); got != want {
			t.Errorf("limit %d gives one contributor %d places, want %d", limit, got, want)
		}
	}
	if maxContributorPlaces < application.MaxReservesPerDay {
		t.Error("the share is below the documented daily allowance")
	}
}
