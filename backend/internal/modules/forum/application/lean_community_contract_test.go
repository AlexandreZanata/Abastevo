package application_test

import (
	"context"
	"errors"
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

// leanRights tells a refusal for a missing right from any other error, which fails the test.
func leanRights(t *testing.T, err error) bool {
	t.Helper()
	if err != nil && !errors.Is(err, domain.ErrMissingRights) {
		t.Fatal(err)
	}
	return err == nil
}

// B-BR-FOR-03: a publication by hand, a schedule and the date of a schedule ask the same.
func TestLeanCommunityRights(t *testing.T) {
	type in struct {
		Kind                       domain.PostKind
		Approved, Enabled, Expired bool
		Title, Introduction        bool
		Introduced                 bool
	}
	leancontract.Replay(t, "community/forum-rights", func(c in) bool {
		statuses := []domain.RightsStatus{domain.RightsApproved}
		if !c.Approved {
			statuses = []domain.RightsStatus{domain.RightsPending, domain.RightsDenied, ""}
		}
		var answers []bool
		for _, status := range statuses {
			prepare := func() (*forumapp.AdminService, *mockAdminStore) {
				service, store, _ := agendaService(t)
				source := store.sources["source"]
				source.RightsStatus, source.PublicationEnabled = status, c.Enabled
				source.TitleAllowed, source.ExcerptAllowed = c.Title, c.Introduction
				if c.Expired {
					before := agendaNow.Add(-time.Second)
					source.ReviewExpiresAt = &before
				}
				post := store.posts[agendaPost]
				post.Kind, post.SourcePublishedAt = c.Kind, &agendaNow
				if c.Introduced {
					post.Excerpt = "Introduction"
				}
				return service, store
			}
			service, _ := prepare()
			_, err := service.PublishPost(t.Context(), agendaMutation(), agendaPost, 3)
			answers = append(answers, leanRights(t, err))
			service, _ = prepare()
			_, err = service.SchedulePost(t.Context(), agendaMutation(), scheduleInput())
			answers = append(answers, leanRights(t, err))

			_, store := prepare()
			store.schedules[agendaPost] = &domain.PostSchedule{PostID: agendaPost, PublishAt: agendaNow,
				ApprovedRevision: 3, State: domain.ScheduleWaiting, Format: domain.FormatNews, AuditRef: "audit"}
			publisher := forumapp.ScheduledPublisher{Store: leanAgenda{store}, DB: leanDB{},
				Clock: func() time.Time { return agendaNow }}
			if _, err := publisher.PublishDue(t.Context()); err != nil {
				t.Fatal(err)
			}
			answers = append(answers, store.posts[agendaPost].PublicationState == domain.StatePublished)
		}
		for _, other := range answers[1:] {
			if other != answers[0] {
				t.Errorf("%+v: the ways to publish differ: %v", c, answers)
			}
		}
		return answers[0]
	})
}

func TestLeanCommunityEditRights(t *testing.T) {
	type in struct {
		Kind                domain.PostKind
		Title, Introduction bool
		NewTitle            bool `json:"new_title"`
		Edit                string
	}
	leancontract.Replay(t, "community/forum-edit-rights", func(c in) bool {
		service, store, _ := agendaService(t)
		source, post := store.sources["source"], store.posts[agendaPost]
		source.TitleAllowed, source.ExcerptAllowed = c.Title, c.Introduction
		post.Kind, post.SourcePublishedAt, post.Excerpt = c.Kind, &agendaNow, "Introduction"
		post.PublicationState = domain.StatePublished
		edit := forumapp.EditPostInput{ID: agendaPost, Title: post.Title, Excerpt: post.Excerpt, Body: "text",
			Category: "FUELS", ExpectedRevision: 3}
		if c.NewTitle {
			edit.Title = "New title"
		}
		switch c.Edit {
		case "new":
			edit.Excerpt = "New introduction"
		case "removed":
			edit.Excerpt = ""
		}
		_, err := service.EditPost(t.Context(), agendaMutation(), edit)
		return leanRights(t, err)
	})
}

// B-BR-FOR-06: what is kept of an editorial or a news item, and whether it may be approved like that.
func TestLeanCommunityWritten(t *testing.T) {
	type in struct {
		Kind                      domain.PostKind
		Title, Introduction, Body string
	}
	type out struct {
		Title        string `json:"title"`
		Introduction string `json:"introduction"`
		Body         string `json:"body"`
		Ready        bool   `json:"ready"`
	}
	leancontract.Replay(t, "community/forum-written", func(c in) *out {
		service, store, _ := agendaService(t)
		store.sources["source"].TitleAllowed, store.sources["source"].ExcerptAllowed = true, true
		post := store.posts[agendaPost]
		post.Kind, post.SourcePublishedAt = c.Kind, &agendaNow
		kept, err := service.EditPost(t.Context(), agendaMutation(), forumapp.EditPostInput{ID: agendaPost,
			Title: c.Title, Excerpt: c.Introduction, Body: c.Body, Category: "FUELS", ExpectedRevision: 3})
		if err != nil {
			return nil
		}
		answer := out{Title: kept.Title, Introduction: kept.Excerpt, Body: kept.BodyText}
		post = store.posts[agendaPost]
		post.Title, post.Excerpt, post.BodyText, post.Revision = kept.Title, kept.Excerpt, kept.BodyText, 4
		_, err = service.PublishPost(t.Context(), agendaMutation(), agendaPost, 4)
		if err != nil && !errors.Is(err, domain.ErrBodyEmpty) {
			t.Fatal(err)
		}
		answer.Ready = err == nil
		return &answer
	})
}
