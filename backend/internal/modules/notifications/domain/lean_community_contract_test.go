package domain

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanID turns the number of the proof into an identifier; 0 is not one.
func leanID(n int) string {
	if n == 0 {
		return "not-an-id"
	}
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
}

// leanNumber is the way back, so an identifier changed by the code is seen.
func leanNumber(id string) int {
	n, err := strconv.Atoi(id[strings.LastIndex(id, "-")+1:])
	if err != nil || leanID(n) != id {
		return -1
	}
	return n
}

func TestLeanCommunityNoticeEvent(t *testing.T) {
	type in struct {
		Kind                    string
		Recipient, Actor, About int
		Reason                  string
	}
	type out struct {
		Answer string
		Kind   string
		About  int
		Days   int
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	leancontract.Replay(t, "community/notice-event", func(c in) out {
		var event Event
		var err error
		switch c.Kind {
		case KindForumReply:
			event, err = NewForumReply(leanID(c.Recipient), leanID(c.Actor), ForumReply{TopicID: leanID(90),
				TopicTitle: "Topic", CommentID: leanID(c.About), AuthorName: "Author"}, at)
		case KindHelpdeskReply:
			event, err = NewHelpdeskReply(leanID(c.Recipient), leanID(c.About),
				HelpdeskReply{ReportID: leanID(91), Number: 1, Subject: "Subject"}, at)
		default:
			event, err = NewContributionDecision(leanID(c.Recipient), c.Kind == KindContributionValidated,
				Contribution{ObservationID: leanID(c.About), StationID: leanID(92), StationName: "Station",
					Fuel: "ETHANOL", Reason: c.Reason}, at)
		}
		switch {
		case errors.Is(err, ErrSelfNotification):
			return out{Answer: "own"}
		case errors.Is(err, ErrInvalid):
			return out{Answer: "invalid"}
		case err != nil:
			t.Fatal(err)
		}
		if event.AccountID != leanID(c.Recipient) {
			t.Errorf("the notice went to %s", event.AccountID)
		}
		kind, about, _ := strings.Cut(event.EventKey, ":")
		if kind != event.Kind {
			t.Errorf("key %q of a notice of kind %q", event.EventKey, event.Kind)
		}
		return out{"notice", kind, leanNumber(about), int(event.ExpiresAt.Sub(event.CreatedAt) / (24 * time.Hour))}
	})
}

func TestLeanCommunityNoticeLimit(t *testing.T) {
	leancontract.Replay(t, "community/notice-limit", func(c struct{ Limit *int }) *int {
		limit, err := Limit(c.Limit)
		if err != nil {
			return nil
		}
		return &limit
	})
}

func TestLeanCommunityNoticeSelection(t *testing.T) {
	type in struct {
		IDs []int
		All bool
	}
	type out struct {
		Accepted, All bool
		IDs           []int
	}
	leancontract.Replay(t, "community/notice-selection", func(c in) out {
		var ids []string
		for _, n := range c.IDs {
			ids = append(ids, leanID(n))
		}
		marked, err := NewSelection(ids, c.All)
		answer := out{Accepted: err == nil, All: marked.All, IDs: []int{}}
		for _, id := range marked.IDs {
			answer.IDs = append(answer.IDs, leanNumber(id))
		}
		return answer
	})
}
