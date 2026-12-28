//go:build integration

package read

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

type planNode struct {
	Type  string     `json:"Node Type"`
	Rows  float64    `json:"Actual Rows"`
	Plans []planNode `json:"Plans"`
}

// sorted returns the most rows any sort of the plan received.
func (n planNode) sorted() float64 {
	most := 0.0
	for _, child := range n.Plans {
		if n.Type == "Sort" {
			most = max(most, child.Rows)
		}
		most = max(most, child.sorted())
	}
	return most
}

// A later page costs like the first one: it measures the stations around the
// place where it starts, not every station of the radius again.
func TestNearbyCursorPageMeasuresOnlyItsNeighbourhood(t *testing.T) {
	pool := freshPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO directory_stations (id, display_name, state, status, current_quality, current_point)
		SELECT gen_random_uuid(), 'Posto '||n, 'SP', 'active', 'reviewed',
			ST_SetSRID(ST_MakePoint(-46.63 + ((n*7919)%401-200)/2000.0, -23.55 + ((n*104729)%397-198)/2000.0), 4326)::geography
		FROM generate_series(1, 1500) AS n`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE directory_stations`); err != nil {
		t.Fatal(err)
	}
	tracer := &searchTracer{name: "NearbyStations"}
	config := pool.Config()
	config.ConnConfig.Tracer = tracer
	traced, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer traced.Close()
	filter := application.NearbyFilter{Lat: -23.551, Lon: -46.634, RadiusM: 15000, Limit: 20}
	for page := range 4 {
		stations, next, err := NewReader(traced).Nearby(ctx, filter)
		if err != nil || len(stations) != 20 {
			t.Fatalf("page %d: %d stations, %v", page, len(stations), err)
		}
		var raw []byte
		if err := pool.QueryRow(ctx, "EXPLAIN (ANALYZE, FORMAT JSON) "+tracer.sql, tracer.args...).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var plan []struct{ Plan planNode }
		if err := json.Unmarshal(raw, &plan); err != nil {
			t.Fatal(err)
		}
		// The root returns the candidates measured by the reader. A SQL
		// sort would measure and order the same candidates a second time.
		if rows := plan[0].Plan.sorted(); rows != 0 {
			t.Errorf("page %d: PostgreSQL sorted %.0f candidates already ranked by the reader", page, rows)
		}
		if rows := plan[0].Plan.Rows; rows < 21 || rows > 60 {
			t.Fatalf("page %d measured %.0f stations for a page of 20", page, rows)
		}
		filter, err = application.ValidateNearby(filter.Lat, filter.Lon, filter.RadiusM, filter.Limit, next)
		if err != nil {
			t.Fatal(err)
		}
	}
}
