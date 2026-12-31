package application_test

import (
	"context"
	"testing"
	"time"

	forumapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/jackc/pgx/v5"
)

// leanAgenda gives the worker the post of the case, due or not: the date is
// for the publisher to check, because another worker may have moved it.
type leanAgenda struct{ *mockAdminStore }

func (s leanAgenda) ListDueSchedules(context.Context, time.Time, int) ([]string, error) {
	return []string{agendaPost}, nil
}

func (s leanAgenda) GetScheduleForUpdateTx(_ context.Context, _ pgx.Tx, id string) (*domain.PostSchedule, error) {
	schedule := *s.schedules[id]
	return &schedule, nil
}

type leanTx struct{ pgx.Tx }

func (leanTx) Commit(context.Context) error   { return nil }
func (leanTx) Rollback(context.Context) error { return nil }

type leanDB struct{}

func (leanDB) Begin(context.Context) (pgx.Tx, error) { return leanTx{}, nil }

func TestLeanCommunityAgenda(t *testing.T) {
	type in struct {
		State              domain.PublicationState
		Revision, Approved int
		Source             string
		Date               int64
		Agenda             domain.ScheduleState
		Minutes            []int64
	}
	type out struct {
		State    domain.PublicationState
		Revision int
		Agenda   domain.ScheduleState
		Times    int
	}
	leancontract.Replay(t, "community/forum-agenda", func(c in) out {
		store := newMockAdminStore()
		source := &domain.Source{ID: "source", RightsStatus: domain.RightsApproved, PublicationEnabled: true}
		switch c.Source {
		case "pending":
			source.RightsStatus = domain.RightsPending
		case "disabled":
			source.PublicationEnabled = false
		case "expired":
			expired := time.Unix(1, 0)
			source.ReviewExpiresAt = &expired
		}
		store.sources["source"] = source
		store.posts[agendaPost] = &domain.Post{ID: agendaPost, Kind: domain.KindEditorial, SourceID: "source",
			PublicationState: c.State, Visibility: domain.VisibilityVisible, Revision: c.Revision}
		store.schedules[agendaPost] = &domain.PostSchedule{PostID: agendaPost, PublishAt: time.Unix(c.Date, 0),
			ApprovedRevision: c.Approved, State: c.Agenda, Format: domain.FormatNews, AuditRef: "audit"}
		for _, minute := range c.Minutes {
			publisher := forumapp.ScheduledPublisher{Store: leanAgenda{store}, DB: leanDB{},
				Clock: func() time.Time { return time.Unix(minute, 0) }}
			if _, err := publisher.PublishDue(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		times := 0
		for _, change := range store.changes {
			if change.Action == "PUBLISH" {
				times++
			}
		}
		return out{State: store.posts[agendaPost].PublicationState, Revision: store.posts[agendaPost].Revision,
			Agenda: store.schedules[agendaPost].State, Times: times}
	})
}
