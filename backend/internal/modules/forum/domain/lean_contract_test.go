package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractTransition(t *testing.T) {
	type in struct{ From, To PublicationState }
	leancontract.Replay(t, "forum/transition", func(c in) bool { return CanTransition(c.From, c.To) })
}

func TestLeanContractScheduleDate(t *testing.T) {
	type in struct {
		Format  ScheduleFormat
		Now, At int64
	}
	leancontract.Replay(t, "forum/schedule-date", func(c in) bool {
		return PostSchedule{Format: c.Format, PublishAt: time.Unix(c.At, 0)}.Validate(time.Unix(c.Now, 0)) == nil
	})
}
