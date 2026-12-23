package adapters

import (
	"context"
	"errors"
	"fmt"
	"time"

	forumsql "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/forum"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func instant(at time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: at, Valid: true} }

// SaveScheduleTx gives a post its date, or replaces the date it had.
func (s *Store) SaveScheduleTx(ctx context.Context, tx pgx.Tx, schedule domain.PostSchedule) error {
	id, err := mustUUID(schedule.PostID)
	if err != nil {
		return domain.ErrPostNotFound
	}
	if err := s.queries.WithTx(tx).UpsertPostSchedule(ctx, forumsql.UpsertPostScheduleParams{
		PostID: id, PublishAt: instant(schedule.PublishAt), ApprovedRevision: int32(schedule.ApprovedRevision),
		Format: string(schedule.Format), AdminAuditRef: schedule.AuditRef, Now: instant(schedule.UpdatedAt),
	}); err != nil {
		return fmt.Errorf("forum: save schedule: %w", err)
	}
	return nil
}

// GetScheduleForUpdateTx reads and locks the date of a post.
func (s *Store) GetScheduleForUpdateTx(ctx context.Context, tx pgx.Tx, postID string) (*domain.PostSchedule, error) {
	id, err := mustUUID(postID)
	if err != nil {
		return nil, domain.ErrPostNotFound
	}
	row, err := s.queries.WithTx(tx).GetPostScheduleForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrScheduleNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("forum: get schedule: %w", err)
	}
	return &domain.PostSchedule{
		PostID: postID, PublishAt: row.PublishAt.Time, ApprovedRevision: int(row.ApprovedRevision),
		Format: domain.ScheduleFormat(row.Format), State: domain.ScheduleState(row.State),
		FailureCode: row.FailureCode.String, AuditRef: row.AdminAuditRef, UpdatedAt: row.UpdatedAt.Time,
	}, nil
}

// DeleteOpenScheduleTx removes a date that did not become a publication.
func (s *Store) DeleteOpenScheduleTx(ctx context.Context, tx pgx.Tx, postID string) (bool, error) {
	id, err := mustUUID(postID)
	if err != nil {
		return false, domain.ErrPostNotFound
	}
	rows, err := s.queries.WithTx(tx).DeleteOpenPostSchedule(ctx, id)
	if err != nil {
		return false, fmt.Errorf("forum: delete schedule: %w", err)
	}
	return rows > 0, nil
}

// FinishScheduleTx records how the date ended. A post without one is fine:
// most posts are published by hand.
func (s *Store) FinishScheduleTx(ctx context.Context, tx pgx.Tx, postID string, state domain.ScheduleState, failureCode string, now time.Time) error {
	id, err := mustUUID(postID)
	if err != nil {
		return domain.ErrPostNotFound
	}
	if _, err := s.queries.WithTx(tx).FinishPostSchedule(ctx, forumsql.FinishPostScheduleParams{
		PostID: id, State: string(state), FailureCode: pgtype.Text{String: failureCode, Valid: failureCode != ""}, Now: instant(now),
	}); err != nil {
		return fmt.Errorf("forum: finish schedule: %w", err)
	}
	return nil
}

// CountOpenSchedulesTx counts the posts of the agenda, without the given one.
func (s *Store) CountOpenSchedulesTx(ctx context.Context, tx pgx.Tx, exceptPostID string) (int, error) {
	id, err := mustUUID(exceptPostID)
	if err != nil {
		return 0, domain.ErrPostNotFound
	}
	open, err := s.queries.WithTx(tx).CountOpenPostSchedules(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("forum: count schedules: %w", err)
	}
	return int(open), nil
}

// ListDueSchedules returns the posts whose date arrived, oldest first.
func (s *Store) ListDueSchedules(ctx context.Context, now time.Time, limit int) ([]string, error) {
	rows, err := s.queries.ListDuePostSchedules(ctx, forumsql.ListDuePostSchedulesParams{Now: instant(now), PageLimit: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("forum: list due schedules: %w", err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, uuidString(row))
	}
	return ids, nil
}

// ListAgenda reads the open posts in date order or the published ones, latest
// first.
func (s *Store) ListAgenda(ctx context.Context, published bool, limit int) ([]application.AgendaEntry, error) {
	rows, err := s.queries.ListPostSchedules(ctx, forumsql.ListPostSchedulesParams{Published: published, PageLimit: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("forum: list agenda: %w", err)
	}
	entries := make([]application.AgendaEntry, 0, len(rows))
	for _, row := range rows {
		entry := application.AgendaEntry{
			PostID: uuidString(row.PostID), Title: row.Title, Kind: domain.PostKind(row.Kind), Category: domain.Category(row.Category),
			LandingRoute: row.LandingRoute.String, Format: domain.ScheduleFormat(row.Format), PublishAt: row.PublishAt.Time.UTC(),
			State: domain.ScheduleState(row.State), FailureCode: row.FailureCode.String,
			ApprovedRevision: int(row.ApprovedRevision), Revision: int(row.Revision),
			PublicationState: domain.PublicationState(row.PublicationState), Visibility: domain.Visibility(row.Visibility),
		}
		if row.FirstPublishedAt.Valid {
			at := row.FirstPublishedAt.Time.UTC()
			entry.PublishedAt = &at
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// FeedRevision is the counter that every public change of the feed moves.
func (s *Store) FeedRevision(ctx context.Context) (int64, error) {
	row, err := s.queries.GetFeedRevision(ctx)
	if err != nil {
		return 0, fmt.Errorf("forum: read feed revision: %w", err)
	}
	return row.Revision, nil
}
