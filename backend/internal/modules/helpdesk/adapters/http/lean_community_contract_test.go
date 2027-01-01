package http

import (
	"strconv"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The shares of arriving parts, with the limits that the handler uses.
func TestLeanCommunityShares(t *testing.T) {
	type step struct{ Account, Address, Leave int }
	type in struct{ Steps []step }
	name := func(prefix string, n int) string {
		if n == 0 {
			return ""
		}
		return prefix + strconv.Itoa(n)
	}
	leancontract.Replay(t, "community/helpdesk-shares", func(c in) []bool {
		l := newLane(accountUploads, addressUploads, readingPlaces)
		answers, leaving := []bool{}, []func(){}
		for _, s := range c.Steps {
			if s.Leave >= 0 {
				leaving[s.Leave]()
				leaving = append(leaving[:s.Leave:s.Leave], leaving[s.Leave+1:]...)
				continue
			}
			release, ok := l.take(t.Context(), name("account-", s.Account), name("address-", s.Address))
			answers = append(answers, ok)
			if ok {
				leaving = append(leaving, release)
			}
		}
		return answers
	})
}

func TestLeanCommunityDeadline(t *testing.T) {
	type in struct{ Length int64 }
	leancontract.Replay(t, "community/helpdesk-deadline", func(c in) int64 {
		return int64(ContentDeadline(c.Length) / time.Second)
	})
}
