package portalgen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The two products share IBGE and the landing slug contract, but neither
// promises that a given municipality is present in a particular release.
func marketDestination(code string) string {
	switch {
	case code == "BR":
		return "/mercado/"
	case knownUF(code):
		return "/mercado/" + strings.ToLower(code) + "/"
	default:
		if city, ok := ibgeTable()[code]; ok && city.N != "" {
			return "/mercado/" + strings.ToLower(city.U) + "/" + ibgeCitySlug(code) + "/"
		}
	}
	return ""
}

// Key the allowlist by the exact referring price page. A link valid for
// one city must not make it a valid destination for a different IBGE code.
func marketDestinations(routes map[string]string) (map[string]string, error) {
	paths := make(map[string]string, len(routes))
	for code, route := range routes {
		if route == "" || marketDestination(code) != route {
			return nil, fmt.Errorf("portalgen: invalid Mercado destination")
		}
		paths["precos/"+strings.TrimPrefix(route, "/mercado/")+"index.html"] = route
	}
	return paths, nil
}

// exchangeRoutes records the actual price path only if there is a survey
// sample. The return link is independent of ANP coverage.
func (g *generator) exchangeRoutes(code, pricePath string, sampled bool) string {
	canonical := marketDestination(code)
	if canonical == "" || pricePath != "/precos/"+strings.TrimPrefix(canonical, "/mercado/") {
		return ""
	}
	if sampled {
		g.priceRoutes[code] = pricePath
	}
	if target := g.opts.MarketRoutes[code]; target == canonical {
		g.marketRoutes[code] = target
		return target
	}
	return ""
}

type routeIndex struct {
	Version int               `json:"version"`
	Routes  map[string]string `json:"routes"`
}

// ReadMarketRoutes reads a frozen landing's mercado/routes.json and requires
// each destination to be present in that same build. No network or crawling.
func ReadMarketRoutes(path string) (map[string]string, error) {
	index, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer index.Close()
	const limit = 1 << 20
	info, err := index.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("portalgen: invalid Mercado index file")
	}
	reader := json.NewDecoder(io.LimitReader(index, limit+1))
	reader.DisallowUnknownFields()
	var data routeIndex
	if reader.Decode(&data) != nil || data.Version != 1 || data.Routes == nil || reader.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("portalgen: invalid Mercado index")
	}
	if _, err := marketDestinations(data.Routes); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for _, route := range data.Routes {
		page, err := root.Stat(strings.TrimPrefix(route, "/mercado/") + "index.html")
		if err != nil || !page.Mode().IsRegular() || page.Size() == 0 {
			return nil, fmt.Errorf("portalgen: missing landing page %s", route)
		}
	}
	return data.Routes, nil
}

// WritePriceRoutes replaces the external route index atomically after Generate
// succeeds. The caller chooses which complete release supplies the next landing.
func WritePriceRoutes(path string, routes map[string]string) error {
	if routes == nil {
		routes = map[string]string{}
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".price-routes-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(routeIndex{Version: 1, Routes: routes}); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

const priceRouteFile = "precos/market-routes.json"

func (g *generator) publishPriceRoutes() error {
	if g.opts.LandingURL == "" || g.opts.LandingURL != g.siteURL || g.opts.OfficialOnly {
		return nil
	}
	raw, err := json.Marshal(routeIndex{Version: 1, Routes: g.priceRoutes})
	if err != nil {
		return err
	}
	return g.writeAsset(priceRouteFile, append(raw, '\n'))
}

// The previous release may predate this optional file. If present, it
// must have the exact v1 shape and list only matching local destinations.
func verifyPriceRoutes(body []byte, files map[string]FileDigest) error {
	var index routeIndex
	if len(body) > 1<<20 || json.Unmarshal(body, &index) != nil || index.Version != 1 || index.Routes == nil {
		return fmt.Errorf("portalcheck: invalid price index")
	}
	canonical, err := json.Marshal(index)
	if err != nil || !bytes.Equal(body, append(canonical, '\n')) {
		return fmt.Errorf("portalcheck: noncanonical price index")
	}
	for code, path := range index.Routes {
		market := marketDestination(code)
		if market == "" || path != "/precos/"+strings.TrimPrefix(market, "/mercado/") {
			return fmt.Errorf("portalcheck: mismatched price destination")
		}
		if _, ok := files[strings.TrimPrefix(path, "/")+"index.html"]; !ok {
			return fmt.Errorf("portalcheck: missing price destination")
		}
	}
	return nil
}
