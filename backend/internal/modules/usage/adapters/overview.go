package adapters

import (
	"context"
	"errors"
	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/usage"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
	"sort"
	"strings"
	"time"
)

func (s Store) Summary(ctx context.Context, start, end string) (app.Overview, map[string]int64, error) {
	a, b, err := window(start, end)
	if err != nil {
		return app.Overview{}, nil, err
	}
	q := db.New(s.Pool)
	data, err := q.OverviewStatus(ctx)
	if err != nil {
		return app.Overview{}, nil, err
	}
	// The alert and the metric count the dead jobs with this same question.
	_, dead, _, err := jobs.NewQueue(s.Pool).Backlog(ctx)
	if err != nil {
		return app.Overview{}, nil, err
	}
	rows, err := q.PlayDays(ctx, db.PlayDaysParams{StartDay: a, EndDay: b})
	if err != nil {
		return app.Overview{}, nil, err
	}
	installs := map[string]int64{}
	for _, row := range rows {
		installs[dayOf(row.Day)] = row.Installs
	}
	stat := s.Pool.Stat()
	return app.Overview{Accounts: data.AccountsTotal, Pauta: data.PautaActive, LastPlay: data.PlayLastDay,
		Health: app.Health{Database: true, PoolBusy: stat.AcquiredConns(), PoolTotal: stat.TotalConns(), SurveyEnd: data.SurveyEnd, Pending: data.PendingJobs, Failed: data.FailedJobs + dead}}, installs, nil
}

func (s Store) Import(ctx context.Context, rows map[string]int64, operator string, now time.Time) error {
	invalid := errors.New("invalid Play report")
	if len(rows) == 0 || len(rows) > domain.RetentionDays || len(operator) > 100 || strings.TrimSpace(operator) == "" {
		return invalid
	}
	dates := make([]string, 0, len(rows))
	end := domain.Day(now)
	for day, count := range rows {
		if count < 0 || count > 2147483647 || day > end || day < domain.AddDays(end, 1-domain.RetentionDays) {
			return invalid
		}
		dates = append(dates, day)
	}
	sort.Strings(dates)
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		for _, day := range dates {
			key, err := pgDay(day)
			if err != nil {
				return invalid
			}
			if err = q.ImportPlayDay(ctx, db.ImportPlayDayParams{Day: key, Installs: rows[day], OperatorID: operator}); err != nil {
				return err
			}
		}
		return nil
	})
}
