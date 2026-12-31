package domain

import (
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanPricesCoverage struct {
	Rows    int64            `json:"rows"`
	Unknown int64            `json:"unknown"`
	Cities  int              `json:"cities"`
	States  map[string]int64 `json:"states"`
}

func (c *leanPricesCoverage) coverage() *Coverage {
	if c == nil {
		return nil
	}
	return &Coverage{Rows: c.Rows, UnknownRows: c.Unknown, Cities: c.Cities, States: c.States}
}

func leanPricesFindings(codes []string) []Finding {
	findings := []Finding{}
	for _, code := range codes {
		findings = append(findings, Finding{Code: code})
	}
	return findings
}

func leanPricesCodes(findings []Finding) []string {
	codes := []string{}
	for _, finding := range findings {
		codes = append(codes, finding.Code)
	}
	return codes
}

// The proof counts a change of price in thousandths.
func TestLeanPricesWeekReview(t *testing.T) {
	type in struct {
		Sheet      []string            `json:"sheet"`
		Staged     int64               `json:"staged"`
		Unlisted   int64               `json:"unlisted"`
		Aside      map[string]int64    `json:"aside"`
		NewFuel    int64               `json:"new_fuel"`
		HasBase    bool                `json:"has_base"`
		BaseRows   int64               `json:"base_rows"`
		Fuels      [][7]int64          `json:"fuels"`
		Cities     *leanPricesCoverage `json:"cities"`
		BaseCities *leanPricesCoverage `json:"base_cities"`
	}
	type out struct {
		Publish bool     `json:"publish"`
		Codes   []string `json:"codes"`
		Notices []string `json:"notices"`
	}
	leancontract.Replay(t, "prices/week-review", func(c in) out {
		facts := WeekFacts{
			Sheet: leanPricesFindings(c.Sheet), Staged: c.Staged, Unlisted: c.Unlisted, Quarantined: c.Aside,
			NewFuelRows: c.NewFuel, HasBase: c.HasBase, BaseRows: c.BaseRows,
			Cities: c.Cities.coverage(), BaseCities: c.BaseCities.coverage(),
		}
		for i, f := range c.Fuels {
			facts.Fuels = append(facts.Fuels, FuelChange{
				Product: string(rune('A' + i)), Rows: f[0], BaseRows: f[1], Unlisted: f[2],
				Median: float64(f[3]), BaseMedian: float64(f[4]), Pairs: f[5], PairRatio: float64(f[6]) / 1000,
			})
		}
		verdict := ReviewWeek(facts)
		if len(verdict.Findings) > 0 && verdict.Reason != verdict.Findings[0].Code {
			t.Errorf("reason = %q, findings %v", verdict.Reason, verdict.Findings)
		}
		return out{Publish: verdict.Publish, Codes: leanPricesCodes(verdict.Findings), Notices: leanPricesCodes(verdict.Notices)}
	})
}

func TestLeanPricesWeekAcceptance(t *testing.T) {
	type in struct {
		Found []string `json:"found"`
		Named []string `json:"named"`
	}
	type out struct {
		Answer string `json:"answer"`
		Covers bool   `json:"covers"`
	}
	leancontract.Replay(t, "prices/week-acceptance", func(c in) out {
		answer := "accepted"
		switch err := CheckAcceptance(leanPricesFindings(c.Found), c.Named); {
		case errors.Is(err, ErrNeverAcceptable):
			answer = "never"
		case errors.Is(err, ErrOtherReasons):
			answer = "others"
		case err != nil:
			answer = err.Error()
		}
		return out{Answer: answer, Covers: Covers(c.Named, leanPricesFindings(c.Found))}
	})
}

// Days are counted from one day of the week, and every name is one digit.
func TestLeanPricesCityAverage(t *testing.T) {
	type in struct {
		Rows [][7]int `json:"rows"`
	}
	type out struct {
		Averages [][8]int `json:"averages"`
		Sellers  [][2]int `json:"sellers"`
	}
	number := func(text string) int {
		n, err := strconv.Atoi(text)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	leancontract.Replay(t, "prices/city-average", func(c in) out {
		var rows []CityObservation
		for _, r := range c.Rows {
			rows = append(rows, CityObservation{
				MunicipalityCode: strconv.Itoa(r[0]), Product: strconv.Itoa(r[1]), Unit: strconv.Itoa(r[2]), Station: strconv.Itoa(r[3]),
				AmountMilli: int64(r[4]), CollectedOn: time.Date(2026, 12, r[5], 0, 0, 0, 0, time.UTC), SourceRow: r[6],
			})
		}
		answer := out{Averages: [][8]int{}, Sellers: [][2]int{}}
		for _, w := range CityWeeks(rows) {
			answer.Averages = append(answer.Averages, [8]int{
				number(w.MunicipalityCode), number(w.Product), number(w.Unit), w.Stations, w.Observations,
				int(w.SumMilli), int(w.MinMilli), int(w.MaxMilli),
			})
		}
		for city, sellers := range CitySellers(rows) {
			answer.Sellers = append(answer.Sellers, [2]int{number(city), sellers})
		}
		slices.SortFunc(answer.Sellers, func(a, b [2]int) int { return a[0] - b[0] })
		return answer
	})
}

func TestLeanPricesSeriesMean(t *testing.T) {
	type in struct {
		Sellers int64 `json:"sellers"`
		Sum     int64 `json:"sum"`
	}
	leancontract.Replay(t, "prices/series-mean", func(c in) *int64 {
		mean, shown := SeriesMean(c.Sellers, c.Sum)
		if !shown {
			return nil
		}
		return &mean
	})
}
