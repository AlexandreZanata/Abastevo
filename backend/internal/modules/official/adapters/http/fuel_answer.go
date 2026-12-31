package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

const (
	answerSite   = "https://abastevo.com.br"
	answerSource = "ANP, Levantamento de Preços de Combustíveis"
	answerMethod = "Média simples: soma do último preço de cada posto na planilha semanal da ANP, dividida pelo número de postos. " +
		"Cálculo do Abastevo, feito só com pelo menos 5 postos."
	answerNotice = "Preço de referência da semana pesquisada. A pesquisa é uma amostra e não cobre todos os postos. " +
		"Não é preço ao vivo: confira na bomba."
)

// brasilia is the day that a reader in Brazil writes in a citation.
var brasilia = time.FixedZone("BRT", -3*60*60)

// FuelAnswerHandler serves the simple anonymous answer (B-BR-AGENT-01). It asks
// the ranking, so both always give the same figures.
type FuelAnswerHandler struct {
	ranking RankingHandler
	city    func(ibge, uf string) (name, path string)
}

// NewFuelAnswerHandler answers with the figures of ranking. city gives the name
// of a city and the path of its page on the site. The pages are kept apart from
// those of ranking: somebody who reads every city here must not push the pages
// of the apps out of its memory.
func NewFuelAnswerHandler(ranking RankingHandler, city func(ibge, uf string) (name, path string)) FuelAnswerHandler {
	ranking.Cache = ranking.Cache.empty()
	return FuelAnswerHandler{ranking: ranking, city: city}
}

func (h FuelAnswerHandler) RegisterRoutes(r chi.Router) {
	r.Get("/v1/public/fuel-prices", h.answer)
	r.Get("/v1/public/openapi.json", h.contract)
}

type fuelAnswerProduct struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type fuelAnswerArea struct {
	Level    string  `json:"level"`
	Name     string  `json:"name"`
	UF       *string `json:"uf"`
	IBGECode *string `json:"ibge_code"`
}

type fuelAnswerSurvey struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type fuelAnswerSource struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Checksum string `json:"checksum"`
}

type fuelAnswerResponse struct {
	Status      string            `json:"status"`
	Fuel        fuelAnswerProduct `json:"fuel"`
	Unit        string            `json:"unit"`
	Currency    string            `json:"currency"`
	Area        fuelAnswerArea    `json:"area"`
	Survey      fuelAnswerSurvey  `json:"survey"`
	Mean        *string           `json:"mean_brl"`
	Min         *string           `json:"min_brl"`
	Max         *string           `json:"max_brl"`
	Stations    int64             `json:"stations"`
	Method      string            `json:"method"`
	Source      fuelAnswerSource  `json:"source"`
	PageURL     string            `json:"page_url"`
	Citation    *string           `json:"citation"`
	Notice      string            `json:"notice"`
	GeneratedAt string            `json:"generated_at"`
}

// fuelQuestion is a request that was understood: the ranking behind it and what
// the answer says about its product and area.
type fuelQuestion struct {
	query application.RankingQuery
	fuel  application.AnswerFuelName
	area  fuelAnswerArea
	// page is the path of the area; empty is the page when it has no price.
	page, empty string
}

// refusedParameter says which parameter is wrong and what it accepts. Neither
// text repeats what the client sent.
type refusedParameter struct{ field, code, message string }

func (h FuelAnswerHandler) question(raw string) (fuelQuestion, *refusedParameter) {
	refuse := func(field, code, message string) (fuelQuestion, *refusedParameter) {
		return fuelQuestion{}, &refusedParameter{field, code, message}
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return refuse("query", "malformed", "the query is malformed")
	}
	for _, name := range []string{"fuel", "state", "city"} {
		if len(values[name]) > 1 {
			return refuse(name, "repeated", name+" may be sent once")
		}
	}
	for name := range values {
		if name != "fuel" && name != "state" && name != "city" {
			return refuse("query", "unknown", "only fuel, state and city are accepted")
		}
	}
	accepted := "fuel must be one of " + strings.Join(application.AnswerFuelWords(), ", ")
	if !values.Has("fuel") {
		return refuse("fuel", "required", accepted)
	}
	q := fuelQuestion{area: fuelAnswerArea{Level: "COUNTRY", Name: "Brasil"}, page: "/precos/", empty: "/precos/"}
	var ok bool
	if q.fuel, ok = application.FindAnswerFuel(values.Get("fuel")); !ok {
		return refuse("fuel", "enum", accepted)
	}
	var uf, ibge string
	switch {
	case values.Has("state") && values.Has("city"):
		return refuse("city", "conflict", "city already names the state: send only one of them")
	case values.Has("state"):
		uf = values.Get("state")
		name, ok := application.StateName(uf)
		if !ok {
			return refuse("state", "enum", "state must be the two capital letters of a Brazilian state")
		}
		q.area = fuelAnswerArea{Level: "STATE", Name: name, UF: &uf}
		q.page = "/precos/" + strings.ToLower(uf) + "/"
		q.empty = q.page
	case values.Has("city"):
		ibge = values.Get("city")
		city, _ := municipalities.ByCode(ibge)
		uf = city.UF
		name, page := h.city(ibge, uf)
		if name == "" || page == "" {
			return refuse("city", "unknown", "city must be the seven-digit IBGE code of a Brazilian city")
		}
		q.area = fuelAnswerArea{Level: "MUNICIPALITY", Name: name, UF: &uf, IBGECode: &ibge}
		q.page, q.empty = page, "/precos/"+strings.ToLower(uf)+"/"
	}
	q.query = application.FuelAnswerQuery(q.fuel.Code, uf, ibge)
	return q, nil
}

func (h FuelAnswerHandler) answer(w http.ResponseWriter, r *http.Request) {
	now := h.ranking.now()
	if !h.ranking.ready(w, r) {
		return
	}
	question, refused := h.question(r.URL.RawQuery)
	if refused != nil {
		httpapi.WriteError(w, r, http.StatusBadRequest, "prices.invalid-query", refused.message, []httpapi.Detail{{Field: refused.field, Code: refused.code}})
		return
	}
	ctx := r.Context()
	revision, err := h.ranking.Read.ResolveRankingRevision(ctx, "")
	var result application.RankingResult
	if err == nil {
		question.query.Source.SurveyWeekStart = revision.SurveyWeekStart
		result, err = h.ranking.page(ctx, question.query, revision, rankingFilterHash(question.query, revision))
	}
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		h.ranking.writeReadError(w, r, err)
		return
	}
	response := wireFuelAnswer(question, result, now)
	// generated_at stays out of the ETag, so the same answer is not sent twice.
	stable, err := json.Marshal(response)
	response.GeneratedAt = now.UTC().Format(time.RFC3339)
	body, bodyErr := json.Marshal(response)
	if err != nil || bodyErr != nil {
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "prices.unavailable", "try again later", nil)
		return
	}
	httpapi.WriteJSONWithETag(w, r, http.StatusOK, "public, max-age=0, must-revalidate", body, httpapi.ETag(stable))
}

func wireFuelAnswer(q fuelQuestion, result application.RankingResult, now time.Time) fuelAnswerResponse {
	answer := application.AnswerFuel(result.Areas)
	response := fuelAnswerResponse{
		Status: answer.Status, Fuel: fuelAnswerProduct{Code: q.fuel.Code, Name: q.fuel.Name}, Unit: q.query.Product.Unit, Currency: "BRL", Area: q.area,
		Survey: fuelAnswerSurvey{Start: result.Source.SurveyWeekStart, End: result.Source.SurveyWeekEnd}, Stations: answer.Stations, Method: answerMethod,
		Source:  fuelAnswerSource{Name: answerSource, URL: result.Source.SourceURL, Checksum: result.Source.SourceChecksum},
		PageURL: answerSite + q.empty, Notice: answerNotice,
	}
	if answer.Status == application.FuelAnswerNoData {
		return response
	}
	response.PageURL = answerSite + q.page
	response.Min, response.Max = reais(answer.MinMilliBrl), reais(answer.MaxMilliBrl)
	mean := ""
	if answer.Status == application.FuelAnswerOK {
		response.Mean, mean = reais(answer.MeanMilliBrl), " Média calculada pelo Abastevo."
	}
	citation := fmt.Sprintf("Fonte: %s, pesquisa de %s a %s.%s Disponível em: %s. Acesso em: %s.", answerSource,
		brazilianDay(response.Survey.Start), brazilianDay(response.Survey.End), mean, response.PageURL, now.In(brasilia).Format("02/01/2006"))
	response.Citation = &citation
	return response
}

// reais writes milli-BRL with its three decimals, as the tables of the site do.
func reais(milli int64) *string {
	text := fmt.Sprintf("%d.%03d", milli/1000, milli%1000)
	return &text
}

func brazilianDay(day string) string {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return at.Format("02/01/2006")
}
