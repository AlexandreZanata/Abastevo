//go:build integration

package read

import (
	"reflect"
	"testing"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// setStatus writes the status that the directory keeps for a station.
func (f *rankingFixture) setStatus(t *testing.T, station, status string) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), `UPDATE directory_stations SET status = $2 WHERE id = $1`, f.stations[station], status); err != nil {
		t.Fatal(err)
	}
}

// A delisted station leaves the ranking together with its part of every count and
// average beside the list (B-BR-D13), in each form of the queries: the country,
// a state and one city.
func TestDelistedStationsLeaveTheRankings(t *testing.T) {
	f := freshRankingFixture(t)
	// The four stations of the state are in one city; e has no known place.
	if _, err := f.pool.Exec(t.Context(), `UPDATE directory_stations SET state = 'SP', municipality_code = '3550308' WHERE state IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	f.publish(t, "sha256:listed", []domain.PriceRow{
		f.row(t, "a", "GASOLINE_REGULAR", "L", 5000, "2025-01-07", 1),
		f.row(t, "a", "GASOLINE_REGULAR", "L", 5100, "2025-01-08", 2),
		f.row(t, "b", "GASOLINE_REGULAR", "L", 5200, "2025-01-08", 3),
		f.row(t, "c", "GASOLINE_REGULAR", "L", 5400, "2025-01-08", 4),
		f.row(t, "d", "GASOLINE_REGULAR", "L", 5600, "2025-01-08", 5),
		f.row(t, "d", "ETHANOL", "L", 3600, "2025-01-08", 6),
		f.row(t, "e", "GASOLINE_REGULAR", "L", 4900, "2025-01-08", 7),
	})
	country := application.RankingGeography{Level: "COUNTRY", Country: "BR"}
	state := application.RankingGeography{Level: "STATE", Country: "BR", UF: "SP"}
	city := application.RankingGeography{Level: "MUNICIPALITY", Country: "BR", UF: "SP", IBGECode: "3550308"}
	type answer struct {
		list                                 string // the stations, the cheapest first
		sum, priced, low, high               int64  // the city
		sourceStations, observations, noCity int64
	}
	read := func(t *testing.T, place application.RankingGeography) answer {
		t.Helper()
		query := rankingQuery("OBSERVATION_PRICE", "STATION", "ASC", place, 10)
		revision, err := f.reader.ResolveRankingRevision(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		data, err := f.reader.ReadRankingAt(t.Context(), query, revision)
		if err != nil {
			t.Fatal(err)
		}
		out := answer{sourceStations: data.SourceStations, observations: data.SourceObservations, noCity: data.UnlocatedObservations}
		for _, row := range data.Stations {
			for key, id := range f.stations {
				if id == row.StationID {
					out.list += key
				}
			}
		}
		for _, total := range data.Municipalities {
			out.sum, out.priced, out.low, out.high = total.SumMilliBrl, total.ObservationCount, total.MinMilliBrl, total.MaxMilliBrl
		}
		return out
	}
	for _, step := range []struct {
		name                 string
		statuses             map[string]string
		country, state, city answer
	}{
		{
			"every station is listed", nil,
			answer{"eabcd", 21300, 4, 5100, 5600, 5, 6, 1},
			answer{"abcd", 21300, 4, 5100, 5600, 4, 5, 0},
			answer{"abcd", 21300, 4, 5100, 5600, 4, 5, 0},
		},
		{
			"two are delisted and one has an unknown status", map[string]string{"a": "suspended", "b": "in review", "d": "revoked"},
			answer{"ebc", 10600, 2, 5200, 5400, 3, 3, 1},
			answer{"bc", 10600, 2, 5200, 5400, 2, 2, 0},
			answer{"bc", 10600, 2, 5200, 5400, 2, 2, 0},
		},
		{
			"the station without a place is delisted", map[string]string{"e": "revoked"},
			answer{"bc", 10600, 2, 5200, 5400, 2, 2, 0},
			answer{"bc", 10600, 2, 5200, 5400, 2, 2, 0},
			answer{"bc", 10600, 2, 5200, 5400, 2, 2, 0},
		},
		{
			"all of them are active again", map[string]string{"a": "active", "b": "active", "d": "active", "e": "active"},
			answer{"eabcd", 21300, 4, 5100, 5600, 5, 6, 1},
			answer{"abcd", 21300, 4, 5100, 5600, 4, 5, 0},
			answer{"abcd", 21300, 4, 5100, 5600, 4, 5, 0},
		},
	} {
		t.Run(step.name, func(t *testing.T) {
			for station, status := range step.statuses {
				f.setStatus(t, station, status)
			}
			for _, place := range []struct {
				geography application.RankingGeography
				want      answer
			}{{country, step.country}, {state, step.state}, {city, step.city}} {
				if got := read(t, place.geography); got != place.want {
					t.Errorf("%s: %+v, want %+v", place.geography.Level, got, place.want)
				}
			}
		})
	}
}

// A cursor that names a station which was delisted meanwhile still finds the next
// page.
func TestRankingCursorOfADelistedStation(t *testing.T) {
	f := freshRankingFixture(t)
	f.publish(t, "sha256:cursor", []domain.PriceRow{
		f.row(t, "a", "GASOLINE_REGULAR", "L", 5000, "2025-01-07", 1),
		f.row(t, "b", "GASOLINE_REGULAR", "L", 5100, "2025-01-07", 2),
		f.row(t, "c", "GASOLINE_REGULAR", "L", 5200, "2025-01-07", 3),
	})
	f.setStatus(t, "b", "suspended")
	query := rankingQuery("OBSERVATION_PRICE", "STATION", "ASC", application.RankingGeography{Level: "COUNTRY", Country: "BR"}, 10)
	query.After = &application.RankingPosition{AmountMilliBrl: 5100, StationID: f.stations["b"]}
	revision, err := f.reader.ResolveRankingRevision(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	data, err := f.reader.ReadRankingAt(t.Context(), query, revision)
	if err != nil || len(data.Stations) != 1 || data.Stations[0].StationID != f.stations["c"] {
		t.Fatalf("page after a delisted station: %+v, %v", data.Stations, err)
	}
}

// The current price and the price history of a delisted station keep answering.
func TestDelistedStationKeepsItsPrices(t *testing.T) {
	f := freshRankingFixture(t)
	f.publish(t, "sha256:history", []domain.PriceRow{f.row(t, "a", "GASOLINE_REGULAR", "L", 5000, "2025-01-07", 1)})
	read := func() ([]application.PriceGroup, []application.HistoryEntry) {
		t.Helper()
		groups, err := f.reader.Groups(t.Context(), f.stations["a"], "")
		if err != nil {
			t.Fatal(err)
		}
		history, _, err := f.reader.History(t.Context(), application.HistoryFilter{StationID: f.stations["a"], Limit: 5})
		if err != nil {
			t.Fatal(err)
		}
		return groups, history
	}
	groups, history := read()
	if len(groups) != 1 || len(history) != 1 {
		t.Fatalf("%d prices and %d history rows before", len(groups), len(history))
	}
	f.setStatus(t, "a", "revoked")
	if nowGroups, nowHistory := read(); !reflect.DeepEqual(nowGroups, groups) || !reflect.DeepEqual(nowHistory, history) {
		t.Fatalf("prices %+v and history %+v, want %+v and %+v", nowGroups, nowHistory, groups, history)
	}
}
