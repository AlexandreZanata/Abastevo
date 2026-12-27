//go:build integration

package read

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/official"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// The municipality queries are a faster path to the same answer, so they must
// match the national ones for every municipality, order and page.
func TestMunicipalityRankingQueriesMatchTheNationalOnes(t *testing.T) {
	f := freshRankingFixture(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `
		INSERT INTO directory_stations (id, display_name, status, state, municipality_code)
		SELECT gen_random_uuid(), 'Synthetic scope ' || n,
		       CASE n % 9 WHEN 4 THEN 'suspended' WHEN 5 THEN 'revoked' ELSE 'active' END,
		       CASE WHEN n % 11 = 0 THEN NULL WHEN n % 3 = 0 THEN 'RJ' ELSE 'SP' END,
		       CASE WHEN n % 13 = 0 THEN NULL WHEN n % 3 = 0 THEN '3304557' WHEN n % 2 = 0 THEN '3509502' ELSE '3550308' END
		FROM generate_series(1, 90) n`); err != nil {
		t.Fatal(err)
	}
	ids, err := f.pool.Query(ctx, `SELECT id::text FROM directory_stations ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	f.stations = map[string]string{}
	for i := 0; ids.Next(); i++ {
		var id string
		if err := ids.Scan(&id); err != nil {
			t.Fatal(err)
		}
		f.stations[fmt.Sprint(i)] = id
	}
	rng := rand.New(rand.NewPCG(7, 11))
	rows := []domain.PriceRow{}
	for i := range len(f.stations) {
		if i%7 == 0 {
			continue
		}
		for visit := range 1 + rng.IntN(3) {
			product, unit := "GASOLINE_REGULAR", "L"
			if rng.IntN(4) == 0 {
				product = "ETHANOL"
			}
			rows = append(rows, f.row(t, fmt.Sprint(i), product, unit, 5000+int64(rng.IntN(6))*100, fmt.Sprintf("2025-01-%02d", 6+2*visit+rng.IntN(2)), len(rows)+1))
		}
	}
	revision, err := mustUUID(f.publish(t, "sha256:scope", rows))
	if err != nil {
		t.Fatal(err)
	}
	national := official.New(f.pool)
	scoped := rankingQueries{national}
	for _, place := range []struct{ uf, code string }{
		{"SP", "3550308"}, {"SP", "3509502"}, {"RJ", "3304557"}, {"", "3550308"}, {"RJ", "3550308"}, {"SP", "9999999"},
	} {
		t.Run(place.uf+place.code, func(t *testing.T) {
			same := func(what string, want, got any, errs ...error) {
				t.Helper()
				for _, err := range errs {
					if err != nil {
						t.Fatalf("%s: %v", what, err)
					}
				}
				if !reflect.DeepEqual(want, got) && fmt.Sprint(want) != fmt.Sprint(got) {
					t.Fatalf("%s\nnational %v\nscoped   %v", what, want, got)
				}
			}
			aggregate := official.RankingMunicipalityAggregatesParams{Uf: place.uf, MunicipalityCode: place.code, RevisionID: revision, FuelProduct: "GASOLINE_REGULAR", Unit: "L"}
			a, e1 := national.RankingMunicipalityAggregates(ctx, aggregate)
			b, e2 := scoped.rankingMunicipalityAggregates(ctx, aggregate)
			same("aggregates", a, b, e1, e2)
			stations := official.RankingSourceStationsParams{Uf: place.uf, MunicipalityCode: place.code, RevisionID: revision}
			c, e1 := national.RankingSourceStations(ctx, stations)
			d, e2 := scoped.rankingSourceStations(ctx, stations)
			same("source stations", c, d, e1, e2)
			observations := official.RankingSourceObservationsParams{Uf: place.uf, MunicipalityCode: place.code, RevisionID: revision, FuelProduct: "GASOLINE_REGULAR", Unit: "L"}
			c, e1 = national.RankingSourceObservations(ctx, observations)
			d, e2 = scoped.rankingSourceObservations(ctx, observations)
			same("source observations", c, d, e1, e2)
			for _, asc := range []bool{true, false} {
				page := official.RankingStationObservationsParams{Uf: place.uf, MunicipalityCode: place.code, RevisionID: revision,
					FuelProduct: "GASOLINE_REGULAR", Unit: "L", SortAsc: asc, LimitPlusOne: 4, AfterID: pgtype.UUID{}}
				for n := 0; ; n++ {
					want, e1 := national.RankingStationObservations(ctx, page)
					got, e2 := scoped.rankingStationObservations(ctx, page)
					same(fmt.Sprintf("page %d asc=%v", n, asc), want, got, e1, e2)
					if len(want) < 4 {
						break
					}
					page.HasAfter, page.AfterAmount, page.AfterID = true, want[2].AmountMilliBrl, want[2].StationID
				}
			}
		})
	}
	t.Run("whole country", func(t *testing.T) {
		for _, fuel := range []string{"GASOLINE_REGULAR", "ETHANOL", "DIESEL_S10"} {
			a, e1 := national.RankingSourceStations(ctx, official.RankingSourceStationsParams{RevisionID: revision})
			b, e2 := scoped.rankingSourceStations(ctx, official.RankingSourceStationsParams{RevisionID: revision})
			observations := official.RankingSourceObservationsParams{RevisionID: revision, FuelProduct: fuel, Unit: "L"}
			c, e3 := national.RankingSourceObservations(ctx, observations)
			d, e4 := scoped.rankingSourceObservations(ctx, observations)
			if err := errors.Join(e1, e2, e3, e4); err != nil {
				t.Fatal(err)
			}
			if a == 0 || a != b || c != d {
				t.Fatalf("%s: stations %d and %d, observations %d and %d", fuel, a, b, c, d)
			}
		}
	})
}
