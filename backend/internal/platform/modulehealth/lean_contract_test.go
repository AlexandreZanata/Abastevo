package modulehealth

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractAnswers(t *testing.T) {
	leancontract.Replay(t, "module-health/answers", JudgeAnswers)
}

func TestLeanContractWatch(t *testing.T) {
	type in struct {
		Watch   Watch
		Look    Level
		Confirm int32
	}
	type out struct {
		Watch Watch
		Event Event
	}
	leancontract.Replay(t, "module-health/watch", func(c in) out {
		watch, event := c.Watch.Next(c.Look, c.Confirm)
		return out{watch, event}
	})
}

func TestLeanContractBlind(t *testing.T) {
	leancontract.Replay(t, "module-health/blind", IsBlind)
}
