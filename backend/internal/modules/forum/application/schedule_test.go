package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	forumapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
	"github.com/jackc/pgx/v5"
)

func (m *mockAdminStore) SaveScheduleTx(_ context.Context, _ pgx.Tx, schedule domain.PostSchedule) error {
	m.schedules[schedule.PostID] = &schedule
	return nil
}

func (m *mockAdminStore) DeleteOpenScheduleTx(_ context.Context, _ pgx.Tx, id string) (bool, error) {
	schedule, ok := m.schedules[id]
	if !ok || schedule.State == domain.SchedulePublished {
		return false, nil
	}
	delete(m.schedules, id)
	return true, nil
}

func (m *mockAdminStore) CountOpenSchedulesTx(context.Context, pgx.Tx, string) (int, error) {
	return m.openSchedules, nil
}

func (m *mockAdminStore) ListAgenda(context.Context, bool, int) ([]forumapp.AgendaEntry, error) {
	return nil, nil
}

func (m *mockAdminStore) FinishScheduleTx(_ context.Context, _ pgx.Tx, id string, state domain.ScheduleState, code string, _ time.Time) error {
	if schedule, ok := m.schedules[id]; ok && schedule.State != domain.SchedulePublished {
		schedule.State, schedule.FailureCode = state, code
	}
	return nil
}

const agendaPost = "44444444-4444-4444-8444-444444444444"

var agendaNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func agendaService(t *testing.T) (*forumapp.AdminService, *mockAdminStore, *mockRunner) {
	t.Helper()
	store, runner := newMockAdminStore(), &mockRunner{}
	store.sources["source"] = &domain.Source{ID: "source", RightsStatus: domain.RightsApproved, PublicationEnabled: true}
	store.posts[agendaPost] = &domain.Post{
		ID: agendaPost, Kind: domain.KindEditorial, Category: domain.CategoryFuels, Title: "Preço", BodyText: "texto reservado",
		SourceID: "source", PublicationState: domain.StateDraft, Visibility: domain.VisibilityVisible, Revision: 3,
	}
	cfg := domain.DefaultConfig()
	cfg.AdminEnabled = true
	return &forumapp.AdminService{Store: store, Runner: runner, Config: cfg, Clock: func() time.Time { return agendaNow }}, store, runner
}

func agendaMutation() adminapp.Mutation {
	return adminapp.Mutation{Reason: "agenda do fórum", Key: "33333333-3333-4333-8333-333333333333"}
}

func scheduleInput() forumapp.SchedulePostInput {
	return forumapp.SchedulePostInput{ID: agendaPost, ExpectedRevision: 3, PublishAt: agendaNow.Add(time.Hour), Format: "REPORT"}
}

func TestSchedulePostApprovesOneRevisionAndIsAudited(t *testing.T) {
	service, store, runner := agendaService(t)
	entry, err := service.SchedulePost(context.Background(), agendaMutation(), scheduleInput())
	if err != nil {
		t.Fatal(err)
	}
	saved := store.schedules[agendaPost]
	if saved == nil || saved.ApprovedRevision != 3 || saved.State != domain.ScheduleWaiting || saved.AuditRef != agendaMutation().Key {
		t.Fatalf("saved schedule: %+v", saved)
	}
	if entry.PostID != agendaPost || !entry.PublishAt.Equal(agendaNow.Add(time.Hour)) || entry.Format != domain.FormatReport {
		t.Fatalf("entry: %+v", entry)
	}
	if store.posts[agendaPost].PublicationState != domain.StateDraft || len(store.changes) != 0 {
		t.Fatal("scheduling must not publish")
	}
	if len(runner.lastEvents) != 1 || runner.lastEvents[0].Action != "admin.forum.post.schedule" || strings.Contains(string(runner.lastEvents[0].After), "reservado") {
		t.Fatalf("audit: %+v", runner.lastEvents)
	}
}

func TestSchedulePostRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*forumapp.AdminService, *mockAdminStore, *forumapp.SchedulePostInput)
		want   error
	}{
		"another revision": {func(_ *forumapp.AdminService, _ *mockAdminStore, in *forumapp.SchedulePostInput) {
			in.ExpectedRevision = 2
		}, domain.ErrRevisionMismatch},
		"a past date": {func(_ *forumapp.AdminService, _ *mockAdminStore, in *forumapp.SchedulePostInput) {
			in.PublishAt = agendaNow
		}, domain.ErrInvalidSchedule},
		"unknown format": {func(_ *forumapp.AdminService, _ *mockAdminStore, in *forumapp.SchedulePostInput) { in.Format = "VIDEO" }, domain.ErrInvalidSchedule},
		"missing post":   {func(_ *forumapp.AdminService, _ *mockAdminStore, in *forumapp.SchedulePostInput) { in.ID = "none" }, domain.ErrPostNotFound},
		"published post": {func(_ *forumapp.AdminService, s *mockAdminStore, _ *forumapp.SchedulePostInput) {
			s.posts[agendaPost].PublicationState = domain.StatePublished
		}, domain.ErrInvalidTransition},
		"topic of a person": {func(_ *forumapp.AdminService, s *mockAdminStore, _ *forumapp.SchedulePostInput) {
			s.posts[agendaPost].Kind = domain.KindTopic
		}, domain.ErrInvalidPostKind},
		"source without rights": {func(_ *forumapp.AdminService, s *mockAdminStore, _ *forumapp.SchedulePostInput) {
			s.sources["source"].RightsStatus = domain.RightsPending
		}, domain.ErrMissingRights},
		"full agenda": {func(_ *forumapp.AdminService, s *mockAdminStore, _ *forumapp.SchedulePostInput) {
			s.openSchedules = domain.MaxWaitingSchedules
		}, domain.ErrAgendaFull},
		"forum administration off": {func(service *forumapp.AdminService, _ *mockAdminStore, _ *forumapp.SchedulePostInput) {
			service.Config.AdminEnabled = false
		}, domain.ErrForumDisabled},
	} {
		service, store, _ := agendaService(t)
		in := scheduleInput()
		tc.change(service, store, &in)
		if _, err := service.SchedulePost(context.Background(), agendaMutation(), in); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
		if len(store.schedules) != 0 {
			t.Errorf("%s: a refused request left a schedule", name)
		}
	}
}

func TestUnscheduleKeepsTheDraft(t *testing.T) {
	service, store, _ := agendaService(t)
	ctx := context.Background()
	if err := service.UnschedulePost(ctx, agendaMutation(), agendaPost); !errors.Is(err, domain.ErrScheduleNotFound) {
		t.Fatalf("nothing to cancel: %v", err)
	}
	if _, err := service.SchedulePost(ctx, agendaMutation(), scheduleInput()); err != nil {
		t.Fatal(err)
	}
	if err := service.UnschedulePost(ctx, agendaMutation(), agendaPost); err != nil {
		t.Fatal(err)
	}
	if len(store.schedules) != 0 || store.posts[agendaPost].PublicationState != domain.StateDraft {
		t.Fatal("cancelling must remove only the date")
	}
}

func TestManualDecisionEndsTheSchedule(t *testing.T) {
	ctx := context.Background()
	service, store, _ := agendaService(t)
	if _, err := service.SchedulePost(ctx, agendaMutation(), scheduleInput()); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PublishPost(ctx, agendaMutation(), agendaPost, 3); err != nil {
		t.Fatal(err)
	}
	if store.schedules[agendaPost].State != domain.SchedulePublished || store.changes[0].ActorKind != "ADMIN" {
		t.Fatalf("published by hand: %+v %+v", store.schedules[agendaPost], store.changes)
	}

	service, store, _ = agendaService(t)
	if _, err := service.SchedulePost(ctx, agendaMutation(), scheduleInput()); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RejectPost(ctx, agendaMutation(), agendaPost, 3); err != nil {
		t.Fatal(err)
	}
	if len(store.schedules) != 0 {
		t.Fatal("a rejected post keeps no date")
	}
}

// A source that cannot be read is an outage. Telling it apart matters at the
// date: a missing right ends the schedule, an outage tries again.
func TestPublishPostReportsAnUnreadableSourceAsAnOutage(t *testing.T) {
	service, store, _ := agendaService(t)
	outage := errors.New("connection reset")
	service.Store = sourceOutage{store, outage}
	if _, err := service.PublishPost(context.Background(), agendaMutation(), agendaPost, 3); !errors.Is(err, outage) || errors.Is(err, domain.ErrMissingSource) {
		t.Fatalf("got %v", err)
	}
}

type sourceOutage struct {
	*mockAdminStore
	err error
}

func (s sourceOutage) GetSourceTx(context.Context, pgx.Tx, string) (*domain.Source, error) {
	return nil, s.err
}

func TestAgendaAnswerNeverCarriesTheText(t *testing.T) {
	raw, err := json.Marshal(forumapp.AgendaEntry{})
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"body", "excerpt", "author", "audit"} {
		if strings.Contains(string(raw), private) {
			t.Errorf("agenda entry exposes %q: %s", private, raw)
		}
	}
}

// B-BR-FOR-03: title and introduction of a publisher have their own decision.
// The words of an EDITORIAL are ours, so only the source decision counts there.
func TestNewsNeedsTheRightOfEachPart(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		kind           domain.PostKind
		title, excerpt bool
		introduction   string
		want           error
	}{
		"both allowed":                    {domain.KindNews, true, true, "Resumo do veículo", nil},
		"title refused":                   {domain.KindNews, false, true, "", domain.ErrMissingRights},
		"introduction refused":            {domain.KindNews, true, false, "Resumo do veículo", domain.ErrMissingRights},
		"introduction refused and absent": {domain.KindNews, true, false, "", nil},
		"editorial of ours":               {domain.KindEditorial, false, false, "Introdução nossa", nil},
	} {
		prepare := func() (*forumapp.AdminService, *mockAdminStore) {
			service, store, _ := agendaService(t)
			store.sources["source"].TitleAllowed, store.sources["source"].ExcerptAllowed = tc.title, tc.excerpt
			post := store.posts[agendaPost]
			post.Kind, post.Excerpt, post.SourcePublishedAt = tc.kind, tc.introduction, &agendaNow
			return service, store
		}
		service, store := prepare()
		if _, err := service.PublishPost(ctx, agendaMutation(), agendaPost, 3); !errors.Is(err, tc.want) {
			t.Errorf("%s: publish got %v, want %v", name, err, tc.want)
		}
		if published := store.posts[agendaPost].PublicationState == domain.StatePublished; published != (tc.want == nil) {
			t.Errorf("%s: published=%t", name, published)
		}
		service, _ = prepare()
		if _, err := service.SchedulePost(ctx, agendaMutation(), scheduleInput()); !errors.Is(err, tc.want) {
			t.Errorf("%s: schedule got %v, want %v", name, err, tc.want)
		}
	}

	// An edit of a published item cannot bring in what the source refuses.
	service, store, _ := agendaService(t)
	store.sources["source"].TitleAllowed = true
	post := store.posts[agendaPost]
	post.Kind, post.SourcePublishedAt = domain.KindNews, &agendaNow
	if _, err := service.PublishPost(ctx, agendaMutation(), agendaPost, 3); err != nil {
		t.Fatal(err)
	}
	edit := forumapp.EditPostInput{ID: agendaPost, Title: "Preço", Excerpt: "Resumo do veículo", Body: "texto", Category: "FUELS", ExpectedRevision: 4}
	if _, err := service.EditPost(ctx, agendaMutation(), edit); !errors.Is(err, domain.ErrMissingRights) {
		t.Errorf("an edit published a refused introduction: %v", err)
	}
	edit.Excerpt, edit.Title = "", "Título do veículo"
	store.sources["source"].TitleAllowed = false
	if _, err := service.EditPost(ctx, agendaMutation(), edit); !errors.Is(err, domain.ErrMissingRights) {
		t.Errorf("an edit published a refused title: %v", err)
	}
	edit.Title = "Preço"
	if _, err := service.EditPost(ctx, agendaMutation(), edit); err != nil {
		t.Errorf("a plain edit was refused: %v", err)
	}
}

// B-BR-FOR-06: a draft may still be without text. Nobody approves it so.
func TestEditorialWithoutTextIsNotApproved(t *testing.T) {
	ctx := context.Background()
	for _, body := range []string{"", " \n\t "} {
		service, store, _ := agendaService(t)
		store.posts[agendaPost].BodyText = body
		if _, err := service.SchedulePost(ctx, agendaMutation(), scheduleInput()); !errors.Is(err, domain.ErrBodyEmpty) || len(store.schedules) != 0 {
			t.Errorf("scheduled without text: %v", err)
		}
		if _, err := service.PublishPost(ctx, agendaMutation(), agendaPost, 3); !errors.Is(err, domain.ErrBodyEmpty) || store.posts[agendaPost].PublicationState != domain.StateDraft {
			t.Errorf("published without text: %v", err)
		}
	}
	service, _, _ := agendaService(t)
	if _, err := service.PublishPost(ctx, agendaMutation(), agendaPost, 3); err != nil {
		t.Fatal(err)
	}
	blank := forumapp.EditPostInput{ID: agendaPost, Title: "Preço", Body: " ", Category: "FUELS", ExpectedRevision: 4}
	if _, err := service.EditPost(ctx, agendaMutation(), blank); !errors.Is(err, domain.ErrBodyEmpty) {
		t.Errorf("an edit emptied a published editorial: %v", err)
	}
	// A news item and a bulletin need no text of ours.
	service, store, _ := agendaService(t)
	store.sources["source"].TitleAllowed = true
	post := store.posts[agendaPost]
	post.Kind, post.BodyText, post.SourcePublishedAt = domain.KindNews, "", &agendaNow
	if _, err := service.PublishPost(ctx, agendaMutation(), agendaPost, 3); err != nil {
		t.Errorf("a news item without text was refused: %v", err)
	}
}

// B-BR-FOR-06: a post scheduled before the rule of the text keeps its date.
func TestScheduleOlderThanTheTextRuleIsPublished(t *testing.T) {
	_, store, _ := agendaService(t)
	store.posts[agendaPost].BodyText = ""
	store.schedules[agendaPost] = &domain.PostSchedule{PostID: agendaPost, PublishAt: agendaNow, ApprovedRevision: 3,
		State: domain.ScheduleWaiting, Format: domain.FormatNews, AuditRef: "audit"}
	worker := forumapp.ScheduledPublisher{Store: leanAgenda{store}, DB: leanDB{}, Clock: func() time.Time { return agendaNow }}
	if report, err := worker.PublishDue(t.Context()); err != nil || report.Published != 1 || len(report.Refused) != 0 {
		t.Fatalf("report %+v, %v", report, err)
	}
	if got := store.posts[agendaPost]; got.PublicationState != domain.StatePublished || got.FirstPublishedAt == nil || !got.FirstPublishedAt.Equal(agendaNow) {
		t.Fatalf("published post: %+v", got)
	}
}

// B-BR-FOR-06: the text is stored as it was written, without the outer spaces.
func TestDraftKeepsItsTextAsWritten(t *testing.T) {
	service, store, _ := agendaService(t)
	service.NewID = func() (string, error) { return "55555555-5555-4555-8555-555555555555", nil }
	const text = "Primeira linha\nsegunda linha\n\n- **item** <b>x</b> [link](https://example.com) @nome"
	post, err := service.CreateDraft(t.Context(), agendaMutation(), forumapp.CreateDraftInput{Kind: "EDITORIAL", Category: "FUELS",
		Title: " <i>Preço</i> ", Excerpt: " \n ", Body: "\n" + text + " \n", SourceID: "source"})
	if err != nil {
		t.Fatal(err)
	}
	if got := store.posts[post.ID]; got.Title != "<i>Preço</i>" || got.Excerpt != "" || got.BodyText != text {
		t.Fatalf("stored text: %q %q %q", got.Title, got.Excerpt, got.BodyText)
	}
	// A draft may still have no text, and an edit may take it away.
	edit := forumapp.EditPostInput{ID: agendaPost, Title: "Preço", Body: " ", Category: "FUELS", ExpectedRevision: 3}
	if _, err := service.EditPost(t.Context(), agendaMutation(), edit); err != nil || store.posts[agendaPost].BodyText != "" {
		t.Fatalf("a draft was not emptied: %v", err)
	}
}

// B-BR-FOR-12: a news link of another address is never approved, scheduled or published.
func TestNewsNeedsALinkOfItsSource(t *testing.T) {
	for link, want := range map[string]error{
		"":                            nil,
		"https://news.invalid/a":      nil,
		"https://evil.test/a":         domain.ErrMissingRights,
		"https://news.invalid/a#part": domain.ErrMissingRights,
	} {
		prepare := func() (*forumapp.AdminService, *mockAdminStore) {
			service, store, _ := agendaService(t)
			store.sources["source"].TitleAllowed, store.sources["source"].OriginURL = true, "https://news.invalid"
			post := store.posts[agendaPost]
			post.Kind, post.SourcePublishedAt, post.CanonicalURL = domain.KindNews, &agendaNow, link
			return service, store
		}
		service, store := prepare()
		if _, err := service.PublishPost(t.Context(), agendaMutation(), agendaPost, 3); !errors.Is(err, want) || (want == nil) != (store.posts[agendaPost].PublicationState == domain.StatePublished) {
			t.Errorf("%q: publish got %v, want %v", link, err, want)
		}
		service, store = prepare()
		if _, err := service.SchedulePost(t.Context(), agendaMutation(), scheduleInput()); !errors.Is(err, want) || (want == nil) != (len(store.schedules) == 1) {
			t.Errorf("%q: schedule got %v, want %v", link, err, want)
		}
	}
	// The address of a post of ours is not a news link.
	service, store, _ := agendaService(t)
	store.posts[agendaPost].CanonicalURL = "https://elsewhere.invalid/a"
	if _, err := service.PublishPost(t.Context(), agendaMutation(), agendaPost, 3); err != nil {
		t.Errorf("an editorial was refused: %v", err)
	}
}
