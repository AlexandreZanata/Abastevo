package portalgen

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
)

// The two data addresses that stay the same between publications
// (B-BR-SEO-84 and 85). Every other data file has its release in the address.
const (
	stableSummaryPath = "dados/ultima-pesquisa/resumos.csv"
	stableCatalogPath = "dados/catalogo.json"
	catalogFormat     = "abastevo.data-catalog-v1"
	// anpOpenDataURL is the page of every open file of the agency.
	anpOpenDataURL = "https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos"
)

var stableSummaryColumns = []string{
	"survey_start", "survey_end", "geography_level", "uf", "ibge_code", "place_name", "fuel", "unit",
	"station_count", "min_brl", "max_brl", "mean_brl", "page_url", "source_url", "source_checksum",
}

type dataCatalog struct {
	Format    string           `json:"format"`
	Release   string           `json:"generated_from_release"`
	Survey    *catalogSurvey   `json:"survey,omitempty"`
	UpdatedOn string           `json:"updated_on,omitempty"`
	Publisher catalogLink      `json:"publisher"`
	Citation  string           `json:"citation"`
	Rights    string           `json:"rights"`
	Notice    string           `json:"notice"`
	Datasets  []catalogDataset `json:"datasets"`
}

type catalogSurvey struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type catalogLink struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type catalogDataset struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Source      catalogLink     `json:"source"`
	Rights      string          `json:"rights"`
	Page        string          `json:"page"`
	Columns     []catalogColumn `json:"columns,omitempty"`
	Files       []catalogFile   `json:"files,omitempty"`
}

type catalogColumn struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Unit        string `json:"unit,omitempty"`
	Description string `json:"description"`
}

// catalogFile has no hash when the address is stable: a cache can serve the
// catalog and the file of two different surveys for some minutes.
type catalogFile struct {
	URL    string `json:"url"`
	Format string `json:"format"`
	Stable bool   `json:"stable"`
	SHA256 string `json:"sha256,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
	Rows   *int   `json:"rows,omitempty"`
}

const (
	catalogNotice = "Os preços são de uma pesquisa semanal com data, feita em parte dos postos. Não é preço ao vivo. " +
		"Com menos de 5 postos na amostra, mean_brl fica vazio. " +
		"As datas estão em AAAA-MM-DD. Nas colunas do tipo decimal, o separador é o ponto. " +
		"Um arquivo com stable true mantém o endereço e muda a cada pesquisa. O endereço dos outros muda quando os dados mudam. " +
		"Para citar um preço sem média, retire a frase “Média calculada pelo Abastevo.”"
	tollRights = "Open Database License (ODbL) 1.0. A página traz a atribuição que deve acompanhar os dados."
)

// catalogColumns says what a column means in every file that has it.
var catalogColumns = map[string]catalogColumn{
	"survey_start":        {Type: "date", Description: "Primeiro dia da pesquisa da ANP."},
	"survey_end":          {Type: "date", Description: "Último dia da pesquisa da ANP."},
	"geography_level":     {Type: "text", Description: "national (Brasil), state (estado) ou municipality (município)."},
	"geography_code":      {Type: "text", Description: "BR, a sigla do estado ou o código IBGE do município."},
	"uf":                  {Type: "text", Description: "Sigla do estado; vazio para o Brasil."},
	"ibge_code":           {Type: "text", Description: "Código IBGE do município; vazio para o Brasil e os estados."},
	"place_name":          {Type: "text", Description: "Nome do lugar."},
	"fuel":                {Type: "text", Description: "Combustível: GASOLINE_REGULAR (gasolina comum), GASOLINE_ADDITIVED (gasolina aditivada), ETHANOL (etanol hidratado), DIESEL_S10, DIESEL_S500, CNG (GNV) ou LPG_P13 (botijão de GLP)."},
	"unit":                {Type: "text", Description: "Unidade do preço: L (litro), M3 (metro cúbico) ou KG_13 (botijão de 13 kg)."},
	"condition":           {Type: "text", Description: "Condição do preço. Nestes arquivos é sempre STANDARD."},
	"station_count":       {Type: "integer", Unit: "postos", Description: "Postos da amostra com preço deste combustível."},
	"source_observations": {Type: "integer", Unit: "preços", Description: "Preços da pesquisa usados no resumo."},
	"min_brl":             {Type: "decimal", Unit: "R$ por unidade", Description: "Menor preço da amostra."},
	"max_brl":             {Type: "decimal", Unit: "R$ por unidade", Description: "Maior preço da amostra."},
	"mean_brl":            {Type: "decimal", Unit: "R$ por unidade", Description: "Média da amostra, calculada pelo Abastevo. Vazio com menos de 5 postos."},
	"min_milli_brl":       {Type: "integer", Unit: "milésimos de real", Description: "Menor preço da amostra."},
	"max_milli_brl":       {Type: "integer", Unit: "milésimos de real", Description: "Maior preço da amostra."},
	"spread_milli_brl":    {Type: "integer", Unit: "milésimos de real", Description: "Diferença entre o maior e o menor preço da amostra."},
	"method":              {Type: "text", Description: "Versão do cálculo do resumo."},
	"page_url":            {Type: "url", Description: "Página do Abastevo com estes números; vazio quando ela não existe."},
	"source_url":          {Type: "url", Description: "Arquivo da ANP que deu origem à linha."},
	"source_checksum":     {Type: "text", Description: "Resumo criptográfico do arquivo da ANP."},
	"revision_id":         {Type: "text", Description: "Identificador da revisão da pesquisa no Abastevo."},
	"station_id":          {Type: "text", Description: "Identificador do posto no Abastevo; o mesmo da página do posto."},
	"display_name":        {Type: "text", Description: "Nome do posto."},
	"cnpj":                {Type: "text", Description: "CNPJ do posto no cadastro da ANP."},
	"municipality_code":   {Type: "text", Description: "Código IBGE do município."},
	"municipality_name":   {Type: "text", Description: "Nome do município no cadastro da ANP."},
	"state":               {Type: "text", Description: "Sigla do estado."},
	"operation_status":    {Type: "text", Description: "Situação do posto no cadastro da ANP."},
	"location_quality":    {Type: "text", Description: "Qualidade da localização do posto no Abastevo."},
	"address_street":      {Type: "text", Description: "Logradouro."},
	"address_number":      {Type: "text", Description: "Número."},
	"address_district":    {Type: "text", Description: "Bairro."},
	"address_postal_code": {Type: "text", Description: "CEP."},
	"latest_fuel_count":   {Type: "integer", Unit: "combustíveis", Description: "Combustíveis do posto com preço na última pesquisa."},
	"amount_milli_brl":    {Type: "integer", Unit: "milésimos de real", Description: "Preço encontrado no posto."},
	"amount_brl":          {Type: "text", Unit: "R$ por unidade", Description: "O mesmo preço em texto, como na página, com “R$” e vírgula decimal. Para contas, use amount_milli_brl."},
	"collected_on":        {Type: "date", Description: "Dia em que a ANP coletou o preço."},
	"window_start":        {Type: "date", Description: "Primeiro dia das semanas comparadas."},
	"window_end":          {Type: "date", Description: "Último dia das semanas comparadas."},
	"weeks_observed":      {Type: "integer", Unit: "semanas", Description: "Semanas com preço de gasolina comum no posto."},
	"weeks_at_least_one_percent_below_median": {Type: "integer", Unit: "semanas", Description: "Semanas com o preço pelo menos 1% abaixo da mediana do município."},
}

func columnNotes(names []string) []catalogColumn {
	columns := make([]catalogColumn, 0, len(names))
	for _, name := range names {
		column := catalogColumns[name]
		column.Name = name
		columns = append(columns, column)
	}
	return columns
}

// decimalBRL writes milli-BRL with a point and three decimals, the digits that
// the pages show.
func decimalBRL(milli int64) string { return fmt.Sprintf("%d.%03d", milli/1000, milli%1000) }

// summaryPlace is the name of a summary's place and the most specific page of
// this build that shows it, "" when no page does.
func (g *generator) summaryPlace(summary analytics.Summary) (name, uf, ibge, route string) {
	var candidates []string
	switch code := summary.Geography.Code; summary.Geography.Level {
	case analytics.LevelState:
		name, uf = ufName(code), code
		candidates = []string{g.fuelStateHref(summary.Fuel, code), stateRoute(code)}
	case analytics.LevelMunicipality:
		name, uf, ibge = municipalityLabel(code, ""), g.cityState[code], code
		candidates = []string{g.fuelCityHref(summary.Fuel, code)}
		if city := g.cities[code]; city != nil {
			name, uf = city.Name, city.UF
			candidates = append(candidates, city.Route)
		}
	default:
		name, candidates = "Brasil", []string{g.fuelHubs[summary.Fuel].Href, "/precos/"}
	}
	for _, candidate := range candidates {
		if _, ok := g.files[strings.TrimPrefix(candidate, "/")+"index.html"]; ok && candidate != "" {
			return name, uf, ibge, candidate
		}
	}
	return name, uf, ibge, ""
}

// writeStableDownloads writes the summary of the current survey and the
// catalog of every data file at addresses that do not change. The price pages
// are written before it, so page_url names only a page that exists.
func (g *generator) writeStableDownloads(summaries []analytics.Summary, latest *enterpriseexport.Revision, release string, hashed []downloadFile) error {
	sourceURL, checksum := "", ""
	if latest != nil {
		sourceURL, checksum = latest.SourceURL, latest.SourceChecksum
	}
	rows := make([][]string, 0, len(summaries))
	for _, summary := range orderedSummaries(summaries) {
		name, uf, ibge, route := g.summaryPlace(summary)
		mean, page := "", ""
		if value, ok := summaryMean(summary); ok {
			mean = decimalBRL(value)
		}
		if route != "" {
			page = g.siteURL + route
		}
		rows = append(rows, []string{
			summary.SurveyStart, summary.SurveyEnd, summary.Geography.Level, uf, ibge, name, summary.Fuel, summary.Unit,
			strconv.Itoa(summary.StationCount), decimalBRL(summary.MinMilliBRL), decimalBRL(summary.MaxMilliBRL), mean,
			page, sourceURL, checksum,
		})
	}
	body, _, err := writeCSV(stableSummaryColumns, rows)
	if err != nil {
		return err
	}
	if err := g.writeAsset(stableSummaryPath, body); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(g.dataCatalog(release, hashed), "", "  ")
	if err != nil {
		return err
	}
	g.stableDownloads = true
	return g.writeAsset(stableCatalogPath, append(raw, '\n'))
}

// catalogText is what the catalog says of a file of the release.
var catalogText = map[string]catalogDataset{
	"estacoes.csv": {ID: "postos", Title: "Postos do cadastro da ANP", Columns: columnNotes(stationColumns),
		Source:      catalogLink{Name: "ANP, cadastro de revendedores", URL: anpOpenDataURL},
		Description: "Uma linha por posto, com nome, CNPJ, endereço e situação no cadastro."},
	"precos.csv": {ID: "precos-ultima-pesquisa", Title: "Preços por posto na última pesquisa da ANP", Columns: columnNotes(priceColumns),
		Description: "Uma linha por posto e combustível, com o preço e o dia da coleta."},
	"resumos.csv": {ID: "resumos-da-versao", Title: "Resumos por lugar nesta versão dos dados", Columns: columnNotes(summaryColumns),
		Description: "Os mesmos resumos do arquivo de endereço estável, em milésimos de real e sem a média."},
	frequencyFile: {ID: "gasolina-frequencia", Title: "Gasolina comum abaixo da mediana, por posto", Columns: columnNotes(frequencyColumns),
		Description: "Em quantas das últimas semanas o preço do posto ficou pelo menos 1% abaixo da mediana do município."},
}

func (g *generator) dataCatalog(release string, hashed []downloadFile) dataCatalog {
	facts := g.currentSurvey(false)
	citation := "Fonte: ANP, Levantamento de Preços de Combustíveis"
	catalog := dataCatalog{
		Format: catalogFormat, Release: release, UpdatedOn: facts.Updated,
		Publisher: catalogLink{Name: "Abastevo", URL: g.siteURL + "/"}, Rights: dataLicenseNote, Notice: catalogNotice,
	}
	if facts.Start != "" {
		catalog.Survey = &catalogSurvey{Start: facts.Start, End: facts.End}
		citation += ", pesquisa de " + periodLabel(facts.Start, facts.End)
	}
	catalog.Citation = citation + ". Média calculada pelo Abastevo. Disponível em: [endereço da página]. Acesso em: [data]."
	catalog.Datasets = []catalogDataset{{
		ID: "resumos-ultima-pesquisa", Title: "Preços por lugar e combustível na última pesquisa da ANP",
		Description: "Uma linha por combustível no Brasil, em cada estado e em cada município da pesquisa, com menor preço, maior preço e média.",
		Columns:     columnNotes(stableSummaryColumns),
		Files:       []catalogFile{{URL: g.siteURL + "/" + stableSummaryPath, Format: "text/csv", Stable: true}},
	}}
	for _, file := range hashed {
		set, digest, rows := catalogText[path.Base(file.Href)], g.files[strings.TrimPrefix(file.Href, "/")], file.Rows
		set.Files = []catalogFile{{URL: g.siteURL + file.Href, Format: "text/csv", SHA256: digest.SHA256, Bytes: digest.Bytes, Rows: &rows}}
		catalog.Datasets = append(catalog.Datasets, set)
	}
	for i := range catalog.Datasets {
		set := &catalog.Datasets[i]
		set.Rights, set.Page = dataLicenseNote, g.siteURL+"/dados/"
		if set.Source.URL == "" {
			set.Source = catalogLink{Name: "ANP, Levantamento de Preços de Combustíveis", URL: anpPricesURL}
		}
	}
	if g.opts.LandingURL != "" {
		// The landing owns the toll file, so only its page is named here.
		catalog.Datasets = append(catalog.Datasets, catalogDataset{
			ID: "pedagios", Title: "Pedágios do Brasil", Description: "Preço dos pedágios por estado e rodovia, com a fonte e a data de cada um. O arquivo está na página.",
			Source: catalogLink{Name: "ANTT e OpenStreetMap", URL: "https://www.openstreetmap.org/copyright"},
			Rights: tollRights, Page: strings.TrimRight(g.opts.LandingURL, "/") + "/pedagios/",
		})
	}
	return catalog
}

// downloads are the files of /dados/ in the order of the page.
func (page dadosPage) downloads() []downloadFile {
	files := append(append([]downloadFile(nil), page.Stable...), page.Files...)
	if page.Manifest.Href != "" {
		files = append(files, page.Manifest)
	}
	return files
}

func (file downloadFile) format() string {
	if strings.HasSuffix(file.Href, ".json") {
		return "application/json"
	}
	return "text/csv"
}

var decimalAmount = regexp.MustCompile(`^\d+\.\d{3}$`)

// checkStableDownloads verifies both files of a release that declares them. An
// earlier release has neither and stays valid, so a rollback to it works.
func checkStableDownloads(dir string, files map[string]FileDigest, manifest Manifest, siteURL string) error {
	_, summary := files[stableSummaryPath]
	_, catalog := files[stableCatalogPath]
	if summary != manifest.StableDownloads || catalog != manifest.StableDownloads {
		return errors.New("portalcheck: stable data files do not match the manifest")
	}
	if !manifest.StableDownloads {
		return nil
	}
	rows, err := checkStableSummary(filepath.Join(dir, filepath.FromSlash(stableSummaryPath)), files, siteURL)
	if err != nil {
		return err
	}
	return checkCatalog(dir, files, siteURL, rows)
}

func checkStableSummary(path string, files map[string]FileDigest, siteURL string) (int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, errors.New("portalcheck: unreadable stable summary")
	}
	defer file.Close()
	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, stableSummaryColumns) {
		return 0, errors.New("portalcheck: stable summary header differs")
	}
	column := map[string]int{}
	for i, name := range header {
		column[name] = i
	}
	for rows := 0; ; rows++ {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return 0, errors.New("portalcheck: invalid stable summary row")
		}
		stations, err := strconv.Atoi(row[column["station_count"]])
		mean := row[column["mean_brl"]]
		if err != nil || stations < 1 || (mean != "") != (stations >= minMunicipality) {
			return 0, errors.New("portalcheck: stable summary mean breaks the minimum sample")
		}
		for _, name := range []string{"min_brl", "max_brl", "mean_brl"} {
			if value := row[column[name]]; !decimalAmount.MatchString(value) && (name != "mean_brl" || value != "") {
				return 0, fmt.Errorf("portalcheck: invalid %s in the stable summary", name)
			}
		}
		if page := row[column["page_url"]]; page != "" && !pageExists(files, page, siteURL) {
			return 0, errors.New("portalcheck: stable summary names a page that is not published")
		}
	}
}

// ownPath is the artifact path of an address of this site. A build without an
// origin writes root-relative addresses.
func ownPath(address, siteURL string) (string, bool) {
	if siteURL != "" {
		address = strings.TrimPrefix(address, siteURL)
	} else if parsed, err := url.Parse(address); err == nil {
		address = parsed.Path
	}
	return strings.TrimPrefix(address, "/"), strings.HasPrefix(address, "/")
}

func pageExists(files map[string]FileDigest, address, siteURL string) bool {
	path, ok := ownPath(address, siteURL)
	_, exists := files[path+"index.html"]
	return ok && exists
}

func checkCatalog(dir string, files map[string]FileDigest, siteURL string, summaryRows int) error {
	var catalog dataCatalog
	if err := decodeStrictFile(dir, stableCatalogPath, &catalog); err != nil {
		return errors.New("portalcheck: invalid data catalog")
	}
	if _, ok := files["dados/"+catalog.Release+"/manifest.json"]; !ok || catalog.Format != catalogFormat ||
		catalog.Citation == "" || catalog.Rights != dataLicenseNote {
		return errors.New("portalcheck: data catalog describes another release")
	}
	listed := map[string]bool{}
	for _, set := range catalog.Datasets {
		for _, file := range set.Files {
			path, ok := ownPath(file.URL, siteURL)
			digest, exists := files[path]
			if !ok || !exists || listed[path] || file.Stable != (path == stableSummaryPath) {
				return errors.New("portalcheck: data catalog names an unexpected file")
			}
			listed[path] = true
			if file.Stable {
				if file.SHA256 != "" || file.Bytes != 0 || file.Rows != nil {
					return errors.New("portalcheck: data catalog pins a stable file")
				}
				continue
			}
			if file.SHA256 != digest.SHA256 || file.Bytes != digest.Bytes || file.Rows == nil {
				return errors.New("portalcheck: data catalog digest mismatch")
			}
			if strings.HasSuffix(path, "/resumos.csv") && *file.Rows != summaryRows {
				return errors.New("portalcheck: stable summary has another number of rows")
			}
		}
	}
	for path := range files {
		if strings.HasPrefix(path, "dados/") && strings.HasSuffix(path, ".csv") && !listed[path] {
			return errors.New("portalcheck: data catalog misses a file")
		}
	}
	return nil
}
