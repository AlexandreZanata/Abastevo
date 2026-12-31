package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanCommunityState(t *testing.T) {
	type in struct {
		From  Status
		Event Event
	}
	leancontract.Replay(t, "community/helpdesk-state", func(c in) Status {
		next, err := Next(c.From, c.Event)
		if err != nil {
			return ""
		}
		return next
	})
}

func TestLeanCommunityQuiet(t *testing.T) {
	type in struct {
		Status  Status
		Silence int64
	}
	changed := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	leancontract.Replay(t, "community/helpdesk-quiet", func(c in) bool {
		return DueToClose(c.Status, changed, changed.Add(time.Duration(c.Silence)*time.Second))
	})
}

type leanText struct {
	Accepted bool
	Text     string
}

func TestLeanCommunityMessage(t *testing.T) {
	type in struct{ Raw string }
	leancontract.Replay(t, "community/helpdesk-message", func(c in) leanText {
		text, err := CleanBody(c.Raw)
		return leanText{Accepted: err == nil, Text: text}
	})
}

func TestLeanCommunitySubject(t *testing.T) {
	type in struct{ Raw string }
	leancontract.Replay(t, "community/helpdesk-subject", func(c in) leanText {
		text, err := CleanSubject(c.Raw)
		return leanText{Accepted: err == nil, Text: text}
	})
}

func TestLeanCommunityPreview(t *testing.T) {
	type in struct{ Body string }
	leancontract.Replay(t, "community/helpdesk-preview", func(c in) string { return Preview(c.Body) })
}

func TestLeanCommunityDeclaration(t *testing.T) {
	type in struct {
		Kind Kind
		Size int64
		Hash bool
	}
	type out struct {
		Answer string
		Held   int64
	}
	leancontract.Replay(t, "community/helpdesk-declaration", func(c in) out {
		hash := strings.Repeat("a1", 32)
		if !c.Hash {
			hash = strings.ToUpper(hash)
		}
		answer := out{Answer: "accepted", Held: HeldSize(c.Kind, c.Size)}
		switch err := CheckDeclaration(c.Kind, c.Size, hash); {
		case errors.Is(err, ErrFileKind):
			answer.Answer = "kind"
		case errors.Is(err, ErrFileSize):
			answer.Answer = "size"
		case errors.Is(err, ErrFileHash):
			answer.Answer = "hash"
		}
		return answer
	})
}

func TestLeanCommunityParts(t *testing.T) {
	type in struct{ Size int64 }
	leancontract.Replay(t, "community/helpdesk-parts", func(c in) []int64 {
		parts := []int64{}
		// One more index than the count: it must not exist.
		for index := range PartCount(c.Size) + 1 {
			if length, ok := PartLength(c.Size, index); ok {
				parts = append(parts, length)
			}
		}
		return parts
	})
}
