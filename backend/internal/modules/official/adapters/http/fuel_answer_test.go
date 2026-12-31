package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

const sorriso = "5107925"

// 21:30 of 29 December in Brasília.
var fuelAnswerClock = time.Date(2026, 12, 30, 0, 30, 0, 0, time.UTC)

func sorrisoReader(stations int64) *fakeRankingReader {
	return &fakeRankingReader{revision: fakeRankingRevision("11111111-1111-4111-8111-111111111111"), data: application.RankingData{
		Revision: fakeRankingRevision("11111111-1111-4111-8111-111111111111"),
		Municipalities: []application.MunicipalityAggregate{
			{State: "MT", MunicipalityCode: sorriso, SumMilliBrl: 6641*stations + 3, ObservationCount: stations, MinMilliBrl: 6250, MaxMilliBrl: 6890},
		},
		SourceStations: stations, SourceObservations: stations,
	}}
}

type fuelAnswerFixture struct {
	router *chi.Mux
	now    time.Time
}

func newFuelAnswers(reader application.RankingReader, enabled bool) *fuelAnswerFixture {
	f := &fuelAnswerFixture{router: chi.NewRouter(), now: fuelAnswerClock}
	clock := func() time.Time { return f.now }
	ranking := RankingHandler{Read: reader, Enabled: enabled, Secrets: rankingTestSecrets, Cache: NewRankingCache(8, 100, time.Minute, clock), Now: clock}
	ranking.RegisterRoutes(f.router)
	NewFuelAnswerHandler(ranking, func(ibge, uf string) (string, string) {
		if ibge != sorriso || uf != "MT" {
			return "", ""
		}
		return "Sorriso", "/precos/mt/sorriso/"
	}).RegisterRoutes(f.router)
	return f
}

func (f *fuelAnswerFixture) get(query string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/v1/public/fuel-prices"+query, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w
}

func (f *fuelAnswerFixture) body(t *testing.T, query string) map[string]any {
	t.Helper()
	w := f.get(query)
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", query, w.Code, w.Body)
	}
	return decodeRankingBody(t, w)
}

func TestFuelAnswerOfACityIsReadyToCite(t *testing.T) {
	f := newFuelAnswers(sorrisoReader(7), true)
	w := f.get("?fuel=gasolina&city=" + sorriso)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "public, max-age=0, must-revalidate" || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %v %s", w.Code, w.Header(), w.Body)
	}
	const want = `{"status":"OK","fuel":{"code":"GASOLINE_REGULAR","name":"Gasolina comum"},"unit":"L","currency":"BRL",` +
		`"area":{"level":"MUNICIPALITY","name":"Sorriso","uf":"MT","ibge_code":"5107925"},"survey":{"start":"2025-01-06","end":"2025-01-12"},` +
		`"mean_brl":"6.641","min_brl":"6.250","max_brl":"6.890","stations":7,` +
		`"method":"Média simples: soma do último preço de cada posto na planilha semanal da ANP, dividida pelo número de postos. Cálculo do Abastevo, feito só com pelo menos 5 postos.",` +
		`"source":{"name":"ANP, Levantamento de Preços de Combustíveis","url":"https://example.test/anp.xlsx","checksum":"sha256:test"},` +
		`"page_url":"https://abastevo.com.br/precos/mt/sorriso/",` +
		`"citation":"Fonte: ANP, Levantamento de Preços de Combustíveis, pesquisa de 06/01/2025 a 12/01/2025. Média calculada pelo Abastevo. Disponível em: https://abastevo.com.br/precos/mt/sorriso/. Acesso em: 29/12/2026.",` +
		`"notice":"Preço de referência da semana pesquisada. A pesquisa é uma amostra e não cobre todos os postos. Não é preço ao vivo: confira na bomba.","generated_at":"2026-12-30T00:30:00Z"}`
	if got := w.Body.String(); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, word := range []string{"GASOLINE_REGULAR", "gasolina-comum"} {
		if same := f.get("?city=" + sorriso + "&fuel=" + word).Body.String(); same != want {
			t.Errorf("%s: %s", word, same)
		}
	}
}

// The same question to the ranking gives the exact fraction of the same mean.
func TestFuelAnswerHasTheFiguresOfTheRanking(t *testing.T) {
	f := newFuelAnswers(sorrisoReader(7), true)
	answer := f.body(t, "?fuel=gasolina-comum&city="+sorriso)
	ranking := decodeRankingBody(t, rankingRequest(t, f.router, "/v1/prices/ranking?source=ANP_WEEKLY&fuel=GASOLINE_REGULAR&unit=L&geography=MUNICIPALITY&uf=MT&ibge_code="+
		sorriso+"&metric=AREA_MEAN&group_by=MUNICIPALITY&sort=ASC", nil))
	area := ranking["areas"].([]any)[0].(map[string]any)
	mean := area["mean"].(map[string]any)
	numerator, _ := strconv.ParseFloat(mean["numerator"].(string), 64)
	denominator, _ := strconv.ParseFloat(mean["denominator"].(string), 64)
	if want := strconv.FormatFloat(numerator/denominator/1000, 'f', 3, 64); answer["mean_brl"] != want || answer["stations"] != area["observations"] {
		t.Fatalf("answer %v, ranking %v", answer, area)
	}
}

func TestFuelAnswerOfSmallAndEmptyAreas(t *testing.T) {
	small := newFuelAnswers(sorrisoReader(4), true).body(t, "?fuel=etanol&city="+sorriso)
	citation, _ := small["citation"].(string)
	if small["status"] != "SMALL_SAMPLE" || small["mean_brl"] != nil || small["min_brl"] != "6.250" || small["max_brl"] != "6.890" || small["stations"] != 4.0 ||
		small["page_url"] != "https://abastevo.com.br/precos/mt/sorriso/" || strings.Contains(citation, "Média") ||
		!strings.HasSuffix(citation, "a 12/01/2025. Disponível em: https://abastevo.com.br/precos/mt/sorriso/. Acesso em: 29/12/2026.") {
		t.Errorf("four stations: %v", small)
	}
	reader := sorrisoReader(7)
	reader.data.Municipalities = nil
	empty := newFuelAnswers(reader, true)
	for query, page := range map[string]string{"&city=" + sorriso: "precos/mt/", "&state=MT": "precos/mt/", "": "precos/"} {
		got := empty.body(t, "?fuel=gnv"+query)
		if got["status"] != "NO_DATA" || got["mean_brl"] != nil || got["min_brl"] != nil || got["max_brl"] != nil || got["stations"] != 0.0 || got["citation"] != nil ||
			got["unit"] != "M3" || got["page_url"] != "https://abastevo.com.br/"+page {
			t.Errorf("%q without a price: %v", query, got)
		}
	}
}

func TestFuelAnswerOfAStateAndOfBrazil(t *testing.T) {
	reader := sorrisoReader(7)
	reader.data.Municipalities = append(reader.data.Municipalities, application.MunicipalityAggregate{
		State: "SP", MunicipalityCode: "3550308", SumMilliBrl: 60000, ObservationCount: 10, MinMilliBrl: 5800, MaxMilliBrl: 6200})
	brazil := newFuelAnswers(reader, true).body(t, "?fuel=diesel")
	if area := brazil["area"].(map[string]any); area["level"] != "COUNTRY" || area["name"] != "Brasil" || area["uf"] != nil || area["ibge_code"] != nil {
		t.Errorf("area %v", area)
	}
	if brazil["mean_brl"] != "6.264" || brazil["min_brl"] != "5.800" || brazil["max_brl"] != "6.890" || brazil["stations"] != 17.0 || brazil["page_url"] != "https://abastevo.com.br/precos/" ||
		brazil["fuel"].(map[string]any)["code"] != "DIESEL_S10" { // 106490/17
		t.Errorf("Brazil %v", brazil)
	}
	state := newFuelAnswers(sorrisoReader(7), true).body(t, "?fuel=diesel&state=MT")
	if area := state["area"].(map[string]any); area["level"] != "STATE" || area["name"] != "Mato Grosso" || area["uf"] != "MT" || area["ibge_code"] != nil ||
		state["page_url"] != "https://abastevo.com.br/precos/mt/" {
		t.Errorf("state %v", state)
	}
}

func TestFuelAnswerNamesTheWrongParameter(t *testing.T) {
	reader := sorrisoReader(7)
	f := newFuelAnswers(reader, true)
	for query, want := range map[string][2]string{
		"":                                            {"fuel", "required"},
		"?fuel=":                                      {"fuel", "enum"},
		"?fuel=Gasolina":                              {"fuel", "enum"},
		"?fuel=querosene&state=MT":                    {"fuel", "enum"},
		"?fuel=gasolina&fuel=etanol":                  {"fuel", "repeated"},
		"?fuel=gasolina&state=":                       {"state", "enum"},
		"?fuel=gasolina&state=mt":                     {"state", "enum"},
		"?fuel=gasolina&state=Mato+Grosso":            {"state", "enum"},
		"?fuel=gasolina&city=":                        {"city", "unknown"},
		"?fuel=gasolina&city=Sorriso":                 {"city", "unknown"},
		"?fuel=gasolina&city=9999999":                 {"city", "unknown"},
		"?fuel=gasolina&city=510792":                  {"city", "unknown"},
		"?fuel=gasolina&state=MT&city=5107925":        {"city", "conflict"},
		"?fuel=gasolina&uf=MT":                        {"query", "unknown"},
		"?fuel=gasolina&survey_week_start=2025-01-06": {"query", "unknown"},
		"?fuel=gasolina&state=%zz":                    {"query", "malformed"},
		"?fuel=gasolina;state=MT":                     {"query", "malformed"},
	} {
		w := f.get(query)
		var body struct {
			Error struct {
				Code, Message string
				Details       []struct{ Field, Code string }
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusBadRequest || w.Header().Get("Cache-Control") != "no-store" || body.Error.Code != "prices.invalid-query" || len(body.Error.Details) != 1 ||
			body.Error.Details[0] != struct{ Field, Code string }{want[0], want[1]} {
			t.Errorf("%s: %d %s, want %v", query, w.Code, w.Body, want)
		}
		if want[0] != "query" && !strings.HasPrefix(body.Error.Message, want[0]+" ") {
			t.Errorf("%s: message %q", query, body.Error.Message)
		}
		for _, echo := range []string{"querosene", "Sorriso", "9999999", "Mato"} {
			if strings.Contains(w.Body.String(), echo) {
				t.Errorf("%s: the refusal repeats the input: %s", query, w.Body)
			}
		}
	}
	if resolves, reads := reader.counts(); resolves+reads != 0 {
		t.Errorf("a refused question reached storage: %d %d", resolves, reads)
	}
}

func TestFuelAnswerRevalidatesUntilTheDayOrTheRevisionChanges(t *testing.T) {
	reader := sorrisoReader(7)
	f := newFuelAnswers(reader, true)
	const query = "?fuel=gasolina&city=" + sorriso
	first := f.get(query)
	tag := first.Header().Get("ETag")
	f.now = f.now.Add(2 * time.Hour)
	if again := f.get(query, "If-None-Match", tag); tag == "" || again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Fatalf("two hours later: %d, tag %q", again.Code, tag)
	}
	if later := f.get(query); later.Body.String() == first.Body.String() {
		t.Error("generated_at did not move")
	}
	f.now = f.now.Add(time.Hour) // past midnight in Brasília
	tomorrow := f.get(query, "If-None-Match", tag)
	if tomorrow.Code != http.StatusOK || !strings.Contains(tomorrow.Body.String(), "Acesso em: 30/12/2026.") {
		t.Errorf("next day: %d %s", tomorrow.Code, tomorrow.Body)
	}
	tag = tomorrow.Header().Get("ETag")
	reader.mu.Lock()
	reader.revision = fakeRankingRevision("22222222-2222-4222-8222-222222222222")
	reader.data.Revision = reader.revision
	reader.data.Municipalities[0].SumMilliBrl += 700
	reader.mu.Unlock()
	corrected := f.get(query, "If-None-Match", tag)
	if corrected.Code != http.StatusOK || !strings.Contains(corrected.Body.String(), `"mean_brl":"6.741"`) {
		t.Errorf("corrected survey: %d %s", corrected.Code, corrected.Body)
	}
}

// A city has no coverage kept by the reader, so the memory of the answers is
// what keeps a repeated question away from the database.
func TestFuelAnswerReadsACityOncePerLifetime(t *testing.T) {
	reader := sorrisoReader(7)
	f := newFuelAnswers(reader, true)
	for range 5 {
		f.body(t, "?fuel=gasolina&city="+sorriso)
	}
	if resolves, reads := reader.counts(); resolves != 5 || reads != 1 {
		t.Fatalf("resolves %d, reads %d", resolves, reads)
	}
	f.now = f.now.Add(time.Minute)
	f.body(t, "?fuel=gasolina&city="+sorriso)
	if _, reads := reader.counts(); reads != 2 {
		t.Fatalf("reads %d after the lifetime", reads)
	}
}

// Somebody who reads every state here must not push the pages of the apps out
// of the memory of the ranking, which holds eight in this fixture.
func TestFuelAnswersLeaveTheMemoryOfTheRankingAlone(t *testing.T) {
	reader := sorrisoReader(7)
	f := newFuelAnswers(reader, true)
	page := func() int {
		t.Helper()
		if w := rankingRequest(t, f.router, "/v1/prices/ranking?source=ANP_WEEKLY&fuel=GASOLINE_REGULAR&unit=L&geography=COUNTRY&metric=AREA_MEAN&group_by=STATE&sort=ASC", nil); w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		_, reads := reader.counts()
		return reads
	}
	page()
	for _, uf := range strings.Fields("AC AL AM AP BA CE DF ES GO MA MG MS") {
		f.body(t, "?fuel=gasolina&state="+uf)
	}
	if reads := page(); reads != 13 {
		t.Fatalf("%d reads: one page of the ranking and twelve states need 13", reads)
	}
}

func TestFuelAnswerFailsWithoutAnOldFigure(t *testing.T) {
	if w := newFuelAnswers(sorrisoReader(7), false).get("?fuel=gasolina"); w.Code != http.StatusNotFound || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("turned off: %d", w.Code)
	}
	if w := newFuelAnswers(nil, true).get("?fuel=gasolina"); w.Code != http.StatusServiceUnavailable {
		t.Errorf("without a reader: %d", w.Code)
	}
	reader := sorrisoReader(7)
	f := newFuelAnswers(reader, true)
	f.body(t, "?fuel=gasolina")
	for _, c := range []struct {
		err    error
		status int
	}{{errors.New("database down"), http.StatusServiceUnavailable}, {application.ErrRankingUnavailable, http.StatusNotFound}} {
		reader.resolveErr = c.err
		if w := f.get("?fuel=gasolina"); w.Code != c.status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "mean_brl") || strings.Contains(w.Body.String(), "database") {
			t.Errorf("%v: %d %s", c.err, w.Code, w.Body)
		}
	}
	reader.resolveErr, reader.readErr = nil, errors.New("read failed")
	if w := f.get("?fuel=etanol"); w.Code != http.StatusServiceUnavailable {
		t.Errorf("failed read: %d", w.Code)
	}
}

func publicContract(t *testing.T) *openapi3.T {
	t.Helper()
	document, err := openapi3.NewLoader().LoadFromFile("../../../../../../contracts/openapi/v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return document
}

// The answers follow their schema, which refuses unknown fields: a station
// name, a CNPJ or a community price could not be added unseen.
func TestFuelAnswerFollowsItsContract(t *testing.T) {
	document := publicContract(t)
	operation := document.Paths.Value("/v1/public/fuel-prices").Get
	schema := func(status string) *openapi3.Schema {
		return operation.Responses.Value(status).Value.Content.Get("application/json").Schema.Value
	}
	reader := sorrisoReader(7)
	f := newFuelAnswers(reader, true)
	check := func(query, status string) {
		t.Helper()
		w := f.get(query)
		var value any
		if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil {
			t.Fatal(err)
		}
		if err := schema(status).VisitJSON(value); err != nil || strconv.Itoa(w.Code) != status {
			t.Errorf("%s: %d %v", query, w.Code, err)
		}
	}
	fuels := operation.Parameters.GetByInAndName("query", "fuel").Schema.Value.Enum
	words := []string{}
	for _, word := range fuels {
		words = append(words, word.(string))
		check("?fuel="+word.(string)+"&city="+sorriso, "200")
	}
	if !slices.Equal(slices.Sorted(slices.Values(words)), slices.Sorted(slices.Values(application.AnswerFuelWords()))) {
		t.Errorf("contract %v, code %v", words, application.AnswerFuelWords())
	}
	for _, uf := range operation.Parameters.GetByInAndName("query", "state").Schema.Value.Enum {
		check("?fuel=gasolina&state="+uf.(string), "200")
	}
	check("?fuel=gasolina", "200")
	check("?fuel=gasolina&city=1", "400")
	reader.data.Municipalities = nil
	f = newFuelAnswers(reader, true)
	check("?fuel=gasolina&city="+sorriso, "200")
	reader.data = sorrisoReader(3).data
	f = newFuelAnswers(reader, true)
	check("?fuel=gasolina&city="+sorriso, "200")
	reader.resolveErr = errors.New("down")
	check("?fuel=gasolina", "503")
}
