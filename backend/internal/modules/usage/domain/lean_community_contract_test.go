package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanCommunityUsageStep(t *testing.T) {
	type in struct {
		Method, Route string
		Status        int
	}
	leancontract.Replay(t, "community/usage-step", func(c in) string {
		step, counts := StepFor(c.Method, c.Route, c.Status)
		if counts != (step != "") || counts && !step.Valid() {
			t.Errorf("%s %s %d answers %q, %t", c.Method, c.Route, c.Status, step, counts)
		}
		return string(step)
	})
}
