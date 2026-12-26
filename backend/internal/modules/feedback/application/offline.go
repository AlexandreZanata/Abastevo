package application

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/domain"
)

var ErrOfflineConflict = errors.New("feedback: idempotency key already used")

const (
	OfflineComment = "comment"
	OfflineVote    = "vote"
	OfflineReport  = "report"
)

// OfflineCommand contains only the intent. A retry can use a fresh session.
// Value is the text, vote choice or reason. The target is a station for a
// comment, otherwise the exact comment the user saw.
type OfflineCommand struct {
	Key, Kind, Target, Product, Value string
	Revision                          int
}

func (OfflineCommand) String() string   { return "OfflineCommand(redacted)" }
func (OfflineCommand) GoString() string { return "OfflineCommand(redacted)" }

type OfflineResult struct {
	Comment domain.CommentView
	Tally   domain.VoteTally
}

type OfflineWriter interface {
	Deliver(context.Context, string, string, string, OfflineCommand) (OfflineResult, error)
}

var canonicalUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidOfflineID(id string) bool {
	return canonicalUUID.MatchString(id) && id != "00000000-0000-0000-0000-000000000000"
}

func (c OfflineCommand) Validate() error {
	if !ValidOfflineID(c.Key) || !ValidOfflineID(c.Target) {
		return domain.ErrTargetInvalid
	}
	if c.Kind == OfflineComment {
		if c.Revision != 0 || strings.TrimSpace(c.Product) == "" {
			return domain.ErrTargetInvalid
		}
		_, err := domain.ParseComment(c.Value)
		return err
	}
	if c.Product != "" || c.Revision < 1 || c.Revision > 2147483647 {
		return domain.ErrTargetInvalid
	}
	switch c.Kind {
	case OfflineVote:
		if !domain.ValidVote(c.Value) {
			return domain.ErrVoteChoiceInvalid
		}
	case OfflineReport:
		reason := strings.TrimSpace(c.Value)
		if reason == "" || len([]rune(reason)) > ReportMaxReasonChars {
			return domain.ErrReportInvalid
		}
	default:
		return domain.ErrTargetInvalid
	}
	return nil
}
