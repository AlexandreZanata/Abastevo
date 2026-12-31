package adapters

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/AccessApi.lean: times are seconds.
func TestLeanAccessAPICache(t *testing.T) {
	type in struct {
		Configured, Kept, Now int64
		Forgotten             bool
	}
	leancontract.Replay(t, "access/api-cache", func(c in) bool {
		answers := [2]bool{}
		for i, forget := range []func(*AuthCache){
			func(cache *AuthCache) { cache.InvalidateKey("key") },
			func(cache *AuthCache) { cache.InvalidateWorkspace("workspace") },
		} {
			clock := c.Kept
			cache := NewAuthCache(4, time.Duration(c.Configured)*time.Second, func() time.Time { return time.Unix(clock, 0) })
			cache.Put("key", AuthEntry{Key: domain.KeyMetadata{ID: "key", WorkspaceID: "workspace"}})
			if c.Forgotten {
				forget(cache)
			}
			clock = c.Now
			_, answers[i] = cache.Get("key")
		}
		if answers[0] != answers[1] {
			t.Errorf("%+v: a revoked key and a suspended workspace differ: %v", c, answers)
		}
		return answers[0]
	})
}
