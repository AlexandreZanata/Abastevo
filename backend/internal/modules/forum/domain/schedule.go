package domain

import (
	"errors"
	"time"
)

// Refusals of the agenda (B-BR-FOR-20).
var (
	ErrInvalidSchedule  = errors.New("forum: schedule needs a known format and a date from now to one year ahead")
	ErrScheduleNotFound = errors.New("forum: post is not scheduled")
	ErrAgendaFull       = errors.New("forum: the agenda has no place for one more post")
)

// MaxWaitingSchedules bounds the agenda, so that one answer always shows it all.
const MaxWaitingSchedules = 200

const maxScheduleAhead = 365 * 24 * time.Hour

// ScheduleFormat organizes the agenda and never leaves the panel.
type ScheduleFormat string

const (
	FormatNews    ScheduleFormat = "NEWS"
	FormatReport  ScheduleFormat = "REPORT"
	FormatArticle ScheduleFormat = "ARTICLE"
)

// ScheduleState is where a scheduled publication stands.
type ScheduleState string

const (
	ScheduleWaiting   ScheduleState = "SCHEDULED"
	SchedulePublished ScheduleState = "PUBLISHED"
	ScheduleFailed    ScheduleState = "FAILED"
)

// PostSchedule says when a post goes out and which revision was approved.
type PostSchedule struct {
	PostID           string
	PublishAt        time.Time
	ApprovedRevision int
	Format           ScheduleFormat
	State            ScheduleState
	FailureCode      string
	AuditRef         string
	UpdatedAt        time.Time
}

// Validate checks the date and the format against the present.
func (s PostSchedule) Validate(now time.Time) error {
	switch s.Format {
	case FormatNews, FormatReport, FormatArticle:
	default:
		return ErrInvalidSchedule
	}
	if !s.PublishAt.After(now) || s.PublishAt.After(now.Add(maxScheduleAhead)) {
		return ErrInvalidSchedule
	}
	return nil
}

// CanSchedule tells whether this post may wait for a date.
func (p *Post) CanSchedule() error {
	if p.Kind == KindTopic {
		return ErrInvalidPostKind
	}
	if p.Visibility == VisibilityHidden || !CanTransition(p.PublicationState, StatePublished) {
		return ErrInvalidTransition
	}
	return nil
}
