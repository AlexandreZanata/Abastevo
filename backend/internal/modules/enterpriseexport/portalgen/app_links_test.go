package portalgen

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// B-BR-HIST-19 and B-BR-SEO-69: installed Android apps open every address that
// their manifest claims, so a page that the app has no screen for must have an
// address outside those patterns.

// appLinkClaims reports whether a path is claimed by the verified App Links of
// the Android manifest.
func appLinkClaims(t *testing.T) func(string) bool {
	t.Helper()
	raw, err := os.ReadFile("../../../../../app/src/main/AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	var patterns []*regexp.Regexp
	for _, match := range regexp.MustCompile(`android:(pathPattern|pathPrefix|path)="([^"]+)"`).FindAllStringSubmatch(string(raw), -1) {
		// A simple glob of Android: "." is any character and "*" repeats
		// the one before it; a prefix is literal.
		expression := "^" + regexp.QuoteMeta(match[2])
		if match[1] == "pathPattern" {
			expression = "^" + strings.NewReplacer(`\.`, ".", `\*`, "*").Replace(regexp.QuoteMeta(match[2]))
		}
		if match[1] != "pathPrefix" {
			expression += "$"
		}
		patterns = append(patterns, regexp.MustCompile(expression))
	}
	if len(patterns) == 0 {
		t.Fatal("no App Link pattern in the manifest")
	}
	return func(path string) bool {
		for _, pattern := range patterns {
			if pattern.MatchString(path) {
				return true
			}
		}
		return false
	}
}

func TestHistoryAndDatedBulletinAddressesStayInTheBrowser(t *testing.T) {
	t.Parallel()
	claims := appLinkClaims(t)
	// The matcher sees the addresses that the app does open.
	if !claims("/precos/gasolina-comum/mt/cuiaba/") || !claims("/precos/mt/cuiaba/") {
		t.Fatal("the matcher misses the city pages")
	}
	_, history := historyPortal(t)
	bulletins := portalPages(t, generatePricePortal(t, twoBulletinWeeks))
	checked := 0
	for _, pages := range []map[string]string{history, bulletins} {
		for path := range pages {
			route := "/" + strings.TrimSuffix(path, "index.html")
			if !strings.Contains(route, "/historico/") && !strings.HasPrefix(route, bulletinRoute) {
				continue
			}
			checked++
			if claims(route) {
				t.Errorf("an installed app takes over %s", route)
			}
		}
	}
	// Brazil and two states of history, the bulletin and its two dates.
	if checked < 6 {
		t.Fatalf("addresses checked = %d", checked)
	}
}
