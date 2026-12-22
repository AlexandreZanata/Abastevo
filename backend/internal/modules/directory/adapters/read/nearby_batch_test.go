//go:build integration

package read

import (
	"context"
	"fmt"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	parent "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/domain"
)

type nearbyQueryCounter struct{ count atomic.Int32 }

func (c *nearbyQueryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.count.Add(1)
	return ctx
}

func (c *nearbyQueryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// TestNearbyEnrichmentHasConstantRoundTrips pins the Android budget for the
// transient nearby lookup: one page must cost a constant number of round
// trips, like Search, never one pair of lookups per row.
func TestNearbyEnrichmentHasConstantRoundTrips(t *testing.T) {
	pool := freshPool(t)
	ctx := context.Background()
	repo := parent.NewRepository(pool)
	for i := 0; i < 10; i++ {
		cnpj := fmt.Sprintf("%014d", 90000000000000+i)
		st, err := repo.ResolveCNPJ(ctx, cnpj, fmt.Sprintf("Posto Nearby %d", i), map[string]string{"municipio": "3550308"})
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		rev, err := repo.RecordLocation(ctx, domain.LocationRevision{
			StationID: st.ID,
			PointWKT:  fmt.Sprintf("POINT(-46.634%d -23.551%d)", i%10, i%10),
			Quality:   domain.QualityReviewed,
			Provider:  "review",
		})
		if err != nil {
			t.Fatalf("record: %v", err)
		}
		if _, err := repo.ProjectLocation(ctx, st.ID, rev.ID); err != nil {
			t.Fatalf("project: %v", err)
		}
		if _, err := pool.Exec(ctx, `UPDATE directory_stations SET state='SP', municipality_code='3550308' WHERE id=$1`, st.ID); err != nil {
			t.Fatal(err)
		}
	}
	counter := &nearbyQueryCounter{}
	cfg := pool.Config()
	cfg.ConnConfig.Tracer = counter
	cfg.MaxConns = 2
	counted, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer counted.Close()
	reader := NewReader(counted)
	counter.count.Store(0)
	items, _, err := reader.Nearby(ctx, application.NearbyFilter{Lat: -23.551, Lon: -46.634, RadiusM: 3000, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 10 {
		t.Fatalf("nearby rows = %d, want 10", len(items))
	}
	if n := counter.count.Load(); n > 2 {
		t.Errorf("nearby page: %d queries, want at most two", n)
	}
	for _, item := range items {
		detail, err := reader.Detail(ctx, item.ID)
		if err != nil || !reflect.DeepEqual(item.Station, detail) {
			t.Fatalf("batch changed detail for %s: %v", item.ID, err)
		}
	}
}

// TestNearbyPagesMatchEveryDistance walks the pages of many positions and
// compares them with the plain ordering of every station in the radius.
func TestNearbyPagesMatchEveryDistance(t *testing.T) {
	pool := freshPool(t)
	ctx := context.Background()
	// 900 points around three latitudes, some of them on the same spot.
	if _, err := pool.Exec(ctx, `INSERT INTO directory_stations (id, display_name, legal_name, state, status, current_quality, current_point)
		SELECT gen_random_uuid(), 'Posto '||n, 'Posto '||n, 'SP', 'active', 'reviewed',
			ST_SetSRID(ST_MakePoint(-46.63 + ((n*7919)%401-200)/2000.0, (ARRAY[-31.5,-23.55,2.8])[1+n%3] + ((n*104729)%397-198)/2000.0), 4326)::geography
		FROM (SELECT n - n%25/24 AS n FROM generate_series(1, 900) AS n) AS seeds`); err != nil {
		t.Fatal(err)
	}
	reader := NewReader(pool)
	for i := 0; i < 60; i++ {
		lat := []float64{-31.5, -23.55, 2.8}[i%3] + float64(i*31%97-48)/500
		lon := -46.63 + float64(i*57%89-44)/500
		for _, radius := range []int{100, 3000, 15000} {
			want := []string{}
			rows, err := pool.Query(ctx, `SELECT id::text FROM directory_stations
				WHERE ST_DWithin(current_point, ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography, $3)
				ORDER BY ST_Distance(current_point, ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography), id::text`, lon, lat, radius)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					t.Fatal(err)
				}
				want = append(want, id)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			got, key := []string{}, ""
			for {
				filter, err := application.ValidateNearby(lat, lon, radius, 7, key)
				if err != nil {
					t.Fatal(err)
				}
				page, next, err := reader.Nearby(ctx, filter)
				if err != nil {
					t.Fatal(err)
				}
				for _, station := range page {
					got = append(got, station.ID)
				}
				if next == "" {
					break
				}
				key = next
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("position %d radius %d: pages differ from the full ordering (%d of %d stations)", i, radius, len(got), len(want))
			}
		}
	}
}
