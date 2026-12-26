package portalgen

import (
	"html"
	"strings"
	"testing"

	officialapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

const (
	historyBrazilPage = "precos/gasolina-comum/historico/index.html"
	historyStatePage  = "precos/gasolina-comum/historico/mt/index.html"
)

// The calendar of 104 weeks ends on 2026-10-11 and starts on 2024-10-20; the
// mean of week i is the base plus i.
func historyPortal(t *testing.T) (string, map[string]string) {
	t.Helper()
	// Week 51 is 52 weeks before the newest one and is a gap, as are the whole
	// of 2026-01 (weeks 63 to 66) for the state.
	brazil := append(weekRange(0, 50), weekRange(52, 103)...)
	state := append(weekRange(78, 102), 103)
	return generateTrendPortal(t, 104,
		trendSeries(officialapp.SeriesCountry, "", "GASOLINE_REGULAR", "L", trendPoints(5000, brazil...)),
		trendSeries(officialapp.SeriesState, "51", "GASOLINE_REGULAR", "L", trendPoints(5200, state...)),
		trendSeries(officialapp.SeriesState, "35", "GASOLINE_REGULAR", "L", trendPoints(5100, weekRange(79, 103)...)),
	)
}

func TestHistoryPagesShowChangesAndMonths(t *testing.T) {
	t.Parallel()
	out, pages := historyPortal(t)
	body, ok := pages[historyBrazilPage]
	if !ok {
		t.Fatal("no Brazil history page")
	}
	text := html.UnescapeString(plainText(body))
	for _, want := range []string{
		"Histórico do preço da gasolina comum no Brasil",
		// Newest week: mean 5103 on 2026-10-11.
		"R$ 5,103",
		// 4 weeks before: 13/09/2026, 5099; 12 weeks before: 5091.
		"13/09/2026 R$ 5,099 +R$ 0,004 (+0,1%)",
		"19/07/2026 R$ 5,091 +R$ 0,012 (+0,2%)",
		// 52 weeks before is the gap: no neighbour takes its place.
		"12/10/2025 Sem dado nesta semana",
		// October 2026 holds weeks 102 and 103: ten sellers each.
		"outubro 2 R$ 5,002 R$ 5,103 R$ 5,203",
		"não é preço ao vivo",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Brazil history misses %q: %s", want, text)
		}
	}
	head := parseHead(body)
	if head.Robots != robotsIndexable || head.Canonical != seoSite+"/precos/gasolina-comum/historico/" {
		t.Errorf("head: %+v", head)
	}
	if !strings.Contains(body, `"BreadcrumbList"`) || !strings.Contains(body, `"CollectionPage"`) {
		t.Error("no JSON-LD")
	}
	for _, link := range []string{
		`href="/precos/gasolina-comum/"`, `href="/precos/gasolina-comum/historico/mt/"`, `href="/precos/gasolina-comum/historico/sp/"`,
	} {
		if !strings.Contains(body, link) {
			t.Errorf("Brazil history misses %s", link)
		}
	}
	for _, path := range []string{"precos/gasolina-comum/index.html", "precos/gasolina-comum/mt/index.html", "precos/gasolina-comum/mt/cuiaba/index.html"} {
		if !strings.Contains(pages[path], `/historico/`) {
			t.Errorf("%s does not link a history page", path)
		}
	}
	sitemap := readPortal(t, out, "sitemaps/portal-precos-pt-BR-1.xml")
	if !strings.Contains(sitemap, seoSite+"/precos/gasolina-comum/historico/<") {
		t.Error("Brazil history is not in the sitemap")
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if _, err := VerifyLinkGraph(out, LinkGraphOptions{SiteURL: seoSite}); err != nil {
		t.Fatalf("link graph: %v", err)
	}
}

func TestHistoryGateIsTwentySixShownWeeks(t *testing.T) {
	t.Parallel()
	out, pages := historyPortal(t)
	// MT shows 26 weeks, SP 25.
	for path, want := range map[string]string{
		historyStatePage: robotsIndexable,
		"precos/gasolina-comum/historico/sp/index.html": "noindex,follow",
	} {
		body, ok := pages[path]
		if !ok {
			t.Fatalf("no page %s", path)
		}
		if got := parseHead(body).Robots; got != want {
			t.Errorf("%s robots = %q, want %q", path, got, want)
		}
	}
	if strings.Contains(readPortal(t, out, "sitemaps/portal-precos-pt-BR-1.xml"), "/historico/sp/") {
		t.Error("a gated page is in the sitemap")
	}
	// Weeks 78 to 103 of the state: nothing 52 weeks before, and months
	// before the first shown week are not listed.
	text := plainText(pages[historyStatePage])
	if !strings.Contains(text, "Sem dado nesta semana") || strings.Contains(text, "janeiro") {
		t.Errorf("state history: %s", text)
	}
}

func TestHistoryMonthWithoutWeeksIsAGap(t *testing.T) {
	t.Parallel()
	weeks := append(weekRange(0, 62), weekRange(67, 103)...)
	_, pages := generateTrendPortal(t, 104,
		trendSeries(officialapp.SeriesCountry, "", "GASOLINE_REGULAR", "L", trendPoints(5000, weeks...)))
	if text := plainText(pages[historyBrazilPage]); !strings.Contains(text, "janeiro Sem dado neste mês") {
		t.Errorf("gap month: %s", text)
	}
}

func TestHistoryPagesNeedTheSeries(t *testing.T) {
	t.Parallel()
	_, pages := generateTrendPortal(t, 0)
	for path, body := range pages {
		if strings.Contains(path, "historico") || strings.Contains(body, `/historico/`) {
			t.Errorf("%s has history without a series", path)
		}
	}
}

func TestVerifyRefusesAnIndexableHistoryBelowTheGate(t *testing.T) {
	t.Parallel()
	body := func(weeks, robots string) []byte {
		return []byte(`<meta name="robots" content="` + robots + `"><main data-observed-weeks="` + weeks + `">`)
	}
	for name, tc := range map[string]struct {
		body []byte
		ok   bool
	}{
		"enough":    {body("26", robotsIndexable), true},
		"gated":     {body("25", "noindex,follow"), true},
		"below":     {body("25", robotsIndexable), false},
		"unmarked":  {[]byte(`<meta name="robots" content="noindex,follow">`), false},
		"not a sum": {body("x", "noindex,follow"), false},
	} {
		if err := checkHistoryPage(historyStatePage, tc.body); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := checkHistoryPage("precos/mt/cuiaba/index.html", nil); err != nil {
		t.Errorf("a city route is not a history page: %v", err)
	}
}

func TestCityHistoryUsesImportedWeeksUnderExistingFuelRoute(t *testing.T) {
	t.Parallel()
	const city = "precos/gasolina-comum/mt/cuiaba/index.html"
	for _, n := range []int{25, 26, 104} {
		weeks := weekRange(104-n, 103)
		out, pages := generateTrendPortal(t, 104,
			trendSeries(officialapp.SeriesCity, ppCuiaba, "GASOLINE_REGULAR", "L", trendPoints(5300, weeks...)))
		body := plainText(pages[city])
		if body == "" || strings.Contains(body, "Preços por mês em 2026") != (n >= 26) {
			t.Errorf("%d weeks: wrong city table gate", n)
		}
		if n == 104 && !strings.Contains(body, "outubro 2 R$ 5,200 R$ 5,301 R$ 5,401") {
			t.Error("missing October 2024 beyond the 52-week chart")
		}
		if strings.Contains(pages["precos/gasolina-comum/mt/index.html"], "Preços por mês") {
			t.Error("leaked city history into state page")
		}
		report, err := Verify(out, VerifyOptions{SiteURL: seoSite})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("weeks=%d, pages=%d, portal bytes=%d, city fuel bytes=%d", n, report.Pages, report.Bytes, len(pages[city]))
		if _, err := VerifyLinkGraph(out, LinkGraphOptions{SiteURL: seoSite}); err != nil {
			t.Fatal(err)
		}
	}
}
