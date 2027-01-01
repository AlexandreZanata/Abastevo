package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
	"github.com/jackc/pgx/v5"
)

// Bounds of one agenda answer and of one publication. A worker run takes every
// due post, so posts that keep failing never hide the later ones.
const (
	agendaPublishedLimit = 30
	publicationTimeout   = 5 * time.Second
)

// sourceReader reads the source on the connection of the transaction. With a
// second connection, publications that run together could each hold the last
// one of the pool and wait for each other.
type sourceReader interface {
	GetSourceTx(ctx context.Context, tx pgx.Tx, id string) (*domain.Source, error)
}

// publicationStore is what one publication writes, by hand or at its date.
type publicationStore interface {
	sourceReader
	GetPostForUpdateTx(ctx context.Context, tx pgx.Tx, id string) (*domain.Post, error)
	PublishEditorialTx(ctx context.Context, tx pgx.Tx, id string, publishedAt time.Time, seq int64) error
	SetPostVisibilityTx(ctx context.Context, tx pgx.Tx, id string, visibility domain.Visibility, updatedAt time.Time) error
	BumpFeedRevisionTx(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error)
	RecordForumChangeTx(ctx context.Context, tx pgx.Tx, rec domain.ChangeRecord) error
	FinishScheduleTx(ctx context.Context, tx pgx.Tx, postID string, state domain.ScheduleState, failureCode string, now time.Time) error
}

// ScheduleStore is the persistence port of the agenda (B-BR-FOR-20).
type ScheduleStore interface {
	SaveScheduleTx(ctx context.Context, tx pgx.Tx, schedule domain.PostSchedule) error
	DeleteOpenScheduleTx(ctx context.Context, tx pgx.Tx, postID string) (bool, error)
	CountOpenSchedulesTx(ctx context.Context, tx pgx.Tx, exceptPostID string) (int, error)
	ListAgenda(ctx context.Context, published bool, limit int) ([]AgendaEntry, error)
}

// AgendaEntry is one line of the agenda. The text of the post is not here.
type AgendaEntry struct {
	PostID           string                  `json:"post_id"`
	Title            string                  `json:"title"`
	Kind             domain.PostKind         `json:"kind"`
	Category         domain.Category         `json:"category"`
	LandingRoute     string                  `json:"landing_route"`
	Format           domain.ScheduleFormat   `json:"format"`
	PublishAt        time.Time               `json:"publish_at"`
	State            domain.ScheduleState    `json:"state"`
	FailureCode      string                  `json:"failure_code"`
	ApprovedRevision int                     `json:"approved_revision"`
	Revision         int                     `json:"revision"`
	PublicationState domain.PublicationState `json:"publication_state"`
	Visibility       domain.Visibility       `json:"visibility"`
	PublishedAt      *time.Time              `json:"published_at"`
}

// Agenda holds every waiting or refused post and the latest published ones.
type Agenda struct {
	Waiting   []AgendaEntry `json:"waiting"`
	Published []AgendaEntry `json:"published"`
	Limit     int           `json:"limit"`
}

// SchedulePostInput asks for the publication of one reviewed revision.
type SchedulePostInput struct {
	ID               string
	ExpectedRevision int
	PublishAt        time.Time
	Format           string
}

// ListAgenda reads the agenda in date order.
func (s *AdminService) ListAgenda(ctx context.Context) (Agenda, error) {
	if s == nil || s.Store == nil || !s.Config.AdminAllowed() {
		return Agenda{}, domain.ErrForumDisabled
	}
	waiting, err := s.Store.ListAgenda(ctx, false, domain.MaxWaitingSchedules)
	if err != nil {
		return Agenda{}, err
	}
	published, err := s.Store.ListAgenda(ctx, true, agendaPublishedLimit)
	if err != nil {
		return Agenda{}, err
	}
	return Agenda{Waiting: waiting, Published: published, Limit: domain.MaxWaitingSchedules}, nil
}

// SchedulePost approves one revision for a date, or moves it to another date.
func (s *AdminService) SchedulePost(ctx context.Context, m adminapp.Mutation, in SchedulePostInput) (*AgendaEntry, error) {
	if s == nil || s.Store == nil || s.Runner == nil || !s.Config.AdminAllowed() {
		return nil, domain.ErrForumDisabled
	}
	now := s.now()
	schedule := domain.PostSchedule{
		PostID: in.ID, PublishAt: in.PublishAt.UTC(), ApprovedRevision: in.ExpectedRevision,
		Format: domain.ScheduleFormat(in.Format), State: domain.ScheduleWaiting, AuditRef: m.Key, UpdatedAt: now,
	}
	if err := schedule.Validate(now); err != nil {
		return nil, err
	}
	res, err := s.Runner.Mutate(ctx, m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		post, err := s.Store.GetPostForUpdateTx(ctx, tx, in.ID)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if post.Revision != in.ExpectedRevision {
			return adminapp.MutationResult{}, nil, domain.ErrRevisionMismatch
		}
		if err := post.CanSchedule(); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if err := post.CheckText(); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if err := checkSourceRights(ctx, tx, s.Store, post, now); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		open, err := s.Store.CountOpenSchedulesTx(ctx, tx, post.ID)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if open >= domain.MaxWaitingSchedules {
			return adminapp.MutationResult{}, nil, domain.ErrAgendaFull
		}
		if err := s.Store.SaveScheduleTx(ctx, tx, schedule); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		entry := AgendaEntry{
			PostID: post.ID, Title: post.Title, Kind: post.Kind, Category: post.Category,
			Format: schedule.Format, PublishAt: schedule.PublishAt, State: schedule.State,
			ApprovedRevision: schedule.ApprovedRevision, Revision: post.Revision,
			PublicationState: post.PublicationState, Visibility: post.Visibility,
		}
		if post.LandingRoute != nil {
			entry.LandingRoute = *post.LandingRoute
		}
		body, err := json.Marshal(entry)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		after, err := json.Marshal(map[string]any{"publish_at": schedule.PublishAt, "format": schedule.Format, "revision": schedule.ApprovedRevision})
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		return adminapp.MutationResult{Status: 200, Body: body}, []adminapp.AuditEvent{{
			Action: "admin.forum.post.schedule", TargetType: "forum_post", TargetID: post.ID, Reason: m.Reason, After: after,
		}}, nil
	})
	if err != nil {
		return nil, err
	}
	var entry AgendaEntry
	if err := json.Unmarshal(res.Body, &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// UnschedulePost takes the date away and keeps the draft.
func (s *AdminService) UnschedulePost(ctx context.Context, m adminapp.Mutation, id string) error {
	if s == nil || s.Store == nil || s.Runner == nil || !s.Config.AdminAllowed() {
		return domain.ErrForumDisabled
	}
	_, err := s.Runner.Mutate(ctx, m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		post, err := s.Store.GetPostForUpdateTx(ctx, tx, id)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		removed, err := s.Store.DeleteOpenScheduleTx(ctx, tx, post.ID)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if !removed {
			return adminapp.MutationResult{}, nil, domain.ErrScheduleNotFound
		}
		return adminapp.MutationResult{Status: 200, Body: []byte(`{"ok":true}`)}, []adminapp.AuditEvent{{
			Action: "admin.forum.post.unschedule", TargetType: "forum_post", TargetID: post.ID, Reason: m.Reason,
		}}, nil
	})
	return err
}

// ScheduledStore is what the worker needs to publish at the date.
type ScheduledStore interface {
	publicationStore
	ListDueSchedules(ctx context.Context, now time.Time, limit int) ([]string, error)
	GetScheduleForUpdateTx(ctx context.Context, tx pgx.Tx, postID string) (*domain.PostSchedule, error)
}

// TxBeginner opens one transaction for each post.
type TxBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// ScheduledPublisher publishes the posts whose date arrived (B-BR-FOR-20).
type ScheduledPublisher struct {
	Store ScheduledStore
	DB    TxBeginner
	Clock func() time.Time
}

// DueReport counts what one run did.
type DueReport struct {
	Published int
	Refused   map[string]string
}

// PublishDue handles every due post. Each one has its own transaction and time
// limit, so one that fails or waits for a lock never holds the others.
func (p ScheduledPublisher) PublishDue(ctx context.Context) (DueReport, error) {
	report := DueReport{Refused: map[string]string{}}
	ids, err := p.Store.ListDueSchedules(ctx, p.Clock().UTC(), domain.MaxWaitingSchedules)
	if err != nil {
		return report, err
	}
	var failures []error
	for _, id := range ids {
		published, refusal, err := p.publish(ctx, id)
		switch {
		case err != nil:
			failures = append(failures, fmt.Errorf("forum: scheduled post %s: %w", id, err))
		case refusal != "":
			report.Refused[id] = refusal
		case published:
			report.Published++
		}
	}
	return report, errors.Join(failures...)
}

func (p ScheduledPublisher) publish(ctx context.Context, id string) (published bool, refusal string, err error) {
	ctx, cancel := context.WithTimeout(ctx, publicationTimeout)
	defer cancel()
	tx, err := p.DB.Begin(ctx)
	if err != nil {
		return false, "", err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	post, err := p.Store.GetPostForUpdateTx(ctx, tx, id)
	if err != nil {
		return false, "", err
	}
	schedule, err := p.Store.GetScheduleForUpdateTx(ctx, tx, id)
	if errors.Is(err, domain.ErrScheduleNotFound) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	// Another worker, a new date or a cancellation may have come first.
	now := p.Clock().UTC()
	if schedule.State != domain.ScheduleWaiting || schedule.PublishAt.After(now) {
		return false, "", nil
	}
	err = publishTx(ctx, tx, p.Store, post, publication{
		revision: schedule.ApprovedRevision, actor: "SYSTEM", auditRef: schedule.AuditRef, reason: "editorial_schedule", at: now,
	})
	if err == nil {
		if err := tx.Commit(ctx); err != nil {
			return false, "", err
		}
		return true, "", nil
	}
	if !isRefusal(err) {
		return false, "", err
	}
	refusal = domain.VerdictCode(err)
	if err := p.Store.FinishScheduleTx(ctx, tx, id, domain.ScheduleFailed, refusal, now); err != nil {
		return false, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, "", err
	}
	return false, refusal, nil
}

// isRefusal separates a rule that a person must solve from an outage.
func isRefusal(err error) bool {
	for _, rule := range []error{domain.ErrRevisionMismatch, domain.ErrInvalidTransition, domain.ErrMissingSource, domain.ErrMissingRights} {
		if errors.Is(err, rule) {
			return true
		}
	}
	return false
}

// publication says who approved a revision and when it goes out.
type publication struct {
	revision                int
	actor, auditRef, reason string
	at                      time.Time
}

// publishTx makes the locked post public and ends its schedule. The caller
// holds the row lock of the post. Every refusal comes before the first write,
// and every post is locked before the feed, like the other commands do.
func publishTx(ctx context.Context, tx pgx.Tx, store publicationStore, post *domain.Post, by publication) error {
	if post.Revision != by.revision {
		return domain.ErrRevisionMismatch
	}
	if !domain.CanTransition(post.PublicationState, domain.StatePublished) {
		return domain.ErrInvalidTransition
	}
	if err := checkSourceRights(ctx, tx, store, post, by.at); err != nil {
		return err
	}
	if supersedes(post) {
		previous, err := store.GetPostForUpdateTx(ctx, tx, *post.SupersedesPostID)
		if err != nil {
			return err
		}
		if previous.Kind != domain.KindBulletin ||
			post.BulletinGroupKey == nil || previous.BulletinGroupKey == nil ||
			*post.BulletinGroupKey != *previous.BulletinGroupKey {
			return domain.ErrInvalidTransition
		}
	}
	seq, err := store.BumpFeedRevisionTx(ctx, tx, by.at)
	if err != nil {
		return err
	}
	if err := store.PublishEditorialTx(ctx, tx, post.ID, by.at, seq); err != nil {
		return err
	}
	if supersedes(post) {
		if err := store.SetPostVisibilityTx(ctx, tx, *post.SupersedesPostID, domain.VisibilityHidden, by.at); err != nil {
			return err
		}
	}
	if err := store.FinishScheduleTx(ctx, tx, post.ID, domain.SchedulePublished, "", by.at); err != nil {
		return err
	}
	prior := string(post.PublicationState)
	post.PublicationState = domain.StatePublished
	post.FirstPublicationSeq = seq
	post.FirstPublishedAt = &by.at
	post.LocalUpdatedAt = by.at
	post.Revision++
	return store.RecordForumChangeTx(ctx, tx, domain.ChangeRecord{
		TargetType: "POST", TargetID: post.ID, Revision: post.Revision, Action: "PUBLISH",
		ActorKind: by.actor, AdminAuditRef: &by.auditRef, PolicyVersion: 1, ReasonCode: by.reason,
		PriorState: &prior, NewState: string(domain.StatePublished), CreatedAt: by.at,
	})
}

func supersedes(post *domain.Post) bool {
	return post.Kind == domain.KindBulletin && post.SupersedesPostID != nil && *post.SupersedesPostID != ""
}

// checkSourceRights verifies the source of every source-backed kind. A news item
// carries words of the publisher, so title and introduction need their own
// permission too (B-BR-FOR-03). A source that could not be read is an outage,
// never a missing right.
func checkSourceRights(ctx context.Context, tx pgx.Tx, store sourceReader, post *domain.Post, now time.Time) error {
	if post.Kind == domain.KindTopic {
		return nil
	}
	src, err := store.GetSourceTx(ctx, tx, post.SourceID)
	if err != nil {
		return err
	}
	if src.RightsStatus != domain.RightsApproved || !src.PublicationEnabled || (src.ReviewExpiresAt != nil && src.ReviewExpiresAt.Before(now)) {
		return domain.ErrMissingRights
	}
	if post.Kind == domain.KindNews && (!src.TitleAllowed || post.Excerpt != "" && !src.ExcerptAllowed ||
		post.CanonicalURL != "" && !src.AllowsLink(post.CanonicalURL)) {
		return domain.ErrMissingRights
	}
	return nil
}
