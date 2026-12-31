package portalgen

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	officialapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func leanPricesHash(id int) string { return fmt.Sprintf("sha256:%064x", id) }

func leanPricesID(t *testing.T, hash string) int {
	t.Helper()
	id, err := strconv.ParseInt(releaseName(hash), 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	return int(id)
}

// The plan is made on a real root: release folders, state.json and the pointer.
func TestLeanPricesReleaseKeep(t *testing.T) {
	type in struct {
		Current  int   `json:"current"`
		Previous *int  `json:"previous"`
		Revoked  []int `json:"revoked"`
		Folders  []int `json:"folders"`
		Releases []struct {
			ID        int  `json:"id"`
			Withdrawn bool `json:"withdrawn"`
			Pin       int  `json:"pin"`
		} `json:"releases"`
	}
	type gone struct {
		ID     int    `json:"id"`
		Reason string `json:"reason"`
	}
	type out struct {
		Fallback *int   `json:"fallback"`
		Removed  []gone `json:"removed"`
		Entries  []int  `json:"entries"`
	}
	leancontract.Replay(t, "prices/release-keep", func(c in) out {
		root := t.TempDir()
		state := ReleaseState{SchemaVersion: ReleaseStateSchema, Current: leanPricesHash(c.Current)}
		if c.Previous != nil {
			state.Previous = leanPricesHash(*c.Previous)
		}
		for _, r := range c.Releases {
			release := Release{ContentSHA256: leanPricesHash(r.ID), Withdrawn: r.Withdrawn}
			if r.Pin > 0 {
				release.OfficialRevisionID, release.OfficialLeaseID = strconv.Itoa(r.Pin), "lease"
			}
			state.Releases = append(state.Releases, release)
		}
		for _, pin := range c.Revoked {
			state.RevokedOfficial = append(state.RevokedOfficial, OfficialRevocation{RevisionID: strconv.Itoa(pin), LeaseID: "lease"})
		}
		for _, id := range c.Folders {
			if err := os.MkdirAll(filepath.Join(root, ReleaseDir, releaseName(leanPricesHash(id))), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := writeReleaseState(root, state); err != nil {
			t.Fatal(err)
		}
		if err := switchCurrent(root, releaseName(state.Current)); err != nil {
			t.Fatal(err)
		}
		plan, err := planPrune(root, 0)
		if err != nil {
			t.Fatal(err)
		}
		answer := out{Removed: []gone{}, Entries: []int{}}
		if hash := WithdrawalFallback(state, state.Current); hash != "" {
			id := leanPricesID(t, hash)
			answer.Fallback = &id
		}
		for _, entry := range plan.report.Removed {
			answer.Removed = append(answer.Removed, gone{ID: leanPricesID(t, entry.ContentSHA256), Reason: entry.Reason})
		}
		for _, release := range plan.next.Releases {
			answer.Entries = append(answer.Entries, leanPricesID(t, release.ContentSHA256))
		}
		if len(plan.next.RevokedOfficial) != len(c.Revoked) {
			t.Errorf("a revocation was lost: %+v", plan.next.RevokedOfficial)
		}
		return answer
	})
}

// The series go through the file of a snapshot, as in a build.
func TestLeanPricesHistoryWeeks(t *testing.T) {
	type in struct {
		Weeks  int   `json:"weeks"`
		Points []int `json:"points"`
	}
	type out struct {
		Chart  []int `json:"chart"`
		Place  int   `json:"place"`
		City   int   `json:"city"`
		Listed bool  `json:"listed"`
		Runs   []int `json:"runs"`
	}
	const fuel = "GASOLINE_REGULAR"
	leancontract.Replay(t, "prices/history-weeks", func(c in) out {
		dir := t.TempDir()
		writeJSON(t, filepath.Join(dir, "manifest.json"), enterpriseexport.Manifest{})
		points := trendPoints(5000, c.Points...)
		addPriceHistory(t, dir, trendWeeks(c.Weeks),
			trendSeries(officialapp.SeriesCountry, "", fuel, "L", points),
			trendSeries(officialapp.SeriesState, "51", fuel, "L", points),
			trendSeries(officialapp.SeriesCity, ppCuiaba, fuel, "L", points))
		raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		var manifest enterpriseexport.Manifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			t.Fatal(err)
		}
		g := &generator{
			opts: Options{SnapshotDir: dir}, fuelHubs: map[string]fuelHubLink{fuel: {Code: fuel, Unit: "L"}},
			fuelStatePages: map[string]bool{areaKey(fuel, "MT"): true}, fuelCityPages: map[string]bool{areaKey(fuel, ppCuiaba): true},
		}
		data, err := g.loadTrends(manifest)
		if err != nil {
			t.Fatal(err)
		}
		country, state, city := trendKey{trendBrazil, fuel}, trendKey{"MT", fuel}, trendKey{ppCuiaba, fuel}
		if !slices.Equal(data.series[country], data.series[state]) || !slices.Equal(data.series[country], data.series[city]) ||
			len(data.years[country]) != len(data.years[state]) {
			t.Error("the places of one series differ")
		}
		answer := out{Chart: []int{}, Runs: []int{}, Place: len(data.years[country]), City: len(data.years[city])}
		answer.Listed = pageIndexable(indexFacts{Family: familyHistory, HasCurrentData: true, ObservedWeeks: answer.Place})
		for _, point := range data.series[country] {
			answer.Chart = append(answer.Chart, point.slot)
		}
		line, _ := trendPaths(data.series[country], 5000, 5103)
		for _, run := range strings.Split(line, "M")[1:] {
			answer.Runs = append(answer.Runs, 1+strings.Count(run, "L"))
		}
		return answer
	})
}

type leanPricesPoint struct {
	Month   int   `json:"month"`
	Day     int   `json:"day"`
	Sellers int64 `json:"sellers"`
	Total   int64 `json:"total"`
	Low     int64 `json:"low"`
	High    int64 `json:"high"`
}

func leanPricesPoints(points []leanPricesPoint, start func(leanPricesPoint) time.Time) (trendData, []enterpriseexport.PriceHistoryPoint) {
	var data trendData
	var out []enterpriseexport.PriceHistoryPoint
	for i, p := range points {
		data.weeks = append(data.weeks, start(p))
		out = append(out, enterpriseexport.PriceHistoryPoint{int64(i), p.Sellers, p.Total, p.Low, p.High})
	}
	return data, out
}

// leanPricesNumber reads the digits of a price or a share, with its sign.
func leanPricesNumber(t *testing.T, text string) int64 {
	t.Helper()
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, text)
	number, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	if strings.HasPrefix(text, "-") {
		return -number
	}
	return number
}

func TestLeanPricesHistoryMonths(t *testing.T) {
	type in struct {
		Newest int               `json:"newest"`
		Points []leanPricesPoint `json:"points"`
	}
	type row struct {
		Weeks int   `json:"weeks"`
		Low   int64 `json:"low"`
		Mean  int64 `json:"mean"`
		High  int64 `json:"high"`
	}
	type out struct {
		Month int  `json:"month"`
		Row   *row `json:"row"`
	}
	leancontract.Replay(t, "prices/history-months", func(c in) []out {
		data, points := leanPricesPoints(c.Points, func(p leanPricesPoint) time.Time {
			return time.Date(2025, time.Month(1+p.Month), p.Day, 0, 0, 0, 0, time.UTC)
		})
		data.newest = time.Date(2025, time.Month(1+c.Newest), 28, 0, 0, 0, 0, time.UTC)
		answer := []out{}
		for _, year := range (&generator{trends: data}).historyYears(points) {
			for _, m := range year.Months {
				one := out{Month: 12*(year.Year-2025) + slices.Index(monthNames[:], m.Name)}
				if m.Weeks > 0 {
					one.Row = &row{
						Weeks: m.Weeks, Low: leanPricesNumber(t, m.Low), Mean: leanPricesNumber(t, m.Mean), High: leanPricesNumber(t, m.Top),
					}
				}
				answer = append(answer, one)
			}
		}
		return answer
	})
}

func TestLeanPricesHistoryChanges(t *testing.T) {
	type out struct {
		Mean   int64 `json:"mean"`
		Delta  int64 `json:"delta"`
		Tenths int64 `json:"tenths"`
	}
	leancontract.Replay(t, "prices/history-changes", func(c []leanPricesPoint) []*out {
		data, points := leanPricesPoints(c, func(p leanPricesPoint) time.Time {
			return time.Date(2025, 1, p.Day, 0, 0, 0, 0, time.UTC)
		})
		answer := []*out{}
		for _, change := range (&generator{trends: data}).historyChanges(points) {
			if change.Mean == "Sem dado nesta semana" {
				answer = append(answer, nil)
				continue
			}
			delta, share, ok := strings.Cut(change.Delta, " (")
			if !ok {
				t.Fatalf("difference %q", change.Delta)
			}
			answer = append(answer, &out{
				Mean: leanPricesNumber(t, change.Mean), Delta: leanPricesNumber(t, delta),
				Tenths: max(leanPricesNumber(t, share), -leanPricesNumber(t, share)),
			})
		}
		return answer
	})
}
