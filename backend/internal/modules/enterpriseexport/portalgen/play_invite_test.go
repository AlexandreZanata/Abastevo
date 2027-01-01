package portalgen

import (
	"html"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestPlayInviteRequiresPublicPriceOrStationOnSharedSite(t *testing.T) {
	t.Parallel()
	const site = "https://abastevo.com.br"
	snapshot := writeSEOFixture(t)
	writeOfficialFixture(t, snapshot)
	retargetOfficialFixture(t, snapshot)
	for _, tc := range []struct {
		name, site, landing string
		indexable, enabled  bool
	}{
		{"public", site, site, true, true},
		{"preview", site, site, false, false},
		{"standalone", site, "", true, false},
		{"other landing", site, seoSite, true, false},
		{"other domain", seoSite, seoSite, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "portal")
			if _, err := Generate(Options{SnapshotDir: snapshot, OutputDir: out, Indexable: tc.indexable, SiteURL: tc.site, LandingURL: tc.landing}); err != nil {
				t.Fatal(err)
			}
			pages := portalPages(t, out)
			checkPlayInvites(t, pages, tc.enabled)
			for path, body := range pages {
				global := tc.site == site && tc.landing == site
				if strings.Count(body, `<footer class="footer">`) != 1 || strings.Contains(body, `class="footer-states"`) != global {
					t.Fatalf("unexpected global navigation on %s", path)
				}
				if global {
					_, footer, _ := strings.Cut(body, `<footer class="footer">`)
					if strings.Count(footer, "<li>") != 27 || strings.Count(footer, "<nav ") != 6 || !strings.Contains(footer, "https://developers.abastevo.com.br/developers/") {
						t.Fatalf("incomplete site footer on %s", path)
					}
				}
			}
			for path, body := range pages {
				for _, asset := range []string{"/assets/navigation.20813bbe.css", "/assets/navigation.04319bdd.js"} {
					if shared := tc.site == tc.landing; shared != strings.Contains(body, asset) {
						t.Fatalf("unexpected navigation assets for %s", path)
					}
				}
			}
			if tc.enabled {
				if _, err := Verify(out, VerifyOptions{SiteURL: site}); err != nil {
					t.Fatal(err)
				}
				if _, err := VerifyLinkGraph(out, LinkGraphOptions{SiteURL: site}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func checkPlayInvites(t *testing.T, pages map[string]string, enabled bool) {
	t.Helper()
	links := regexp.MustCompile(`(?s)<a [^>]*href="(https://play\.google\.com/[^"]+)"[^>]*>.*?<span>([^<]+)<small class="invite-wide">[^<]+</small></span>\s*</a>`)
	type market struct{ prices, stations, action string }
	markets := []market{
		{"precos/", "postos/", "Ver na Google Play"},
		{"en/fuel-prices/", "en/stations/", "View on Google Play"},
		{"es/precios/", "es/estaciones/", "Ver en Google Play"},
	}
	seen := map[string]int{}
	for path, body := range pages {
		family, action := "", ""
		if enabled && strings.Contains(body, `content="`+robotsIndexable+`"`) {
			if path == "consultar/index.html" || path == "fiscalizacao/index.html" {
				family, action = strings.TrimSuffix(path, "/index.html"), "Ver na Google Play"
			}
			for _, locale := range markets {
				switch {
				case strings.HasPrefix(path, locale.prices):
					family, action = "prices", locale.action
				case strings.HasPrefix(path, locale.stations):
					family, action = "station", locale.action
				}
			}
		}
		if enabled && strings.Contains(body, `content="`+robotsIndexable+`"`) && (path == "forum/index.html" || path == "en/forum/index.html" || path == "es/foro/index.html") {
			matches := links.FindAllStringSubmatch(body, -1)
			if len(matches) != 1 || html.UnescapeString(matches[0][1]) != playURL("forum") || !strings.Contains(matches[0][0], `referrerpolicy="no-referrer"`) || !strings.Contains(body, `class="journal-app"`) {
				t.Fatalf("missing private forum campaign on %s", path)
			}
			continue
		}
		if family == "" {
			if strings.Contains(body, "play.google.com") || strings.Contains(body, `class="app-invite"`) {
				t.Fatalf("unexpected Play promotion on %s", path)
			}
			continue
		}
		if family == "station" || family == "prices" {
			seen[family+action]++
		}
		matches := links.FindAllStringSubmatch(body, -1)
		if len(matches) != 1 || strings.Count(body, `class="app-invite"`) != 1 {
			t.Fatalf("expected a single Play invitation on %s, got %d", path, len(matches))
		}
		tag, href, label := matches[0][0], html.UnescapeString(matches[0][1]), matches[0][2]
		want := "https://play.google.com/store/apps/details?id=com.abastevo&referrer=utm_source%3Dabastevo_site%26utm_medium%3Dweb%26utm_campaign%3D" + family
		if !strings.Contains(body, `class="invite-map" src="/assets/art/invite-map-930w.a13d62ce.webp"`) || !strings.Contains(tag, `fill="#4285f4"`) || href != want || label != action || !strings.Contains(tag, `referrerpolicy="no-referrer"`) || !strings.Contains(tag, `rel="noopener noreferrer"`) {
			t.Fatalf("%s must not leak the page, station, city or fuel: %s", path, tag)
		}
		at := strings.Index(body, tag)
		if at < strings.Index(body, "<h1") || at > strings.Index(body, "</main>") {
			t.Fatalf("expected the link after the page title and inside main on %s", path)
		}
	}
	if enabled && len(seen) != len(markets)*2 {
		t.Fatalf("missing station or price coverage in the fixture: %v", seen)
	}
}
