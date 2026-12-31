package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The server side of the check that the app makes before it sends a key. The
// app replays the same keys in LeanCommunityFormsContractTest.
func TestLeanCommunityFormKey(t *testing.T) {
	type in struct{ Raw string }
	leancontract.Replay(t, "community/form-key-server", func(c in) bool {
		key, err := CanonicalKey(c.Raw)
		if again, twice := CanonicalKey(key); err == nil && (twice != nil || again != key) {
			t.Errorf("%q answers %q, which the server would read as %q", c.Raw, key, again)
		}
		return err == nil
	})
}
