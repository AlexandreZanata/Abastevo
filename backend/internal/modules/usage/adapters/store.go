// Package adapters stores the usage counters in PostgreSQL.
package adapters

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/usage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const dayLayout = "2006-01-02"

// Store implements application.Store.
type Store struct {
	Pool *pgxpool.Pool
}

var _ application.Store = Store{}

func pgDay(day string) (pgtype.Date, error) {
	t, err := time.Parse(dayLayout, day)
	if err != nil {
		return pgtype.Date{}, fmt.Errorf("usage: invalid day: %w", err)
	}
	return pgtype.Date{Time: t, Valid: true}, nil
}

func dayOf(d pgtype.Date) string { return d.Time.Format(dayLayout) }

// Add adds every count in one transaction, in a fixed key order so two
// writers never wait on each other's rows in opposite orders.
func (s Store) Add(ctx context.Context, counts map[application.Key]int64, purgeBefore string) error {
	keys := make([]application.Key, 0, len(counts))
	for key, n := range counts {
		if n <= 0 || !key.Step.Valid() {
			return fmt.Errorf("usage: invalid count for %s %s", key.Day, key.Step)
		}
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Day != keys[j].Day {
			return keys[i].Day < keys[j].Day
		}
		return keys[i].Step < keys[j].Step
	})
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := usage.New(tx)
		for _, key := range keys {
			day, err := pgDay(key.Day)
			if err != nil {
				return err
			}
			if err := q.AddUsageCount(ctx, usage.AddUsageCountParams{Day: day, Step: string(key.Step), Count: counts[key]}); err != nil {
				return err
			}
		}
		if purgeBefore == "" {
			return nil
		}
		before, err := pgDay(purgeBefore)
		if err != nil {
			return err
		}
		if err := q.PurgePlayBefore(ctx, before); err != nil {
			return err
		}
		return q.PurgeUsageBefore(ctx, before)
	})
}

func window(from, to string) (pgtype.Date, pgtype.Date, error) {
	start, err := pgDay(from)
	if err != nil {
		return pgtype.Date{}, pgtype.Date{}, err
	}
	end, err := pgDay(to)
	return start, end, err
}

func (s Store) StepCounts(ctx context.Context, from, to string) (map[application.Key]int64, error) {
	start, end, err := window(from, to)
	if err != nil {
		return nil, err
	}
	rows, err := usage.New(s.Pool).UsageCounts(ctx, usage.UsageCountsParams{FromDay: start, ToDay: end})
	if err != nil {
		return nil, err
	}
	out := make(map[application.Key]int64, len(rows))
	for _, row := range rows {
		out[application.Key{Day: dayOf(row.Day), Step: domain.Step(row.Step)}] = row.Count
	}
	return out, nil
}

func (s Store) AccountsCreated(ctx context.Context, from, to string) (map[string]int64, error) {
	start, end, err := window(from, to)
	if err != nil {
		return nil, err
	}
	rows, err := usage.New(s.Pool).AccountsCreatedByDay(ctx, usage.AccountsCreatedByDayParams{FromDay: start, ToDay: end})
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, row := range rows {
		out[dayOf(row.Day)] = row.Accounts
	}
	return out, nil
}

func (s Store) ActivePaidAccounts(ctx context.Context, now time.Time) (int64, error) {
	return usage.New(s.Pool).ActivePaidAccounts(ctx, pgtype.Timestamptz{Time: now, Valid: true})
}
