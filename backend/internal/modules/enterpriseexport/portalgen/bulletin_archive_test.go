package portalgen

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

// B-BR-SEO-69: one dated bulletin per survey week of the export window.

// twoBulletinWeeks makes week 2 rank Cuiabá and Várzea Grande (with a fifth
// station seen only that week) and drops Várzea Grande from week 3, so it has
// no current pages.
func twoBulletinWeeks(stations *[]enterpriseexport.Station, prices *[]enterpriseexport.Price) {
	extra := (*stations)[6] // POSTO VARZEA 1
	extra.StationID, extra.DisplayName = ppID(15), "POSTO VARZEA 5"
	*stations = append(*stations, extra)
	kept := (*prices)[:0]
	for _, price := range *prices {
		varzea := price.StationID >= ppID(11) && price.StationID <= ppID(14)
		if varzea && strings.HasPrefix(price.PriceID, "pp-") && strings.Contains(price.PriceID, "-3-") {
			continue
		}
		kept = append(kept, price)
	}
	*prices = append(kept, enterpriseexport.Price{
		PriceID: "pp-15-2-GASOLINE_REGULAR", RevisionID: "00000000-0000-4000-b000-000000000902",
		StationID: ppID(15), FuelProduct: "GASOLINE_REGULAR", Unit: "L", AmountMilliBRL: 5900,
		Currency: "BRL", CollectedOn: "2026-10-06",
	})
}

const (
	archiveOld = "precos/boletim-gasolina/2026-10-10/index.html"
	archiveNew = "precos/boletim-gasolina/2026-10-17/index.html"
)

func TestBulletinArchiveHasOneNoindexPagePerQualifyingWeek(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, twoBulletinWeeks)
	pages := portalPages(t, out)
	dated := 0
	for path := range pages {
		if strings.HasPrefix(path, "precos/boletim-gasolina/2") {
			dated++
		}
	}
	// Week 1 ranks only Cuiabá.
	if dated != 2 || pages[archiveOld] == "" || pages[archiveNew] == "" {
		t.Fatalf("dated pages = %d", dated)
	}
	old := pages[archiveOld]
	head := parseHead(old)
	if head.Robots != "noindex,follow" || head.Canonical != seoSite+"/precos/boletim-gasolina/2026-10-10/" ||
		head.Title != "Boletim da gasolina – ANP 10/10/2026" {
		t.Errorf("head = %+v", head)
	}
	text := plainText(old[strings.Index(old, `<main id="conteudo"`):strings.Index(old, "</main>")])
	for _, want := range []string{
		"Boletim da gasolina de 10/10/2026", "04/10/2026 a 10/10/2026",
		"Várzea Grande (MT) R$ 6,140 5", "Cuiabá (MT) R$ 6,150 6", "Não é preço ao vivo",
		// A cited address must outlive the dated page.
		"Como citar", "pesquisa de 04/10/2026 a 10/10/2026. Médias da amostra calculadas pelo Abastevo: " + seoSite + bulletinRoute + " ",
		"Este endereço por data sai do ar",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("archive misses %q: %s", want, text)
		}
	}
	if strings.Contains(text, "Comparativo") {
		t.Errorf("archive holds other text: %s", text)
	}
	// A city without a page in this build is named but not linked.
	if strings.Contains(old, "/mt/varzea-grande/") {
		t.Error("the archive links a missing city page")
	}
	if !strings.Contains(old, `href="/precos/gasolina-comum/mt/cuiaba/"`) || !strings.Contains(old, `href="/precos/boletim-gasolina/"`) ||
		!strings.Contains(old, `href="/precos/boletim-gasolina/2026-10-17/"`) {
		t.Error("the archive lacks its links")
	}
	current := pages["precos/boletim-gasolina/index.html"]
	for _, date := range []string{"2026-10-10", "2026-10-17"} {
		if !strings.Contains(current, `href="/precos/boletim-gasolina/`+date+`/"`) {
			t.Errorf("the bulletin does not link %s", date)
		}
	}
	if strings.Contains(readPortal(t, out, "sitemaps/portal-precos-pt-BR-1.xml"), "/boletim-gasolina/2026-") {
		t.Error("a dated bulletin is in the sitemap")
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if _, err := VerifyLinkGraph(out, LinkGraphOptions{SiteURL: seoSite}); err != nil {
		t.Fatalf("link graph: %v", err)
	}
	if again := portalPages(t, generatePricePortal(t, twoBulletinWeeks)); again[archiveOld] != old {
		t.Error("two builds of the same snapshot differ")
	}
}

func TestBulletinArchiveNeedsTheBulletin(t *testing.T) {
	t.Parallel()
	withoutSaoPaulo := func(_ *[]enterpriseexport.Station, prices *[]enterpriseexport.Price) {
		kept := (*prices)[:0]
		for _, price := range *prices {
			if price.FuelProduct == "GASOLINE_REGULAR" && price.StationID >= ppID(21) {
				continue
			}
			kept = append(kept, price)
		}
		*prices = kept
	}
	for path := range portalPages(t, generatePricePortal(t, withoutSaoPaulo)) {
		if strings.HasPrefix(path, "precos/boletim-gasolina/") {
			t.Errorf("unexpected %s", path)
		}
	}
}

func TestVerifyRefusesAnIndexableDatedBulletin(t *testing.T) {
	t.Parallel()
	const path = "precos/boletim-gasolina/2026-10-10/index.html"
	page := func(robots string) []byte { return []byte(`<meta name="robots" content="` + robots + `">`) }
	if err := checkBulletinArchive(path, page(robotsIndexable)); err == nil {
		t.Error("an indexable dated bulletin passed")
	}
	if err := checkBulletinArchive(path, page("noindex,follow")); err != nil {
		t.Error(err)
	}
	if err := checkBulletinArchive("precos/boletim-gasolina/index.html", page(robotsIndexable)); err != nil {
		t.Error(err)
	}
}
