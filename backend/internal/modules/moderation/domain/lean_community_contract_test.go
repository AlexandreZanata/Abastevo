package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// A case about a person: first the actions of that target, then the status.
func TestLeanCommunityCase(t *testing.T) {
	type in struct{ Action, Status string }
	leancontract.Replay(t, "community/safety-case", func(c in) string {
		if !AllowedForTarget(c.Action, TargetCommunityAccount) {
			return ""
		}
		next, err := NextStatus(c.Action, c.Status)
		if err != nil {
			return ""
		}
		return next
	})
}
