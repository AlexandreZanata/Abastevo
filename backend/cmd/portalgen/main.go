// Command portalgen writes a private static portal candidate from one frozen
// enterprise export. It performs no database, API or source access.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "portalgen:", err)
		os.Exit(1)
	}
}

func run() error {
	var snapshot, out string
	var maxPages int
	var maxBytes int64
	var indexable bool
	var searchJS, siteURL, landingURL string
	var officialOnly bool
	flag.StringVar(&snapshot, "snapshot", "", "frozen export candidate directory")
	flag.StringVar(&out, "out", "", "new private portal output directory")
	flag.IntVar(&maxPages, "max-pages", 0, "maximum HTML pages (zero uses the generator default)")
	flag.Int64Var(&maxBytes, "max-bytes", 0, "maximum output bytes (default 2 GiB)")
	flag.BoolVar(&indexable, "indexable", false, "allow indexing (candidate builds default to noindex)")
	flag.StringVar(&siteURL, "site-url", "", "public origin for sitemap/robots (required with --indexable)")
	flag.StringVar(&searchJS, "search-js", "", "compiled portal search JavaScript (optional)")
	flag.StringVar(&landingURL, "landing-url", "", "landing origin for shared header/footer links (optional)")
	flag.BoolVar(&officialOnly, "official-only", false, "emit only the admitted official-records slice (no price/station/search/download routes)")
	preview := flag.Bool("anp-preview", false, "local noindex review using the pinned ANP workbook (run from backend)")
	marketIndex := flag.String("market-routes", "", "landing's published mercado/routes.json beside its pages")
	priceIndex := flag.String("price-routes", "", "write v1 survey destinations outside the portal artifact")
	flag.Parse()
	if *preview {
		if indexable || snapshot != "" || officialOnly || landingURL != "" || siteURL != "" {
			return fmt.Errorf("--anp-preview requires a standalone noindex build")
		}
		dir, err := os.MkdirTemp("", "anp-review-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		raw, err := os.ReadFile("../data/samples/" + reviewWorkbook)
		if err != nil {
			return err
		}
		if err := reviewSnapshot(raw, dir); err != nil {
			return err
		}
		snapshot = dir
		siteURL, landingURL = "http://localhost", "http://localhost"
		if searchJS == "" {
			searchJS = "../landing/dist/portal-search.js"
		}
	}
	if snapshot == "" || out == "" {
		return fmt.Errorf("--snapshot or --anp-preview and --out are required")
	}
	var market map[string]string
	if *marketIndex != "" {
		routes, err := portalgen.ReadMarketRoutes(*marketIndex)
		if err != nil {
			return err
		}
		market = routes
	}
	result, err := portalgen.Generate(portalgen.Options{
		MarketRoutes: market,
		SnapshotDir:  snapshot, OutputDir: out,
		MaxPages: maxPages, MaxBytes: maxBytes, Indexable: indexable,
		SiteURL: siteURL, SearchScriptPath: searchJS, OfficialOnly: officialOnly,
		LandingURL: landingURL,
	})
	if err != nil {
		return err
	}
	if *priceIndex != "" {
		if err := portalgen.WritePriceRoutes(*priceIndex, result.PriceRoutes); err != nil {
			return err
		}
	}
	fmt.Printf("portal: %d pages, %d files, %d bytes, %s\n",
		result.Pages, result.Files, result.Bytes, result.ContentSHA256)
	return nil
}
