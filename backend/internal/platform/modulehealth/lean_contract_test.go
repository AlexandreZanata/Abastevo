package modulehealth

import (
	"testing"
	"time"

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
	type in struct {
		Blind int32
		Look  Level
	}
	type out struct {
		Blind int32 `json:"blind"`
		Told  bool  `json:"told"`
	}
	leancontract.Replay(t, "module-health/blind", func(c in) out {
		blind := nextBlind(c.Blind, c.Look)
		return out{blind, blind >= blindToTell}
	})
}

func TestLeanContractPace(t *testing.T) {
	type in struct {
		Every int64
		Bad   int32
		Open  bool
		Blind int32
	}
	leancontract.Replay(t, "module-health/pace", func(c in) int64 {
		return int64(pace(time.Duration(c.Every)*time.Minute, c.Bad, c.Open, c.Blind) / time.Minute)
	})
}
