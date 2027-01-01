package http

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

// B-BR-MEX-17: the key of a ranking page binds every filter that a request can
// choose and the revision of the source. The cursor and the cache both use this
// key, so a filter left out would serve the prices of one fuel to who asked for
// another.
func TestEveryRankingFilterChangesTheKeyOfThePage(t *testing.T) {
	type request struct {
		query    application.RankingQuery
		revision application.RankingRevision
	}
	base := request{
		query: application.RankingQuery{
			Source:    application.RankingSourceQuery{Kind: "source", SurveyWeekStart: "week"},
			Product:   application.RankingProduct{Fuel: "fuel", Unit: "unit"},
			Condition: application.RankingCondition{Kind: "condition"},
			Geography: application.RankingGeography{Level: "level", Country: "country", UF: "uf", IBGECode: "city"},
			Metric:    application.RankingMetric{Kind: "metric", GroupBy: "group", Sort: "sort", Weighting: "weighting"},
			Limit:     10,
		},
		revision: application.RankingRevision{RevisionID: "revision"},
	}
	seen := map[string]string{rankingFilterHash(base.query, base.revision): "nothing"}
	for name, change := range map[string]func(*request){
		"source":    func(r *request) { r.query.Source.Kind += "2" },
		"week":      func(r *request) { r.query.Source.SurveyWeekStart += "2" },
		"fuel":      func(r *request) { r.query.Product.Fuel += "2" },
		"unit":      func(r *request) { r.query.Product.Unit += "2" },
		"condition": func(r *request) { r.query.Condition.Kind += "2" },
		"level":     func(r *request) { r.query.Geography.Level += "2" },
		"country":   func(r *request) { r.query.Geography.Country += "2" },
		"state":     func(r *request) { r.query.Geography.UF += "2" },
		"city":      func(r *request) { r.query.Geography.IBGECode += "2" },
		"metric":    func(r *request) { r.query.Metric.Kind += "2" },
		"group":     func(r *request) { r.query.Metric.GroupBy += "2" },
		"sort":      func(r *request) { r.query.Metric.Sort += "2" },
		"weighting": func(r *request) { r.query.Metric.Weighting += "2" },
		"limit":     func(r *request) { r.query.Limit++ },
		"revision":  func(r *request) { r.revision.RevisionID += "2" },
	} {
		other := base
		change(&other)
		key := rankingFilterHash(other.query, other.revision)
		if same, found := seen[key]; found {
			t.Errorf("another %s has the key of another %s", name, same)
		}
		seen[key] = name
	}
}
