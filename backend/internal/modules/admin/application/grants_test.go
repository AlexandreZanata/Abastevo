package application

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	entdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/domain"
)

func TestTimedGrantWindow(t *testing.T) {
	now := time.Date(2028, 2, 28, 23, 30, 0, 0, time.UTC)
	for _, days := range []int{1, 30, 365, 1825} {
		end, err := grantWindow(now, entdomain.TierPRO, &days, nil)
		if err != nil || end == nil || end.Sub(now) != 24*time.Hour*time.Duration(days) {
			t.Fatalf("days=%d end=%v err=%v", days, end, err)
		}
	}
	for _, days := range []int{0, -1, 1826, 1 << 30} {
		if _, err := grantWindow(now, entdomain.TierPRO, &days, nil); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("accepted duration %d", days)
		}
	}
	days := 7
	until := now.Add(72 * time.Hour)
	if _, err := grantWindow(now, entdomain.TierContributor, &days, nil); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("days allowed on contributor tier")
	}
	if _, err := grantWindow(now, entdomain.TierPRO, &days, &until); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("accepted two deadlines")
	}
	if end, err := grantWindow(now, entdomain.TierPRO, nil, nil); err != nil || end != nil {
		t.Fatal("legacy open grants must remain supported")
	}
	if end, err := grantWindow(now, entdomain.TierPRO, nil, &until); err != nil || !end.Equal(until) {
		t.Fatal("legacy deadline changed")
	}
}
