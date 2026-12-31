package portalgen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

var updatedDay = regexp.MustCompile(`<time datetime="(\d{4}-\d{2}-\d{2})">([^<]+)</time>`)

// checkSurvey compares the page node with the visible source line.
func checkSurvey(t *testing.T, path, body, kind, period, day, visible string) {
	t.Helper()
	node := pageGraph(t, path, body)[kind]
	if node == nil {
		t.Fatalf("%s has no %s", path, kind)
	}
	if node["temporalCoverage"] != period || node["dateModified"] != day {
		t.Errorf("%s: coverage %v and date %v, want %s and %s", path, node["temporalCoverage"], node["dateModified"], period, day)
	}
	source, _ := node["isBasedOn"].(map[string]any)
	link, _ := source["url"].(string)
	if link == "" || !strings.Contains(body, `href="`+link+`"`) {
		t.Errorf("%s: the source %q is not linked on the page", path, link)
	}
	if publisher, _ := node["publisher"].(map[string]any); publisher["@id"] != seoSite+"/#organization" {
		t.Errorf("%s: publisher %v", path, node["publisher"])
	}
	found := updatedDay.FindAllStringSubmatch(body, -1)
	if len(found) != 1 || found[0][1] != day || found[0][2] != visible {
		t.Errorf("%s shows the dates %v, want %s", path, found, visible)
	}
}

func TestPricePagesStateOneDatePeriodAndSource(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, twoBulletinWeeks)
	pages := portalPages(t, out)
	sitemaps := ""
	for _, locale := range []string{"pt-BR", "en", "es"} {
		for _, family := range []string{"hubs", "precos"} {
			sitemaps += readPortal(t, out, "sitemaps/portal-"+family+"-"+locale+"-1.xml")
		}
	}
	const week = "2026-10-11/2026-10-17"
	for path, visible := range map[string]string{
		"precos/index.html": "18/10/2026", "precos/mt/index.html": "18/10/2026", "precos/mt/cuiaba/index.html": "18/10/2026",
		"precos/gasolina-comum/index.html": "18/10/2026", "precos/gasolina-comum/mt/index.html": "18/10/2026",
		"precos/gasolina-comum/mt/cuiaba/index.html": "18/10/2026", "precos/etanol-ou-gasolina/index.html": "18/10/2026",
		"precos/boletim-gasolina/index.html": "18/10/2026",
		"en/fuel-prices/index.html":          "Oct 18, 2026", "en/fuel-prices/mt/cuiaba/index.html": "Oct 18, 2026", "en/fuel-prices/regular-gasoline/index.html": "Oct 18, 2026",
		"es/precios/mt/index.html": "18/10/2026", "es/precios/gasolina-comun/mt/index.html": "18/10/2026",
	} {
		checkSurvey(t, path, pages[path], "CollectionPage", week, "2026-10-18", visible)
		route := "/" + strings.TrimSuffix(path, "index.html")
		if !strings.Contains(sitemaps, "<loc>"+seoSite+route+"</loc>\n    <lastmod>2026-10-18</lastmod>") {
			t.Errorf("%s: the sitemap has another date", path)
		}
	}
	// A dated bulletin speaks of its own week.
	checkSurvey(t, archiveOld, pages[archiveOld], "WebPage", "2026-10-04/2026-10-10", "2026-10-11", "11/10/2026")
	for path, body := range pages {
		if strings.Contains(body, `"@type":"Dataset"`) && path != "dados/index.html" && path != "en/data/index.html" && path != "es/datos/index.html" {
			t.Errorf("%s has a Dataset", path)
		}
	}
}

func TestHistoryPagesStateTheirFirstAndLastWeek(t *testing.T) {
	t.Parallel()
	_, pages := historyPortal(t)
	weeks := trendWeeks(104)
	for path, first := range map[string]int{
		"precos/gasolina-comum/historico/index.html":    0,
		"precos/gasolina-comum/historico/mt/index.html": 78,
	} {
		checkSurvey(t, path, pages[path], "CollectionPage", weeks[first].SurveyStart+"/2026-10-17", "2026-10-18", "18/10/2026")
	}
}

func TestPagesOfOtherDataDoNotNameTheSurvey(t *testing.T) {
	t.Parallel()
	pages := portalPages(t, generateSEOPortal(t, true))
	checked := 0
	for path, body := range pages {
		other := false
		for _, prefix := range []string{"forum/", "en/forum/", "es/foro/", "consultar/", "en/search/", "es/buscar/", "fiscalizacao/", "en/enforcement/", "es/fiscalizacion/", "metodologia/", "precos/mt/rondonopolis/", "en/fuel-prices/mt/rondonopolis/"} {
			other = other || strings.HasPrefix(path, prefix)
		}
		if !other {
			continue
		}
		checked++
		for _, field := range []string{`"isBasedOn"`, `"temporalCoverage"`} {
			if strings.Contains(body, field) {
				t.Errorf("%s has %s", path, field)
			}
		}
		// A forum post keeps the date of its own text.
		if !strings.Contains(path, "for") && strings.Contains(body, `"dateModified"`) {
			t.Errorf("%s has a date of the survey", path)
		}
	}
	if checked < 8 {
		t.Fatalf("only %d pages checked", checked)
	}
}

// A new build of the same survey is not fresh data.
func TestTheBuildDayIsNeverTheDataDay(t *testing.T) {
	t.Parallel()
	dates := []string{}
	for _, built := range []string{"2026-10-24T12:00:00Z", "2026-11-30T23:30:00Z"} {
		dir := writePricePagesSnapshot(t, nil)
		path := filepath.Join(dir, "manifest.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var manifest enterpriseexport.Manifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			t.Fatal(err)
		}
		manifest.BuiltAt = built
		writeJSON(t, path, manifest)
		out := filepath.Join(t.TempDir(), "portal")
		if _, err := Generate(Options{SnapshotDir: dir, OutputDir: out, Indexable: true, SiteURL: seoSite, LandingURL: seoSite}); err != nil {
			t.Fatal(err)
		}
		body := readPortal(t, out, "precos/mt/cuiaba/index.html")
		date, _ := pageGraph(t, "city", body)["CollectionPage"]["dateModified"].(string)
		dates = append(dates, date)
		if label := publicationLabel(built); !strings.HasSuffix(label, " UTC") || !strings.Contains(body, "Publicação Abastevo: "+label) {
			t.Errorf("the publication time %q has no zone on the page", label)
		}
	}
	if dates[0] != "2026-10-18" || dates[1] != dates[0] {
		t.Errorf("dates %v", dates)
	}
}

// The import runs at 00:00 UTC, when Brazil still has the day before
// (docs/backend/anp-ingestion.md).
func TestTheDataDayIsTheOneInBrasilia(t *testing.T) {
	t.Parallel()
	for instant, want := range map[string]string{
		"2026-10-18T00:00:29Z": "2026-10-17", "2026-10-18T02:59:59Z": "2026-10-17", "2026-10-18T03:00:00Z": "2026-10-18",
		"2026-10-17T21:00:29-03:00": "2026-10-17", "2026-10-18": "", "": "",
	} {
		if got := dayInBrazil(instant); got != want {
			t.Errorf("dayInBrazil(%q) = %q, want %q", instant, got, want)
		}
	}

	dir, out := writePricePagesSnapshot(t, nil), filepath.Join(t.TempDir(), "portal")
	rewriteStable(t, dir, "revisions.jsonl", "2026-10-18T12:00:00Z", "2026-10-18T00:00:29Z")
	if _, err := Generate(Options{SnapshotDir: dir, OutputDir: out, Indexable: true, SiteURL: seoSite, LandingURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	for path, visible := range map[string]string{
		"precos/index.html":           "Dados atualizados no Abastevo em 17/10/2026.",
		"precos/mt/cuiaba/index.html": "Dados atualizados no Abastevo em 17/10/2026.",
		"en/fuel-prices/index.html":   "Abastevo updated this data on Oct 17, 2026.",
		"es/precios/mt/index.html":    "Datos actualizados en Abastevo el 17/10/2026.",
	} {
		body := readPortal(t, out, path)
		if !strings.Contains(htmlTag.ReplaceAllString(body, ""), visible) {
			t.Errorf("%s does not say %q", path, visible)
		}
		if node := pageGraph(t, path, body)["CollectionPage"]; node["dateModified"] != "2026-10-17" {
			t.Errorf("%s: dateModified %v", path, node["dateModified"])
		}
	}
	data := readPortal(t, out, "dados/index.html")
	if node := pageGraph(t, "data", data)["Dataset"]; node["dateModified"] != "2026-10-17" {
		t.Errorf("Dataset: dateModified %v", node["dateModified"])
	}
	if day := readCatalog(t, out).UpdatedOn; day != "2026-10-17" {
		t.Errorf("catalog: updated_on %s", day)
	}
	if !strings.Contains(readPortal(t, out, "sitemaps/portal-precos-pt-BR-1.xml"), "<loc>"+seoSite+"/precos/mt/cuiaba/</loc>\n    <lastmod>2026-10-17</lastmod>") {
		t.Error("the sitemap has another day")
	}
}

func TestUnknownDataDayIsLeftOut(t *testing.T) {
	t.Parallel()
	g := &generator{siteURL: seoSite, buildDate: "2026-10-24"}
	node := g.collectionNode(pageBase{Survey: surveyFacts{Start: "2026-10-11", End: "2026-10-17"}}, nil)
	if _, ok := node["dateModified"]; ok || node["temporalCoverage"] != "2026-10-11/2026-10-17" {
		t.Errorf("node %v", node)
	}
	if facts := revisionSurvey(enterpriseexport.Revision{SurveyStart: "2026-10-11", SurveyEnd: "bad"}, false); facts.Updated != "" {
		t.Errorf("facts %+v", facts)
	}
	if facts := g.currentSurvey(true); facts != (surveyFacts{}) {
		t.Errorf("a build without a survey states %+v", facts)
	}
}

// The time on the revision line of a station page is when Abastevo imported the
// survey: ANP publishes no such time, so the line must not say that it did.
func TestStationPagesNameTheImportTimeAsAnImport(t *testing.T) {
	t.Parallel()
	pages := portalPages(t, generatePricePortal(t, twoBulletinWeeks))
	for prefix, want := range map[string]string{
		"postos/": "importação no Abastevo: ", "en/stations/": "Import into Abastevo:", "es/estaciones/": "Importación en Abastevo:",
	} {
		seen := 0
		for path, body := range pages {
			if !strings.HasPrefix(path, prefix+"00000000-") || !strings.Contains(body, `class="muted source-url"`) {
				continue
			}
			seen++
			for _, wrong := range []string{"publicação na fonte", "Publicação na fonte", "Publication by the source", "Publicación en la fuente"} {
				if strings.Contains(body, wrong) {
					t.Errorf("%s calls the import time %q", path, wrong)
				}
			}
			if !strings.Contains(body, want) {
				t.Errorf("%s does not say %q", path, want)
			}
		}
		if seen == 0 {
			t.Errorf("no station page under %s", prefix)
		}
	}
}
