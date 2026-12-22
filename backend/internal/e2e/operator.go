package e2e

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

//go:embed seed.sql
var seed string

// Seeded facts that the journeys expect.
const (
	stationOne = "a0000000-0000-4000-8000-000000000001"
	cityCuiaba = "5103403"
	// currentRevision is the survey that ended nine days ago.
	currentRevision = "c0000000-0000-4000-8000-000000000005"
)

func stationID(n int) string { return fmt.Sprintf("a0000000-0000-4000-8000-%012d", n) }

// Today is the calendar date in Brasília, as the product counts days.
func Today() time.Time {
	y, m, d := time.Now().In(time.FixedZone("BRT", -3*60*60)).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// daysAgo formats a seeded date.
func daysAgo(days int) string { return Today().AddDate(0, 0, -days).Format(time.DateOnly) }

// Operator does the work that people and imports do beside the API, on the
// database of the run. It needs the owner login of a disposable database.
type Operator struct{ Pool *pgxpool.Pool }

// Seed fills a freshly migrated database. It refuses a database that already
// holds stations, so it can never write into a real directory.
func (o Operator) Seed(ctx context.Context) error {
	return pgx.BeginFunc(ctx, o.Pool, func(tx pgx.Tx) error {
		var used bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM directory_stations) OR EXISTS (SELECT 1 FROM accounts)").Scan(&used); err != nil {
			return err
		}
		if used {
			return errors.New("e2e: the journeys need a freshly migrated database of their own")
		}
		_, err := tx.Exec(ctx, strings.ReplaceAll(seed, "$today", "'"+Today().Format(time.DateOnly)+"'"))
		return err
	})
}

// RunJob queues one scheduled job now instead of at its next hour.
func (o Operator) RunJob(ctx context.Context, kind string) error {
	_, err := jobs.Enqueue(ctx, o.Pool, kind, []byte(`{"version":1,"period":"e2e"}`), fmt.Sprintf("e2e:%s:%d", kind, time.Now().UnixNano()), 3, time.Time{})
	return err
}
