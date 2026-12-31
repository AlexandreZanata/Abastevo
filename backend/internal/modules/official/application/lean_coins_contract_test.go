package application

import (
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func leanSort(descending bool) string {
	if descending {
		return "DESC"
	}
	return "ASC"
}

// The number of a station stands for its UUID, in the same order.
func leanStation(number int64) string {
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", number)
}

func TestLeanContractRankingPage(t *testing.T) {
	type in struct {
		Descending bool
		Limit      int
		After      *[2]int64
		Stations   [][2]int64
	}
	type out struct {
		Stations [][2]int64 `json:"stations"`
		Next     *[2]int64  `json:"next"`
	}
	leancontract.Replay(t, "coins/ranking-page", func(c in) out {
		q := RankingQuery{Metric: RankingMetric{Kind: "OBSERVATION_PRICE", Sort: leanSort(c.Descending)}, Limit: c.Limit}
		if c.After != nil {
			q.After = &RankingPosition{StationID: leanStation(c.After[0]), AmountMilliBrl: c.After[1]}
		}
		numbers := map[string]int64{}
		var data RankingData
		for _, s := range c.Stations {
			numbers[leanStation(s[0])] = s[0]
			data.Stations = append(data.Stations, StationObservationRow{StationID: leanStation(s[0]), AmountMilliBrl: s[1]})
		}
		result, err := BuildRanking(q, data)
		if err != nil {
			t.Fatal(err)
		}
		answer := out{Stations: [][2]int64{}}
		for _, s := range result.Stations {
			answer.Stations = append(answer.Stations, [2]int64{numbers[s.StationID], s.AmountMilliBrl})
		}
		if n := result.Next; n != nil {
			answer.Next = &[2]int64{numbers[n.StationID], n.AmountMilliBrl}
		}
		return answer
	})
}

// The answer of a city: state, city, mean (top, bottom), lowest, highest, observations.
func TestLeanContractRankingMean(t *testing.T) {
	type in struct {
		Descending bool
		ByState    bool `json:"by_state"`
		Cities     [][6]int64
	}
	states := []string{"", "AC", "BA", "SP"}
	leancontract.Replay(t, "coins/ranking-mean", func(c in) *[][7]int64 {
		group := "MUNICIPALITY"
		if c.ByState {
			group = "STATE"
		}
		q := RankingQuery{Metric: RankingMetric{Kind: "AREA_MEAN", GroupBy: group, Sort: leanSort(c.Descending)}, Limit: 100}
		state, code := map[string]int64{}, map[string]int64{}
		var data RankingData
		for _, m := range c.Cities {
			ibge := fmt.Sprintf("%07d", m[1])
			state[states[m[0]]], code[ibge] = m[0], m[1]
			data.Municipalities = append(data.Municipalities, MunicipalityAggregate{
				State: states[m[0]], MunicipalityCode: ibge, SumMilliBrl: m[2], ObservationCount: m[3],
				MinMilliBrl: m[4], MaxMilliBrl: m[5],
			})
		}
		result, err := BuildRanking(q, data)
		if err != nil {
			return nil
		}
		answer := [][7]int64{}
		for _, a := range result.Areas {
			answer = append(answer, [7]int64{
				state[a.State], code[a.MunicipalityCode], a.MeanNumerator, a.MeanDenominator,
				a.MinMilliBrl, a.MaxMilliBrl, a.Observations,
			})
		}
		return &answer
	})
}
