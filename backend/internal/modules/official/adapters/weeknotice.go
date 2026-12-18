package adapters

import (
	"context"
	"errors"
	"time"

	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/official"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WeekNoticeClaimTTL is how long a claimed send blocks another worker; a
// claim older than this (a crash mid-send) is taken over.
const WeekNoticeClaimTTL = 10 * time.Minute

// WeekNoticeStore records new ANP week notices (B-BR-NOTIF-07).
type WeekNoticeStore struct {
	Pool *pgxpool.Pool
}

func pgTime(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}
func weekOf(start, end pgtype.Date) domain.Week { return domain.Week{Start: start.Time, End: end.Time} }

var noticeStates = map[domain.NoticeAction]string{
	domain.NoticeBaseline: "baseline",
	domain.NoticeSkip:     "skipped",
	domain.NoticeSend:     "sending",
}

// Claim decides what to do with the latest current published week and
// records it, serialized across workers. Only NoticeSend leaves a claimed
// row that the caller must settle with MarkSent or Release.
func (s WeekNoticeStore) Claim(ctx context.Context, now time.Time) (domain.Week, domain.NoticeAction, error) {
	var week domain.Week
	action := domain.NoticeNone
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := official.New(tx)
		if err := q.LockWeekNotices(ctx); err != nil {
			return err
		}
		latest, err := q.LatestCurrentPublishedWeek(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		week = weekOf(latest.SurveyStart, latest.SurveyEnd)
		existing, err := q.GetWeekNotice(ctx, latest.SurveyEnd)
		switch {
		case err == nil:
			// A failed or abandoned send is retried; settled weeks are done.
			claimed, err := q.ClaimWeekNotice(ctx, official.ClaimWeekNoticeParams{
				SurveyEnd: existing.SurveyEnd, Now: pgTime(now), StaleBefore: pgTime(now.Add(-WeekNoticeClaimTTL)),
			})
			if err != nil {
				return err
			}
			if claimed == 1 {
				action = domain.NoticeSend
			}
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		var recorded *domain.Week
		if newest, err := q.NewestWeekNotice(ctx); err == nil {
			w := weekOf(newest.SurveyStart, newest.SurveyEnd)
			recorded = &w
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		action = domain.DecideWeekNotice(week, recorded, now)
		state, ok := noticeStates[action]
		if !ok {
			return nil
		}
		params := official.InsertWeekNoticeParams{
			SurveyEnd: latest.SurveyEnd, SurveyStart: latest.SurveyStart, State: state, Now: pgTime(now),
		}
		if action == domain.NoticeSend {
			params.ClaimedAt = pgTime(now)
		}
		return q.InsertWeekNotice(ctx, params)
	})
	if err != nil {
		return domain.Week{}, domain.NoticeNone, err
	}
	return week, action, nil
}

// MarkSent settles a claimed week as announced.
func (s WeekNoticeStore) MarkSent(ctx context.Context, week domain.Week, now time.Time) error {
	_, err := official.New(s.Pool).MarkWeekNoticeSent(ctx, official.MarkWeekNoticeSentParams{SurveyEnd: pgDate(week.End), Now: pgTime(now)})
	return err
}

// Release returns a claimed week to pending after a failed send.
func (s WeekNoticeStore) Release(ctx context.Context, week domain.Week, now time.Time) error {
	_, err := official.New(s.Pool).ReleaseWeekNotice(ctx, official.ReleaseWeekNoticeParams{SurveyEnd: pgDate(week.End), Now: pgTime(now)})
	return err
}
