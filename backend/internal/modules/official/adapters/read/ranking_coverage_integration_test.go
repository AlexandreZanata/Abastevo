//go:build integration

package read

import (
	"context"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// queryCounter counts executed statements by their sqlc name.
type queryCounter struct {
	mu    sync.Mutex
	names map[string]int
}

func (c *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if rest, ok := strings.CutPrefix(data.SQL, "-- name: "); ok {
		name, _, _ := strings.Cut(rest, " ")
		c.mu.Lock()
		c.names[name]++
		c.mu.Unlock()
	}
	return ctx
}

func (c *queryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// take returns the counts since the last call.
func (c *queryCounter) take() (coverage, pages int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for name, n := range c.names {
		switch name {
		case "RankingStationObservations", "RankingStationObservationsIn":
			pages += n
		case "CurrentRankingRevision", "LatestRankingRevision":
		default:
			coverage += n
		}
	}
	c.names = map[string]int{}
	return coverage, pages
}

func countedPool(t *testing.T, pool *pgxpool.Pool) (*pgxpool.Pool, *queryCounter) {
	t.Helper()
	counter := &queryCounter{names: map[string]int{}}
	config := pool.Config()
	config.ConnConfig.Tracer = counter
	counted, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(counted.Close)
	return counted, counter
}

// seedNationalWeek publishes a survey week over many cities, with ties, a
// repeated visit per station and stations without a known city.
func (f *rankingFixture) seedNationalWeek(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `
		INSERT INTO directory_stations (id, display_name, state, municipality_code)
		SELECT gen_random_uuid(), 'Synthetic coverage ' || n,
		       CASE WHEN n % 11 = 0 THEN NULL ELSE (ARRAY['SP','RJ','MG'])[1 + n % 3] END,
		       CASE WHEN n % 13 = 0 THEN NULL ELSE (3000000 + n % 17)::text END
		FROM generate_series(1, 120) n`); err != nil {
		t.Fatal(err)
	}
	ids, err := f.pool.Query(ctx, `SELECT id::text FROM directory_stations ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	found, err := pgx.CollectRows(ids, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	f.stations = map[string]string{}
	rng := rand.New(rand.NewPCG(3, 5))
	rows := []domain.PriceRow{}
	for i, id := range found {
		f.stations[fmt.Sprint(i)] = id
		for visit := range 1 + rng.IntN(2) {
			product := "GASOLINE_REGULAR"
			if rng.IntN(5) == 0 {
				product = "ETHANOL"
			}
			rows = append(rows, f.row(t, fmt.Sprint(i), product, "L", 5000+int64(rng.IntN(8))*50, fmt.Sprintf("2025-01-%02d", 7+visit), len(rows)+1))
		}
	}
	f.publish(t, "sha256:coverage", rows)
}

// Everything but the station page is the same for every cursor, limit and
// sort, so paging one week must not repeat the national aggregation.
func TestRankingPagesShareOneCoverageLoad(t *testing.T) {
	f := freshRankingFixture(t)
	f.seedNationalWeek(t)
	pool, counter := countedPool(t, f.pool)
	ctx := context.Background()
	for _, geography := range []application.RankingGeography{
		{Level: "COUNTRY", Country: "BR"},
		{Level: "STATE", Country: "BR", UF: "SP"},
	} {
		t.Run(geography.Level, func(t *testing.T) {
			cached, plain := cachedRankingReader(pool), NewReader(f.pool)
			counter.take()
			requests := 0
			for _, metric := range []struct{ kind, group string }{{"OBSERVATION_PRICE", "STATION"}, {"AREA_MEAN", "MUNICIPALITY"}, {"AREA_MEAN", "STATE"}} {
				for _, sort := range []string{"ASC", "DESC"} {
					for _, limit := range []int{7, 40} {
						q := rankingQuery(metric.kind, metric.group, sort, geography, limit)
						for {
							want, err := application.RankPrices(ctx, plain, q)
							if err != nil {
								t.Fatal(err)
							}
							got, err := application.RankPrices(ctx, cached, q)
							if err != nil {
								t.Fatal(err)
							}
							requests++
							if !reflect.DeepEqual(want, got) {
								t.Fatalf("request %d\nuncached %+v\ncached   %+v", requests, want, got)
							}
							if want.Next == nil {
								break
							}
							q.After = want.Next
						}
					}
				}
			}
			coverage, pages := counter.take()
			first := 4
			if geography.Level == "STATE" {
				first = 3
			}
			if requests < 20 || pages == 0 || coverage != first {
				t.Fatalf("%d requests ran %d coverage queries and %d page queries, want %d coverage queries", requests, coverage, pages, first)
			}
		})
	}
}

// One reader serves every product and place, so none may answer for another.
func TestRankingCoverageStaysWithItsProductAndPlace(t *testing.T) {
	f := freshRankingFixture(t)
	f.seedNationalWeek(t)
	cached, plain := cachedRankingReader(f.pool), NewReader(f.pool)
	ctx := context.Background()
	for range 2 { // the second round answers from the cache
		for _, fuel := range []string{"GASOLINE_REGULAR", "ETHANOL"} {
			for _, geography := range []application.RankingGeography{
				{Level: "COUNTRY", Country: "BR"}, {Level: "STATE", Country: "BR", UF: "SP"}, {Level: "STATE", Country: "BR", UF: "RJ"},
			} {
				q := rankingQuery("AREA_MEAN", "MUNICIPALITY", "ASC", geography, 100)
				q.Product.Fuel = fuel
				want, err := application.RankPrices(ctx, plain, q)
				if err != nil {
					t.Fatal(err)
				}
				got, err := application.RankPrices(ctx, cached, q)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(want, got) {
					t.Fatalf("%s %s %s\nuncached %+v\ncached   %+v", fuel, geography.Level, geography.UF, want, got)
				}
			}
		}
	}
}

// A burst on a cold week costs one load, and the reader that started it may
// leave without failing the others.
func TestRankingCoverageLoadIsShared(t *testing.T) {
	f := freshRankingFixture(t)
	f.seedNationalWeek(t)
	pool, counter := countedPool(t, f.pool)
	reader := cachedRankingReader(pool)
	country := application.RankingGeography{Level: "COUNTRY", Country: "BR"}
	ctx := context.Background()
	counter.take()
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			if _, err := application.RankPrices(ctx, reader, rankingQuery("AREA_MEAN", "STATE", "ASC", country, 10)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if coverage, _ := counter.take(); coverage != 4 {
		t.Fatalf("a burst ran %d coverage queries, want 4", coverage)
	}
}

// A corrected week has a new revision, so it never reads the old coverage.
func TestRankingCoverageFollowsTheRevision(t *testing.T) {
	f := freshRankingFixture(t)
	reader := cachedRankingReader(f.pool)
	ctx := context.Background()
	q := rankingQuery("AREA_MEAN", "MUNICIPALITY", "ASC", application.RankingGeography{Level: "COUNTRY", Country: "BR"}, 10)
	for i, amount := range []int64{5999, 5800} {
		f.publish(t, fmt.Sprintf("sha256:coverage-%d", i), []domain.PriceRow{f.row(t, "a", "GASOLINE_REGULAR", "L", amount, "2025-01-08", i+1)})
		result, err := application.RankPrices(ctx, reader, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Areas) != 1 || result.Areas[0].MinMilliBrl != amount {
			t.Fatalf("revision %d: %+v", i, result.Areas)
		}
	}
}

func cachedRankingReader(pool *pgxpool.Pool) *Reader {
	return NewReader(pool).CacheRankingCoverage(8, time.Minute)
}
