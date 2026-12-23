package domain

import (
	"errors"
	"testing"
	"time"
)

func TestPostScheduleValidatesDateAndFormat(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		at     time.Time
		format ScheduleFormat
		want   error
	}{
		"news in a minute":       {now.Add(time.Minute), FormatNews, nil},
		"report in one year":     {now.Add(maxScheduleAhead), FormatReport, nil},
		"article tomorrow":       {now.Add(24 * time.Hour), FormatArticle, nil},
		"the present":            {now, FormatNews, ErrInvalidSchedule},
		"the past":               {now.Add(-time.Second), FormatNews, ErrInvalidSchedule},
		"more than one year":     {now.Add(maxScheduleAhead + time.Second), FormatNews, ErrInvalidSchedule},
		"no date":                {time.Time{}, FormatNews, ErrInvalidSchedule},
		"unknown format":         {now.Add(time.Hour), "GUIDE", ErrInvalidSchedule},
		"format in another case": {now.Add(time.Hour), "news", ErrInvalidSchedule},
	} {
		if err := (PostSchedule{PublishAt: tc.at, Format: tc.format}).Validate(now); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
}

func TestOnlyAnUnpublishedEditorialPostWaitsForADate(t *testing.T) {
	for _, tc := range []struct {
		kind  PostKind
		state PublicationState
		want  error
	}{
		{KindEditorial, StateDraft, nil},
		{KindNews, StatePendingReview, nil},
		{KindBulletin, StateDraft, nil},
		{KindTopic, StatePendingReview, ErrInvalidPostKind},
		{KindEditorial, StatePublished, ErrInvalidTransition},
		{KindEditorial, StateRejected, ErrInvalidTransition},
		{KindEditorial, StateRemoved, ErrInvalidTransition},
	} {
		post := Post{Kind: tc.kind, PublicationState: tc.state}
		if err := post.CanSchedule(); !errors.Is(err, tc.want) {
			t.Errorf("%s %s: got %v, want %v", tc.kind, tc.state, err, tc.want)
		}
	}
	hidden := Post{Kind: KindEditorial, PublicationState: StateDraft, Visibility: VisibilityHidden}
	if err := hidden.CanSchedule(); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("hidden draft: got %v", err)
	}
}
