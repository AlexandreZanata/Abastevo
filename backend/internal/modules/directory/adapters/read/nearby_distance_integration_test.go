//go:build integration

package read

import (
	"context"
	"math"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Readers compare distances from this process with those of the commercial API
// and of older answers, so they must stay the ones PostGIS gives: at most one
// step of 10 nanometres apart, anywhere, up to the largest radius.
func TestDistanceAgreesWithPostGISEverywhere(t *testing.T) {
	pool, err := pgx.Connect(context.Background(), testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close(context.Background())
	rows, err := pool.Query(t.Context(), `
		SELECT lat1, lon1, lat2, lon2, ST_Distance(ST_SetSRID(ST_MakePoint(lon1, lat1), 4326)::geography, ST_SetSRID(ST_MakePoint(lon2, lat2), 4326)::geography)
		FROM (SELECT lat1, lon1, lat1 + r * sin(a) * 0.137 AS lat2, lon1 + r * cos(a) * 0.137 / cos(radians(lat1)) AS lon2
			FROM (SELECT -80 + 160 * ((n * 7919) % 10007) / 10007.0::float8 AS lat1, -170 + 340 * ((n * 104729) % 10009) / 10009.0::float8 AS lon1,
				((n * 31) % 1009) / 1009.0::float8 AS r, 2 * pi() * ((n * 17) % 997) / 997.0::float8 AS a
				FROM generate_series(1::bigint, 40000) AS n) AS seeds) AS pairs`)
	if err != nil {
		t.Fatal(err)
	}
	pairs, worst, longest := 0, 0.0, 0.0
	for rows.Next() {
		var lat1, lon1, lat2, lon2, want float64
		if err := rows.Scan(&lat1, &lon1, &lat2, &lon2, &want); err != nil {
			t.Fatal(err)
		}
		got := surfaceAt(lat1, lon1).distanceM(surfaceAt(lat2, lon2))
		pairs, worst, longest = pairs+1, max(worst, math.Abs(got-want)), max(longest, want)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if t.Logf("largest difference %.1e m", worst); pairs != 40000 || longest < 15000 || worst > 1.5e-8 {
		t.Fatalf("%d pairs up to %.0f m differ by up to %.1e m", pairs, longest, worst)
	}
}
