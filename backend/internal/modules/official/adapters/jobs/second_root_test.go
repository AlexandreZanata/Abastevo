package jobs

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
)

const (
	secondPage = "/arquivos-precos/precos-de-combustiveis"
	secondFile = "/arquivos-precos/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx"
)

// movedSurvey is a survey whose second root has the page and the file of the
// newest week, while the first page answers with a status.
func movedSurvey(t *testing.T, status int) *survey {
	t.Helper()
	s := newSurvey(t, at("2026-12-29 12:00"), "", secondFile)
	s.set(secondPage, weekOnPage("20/12/2026 a 26/12/2026", secondFile))
	s.statuses = map[string]int{pagePath: status}
	for _, start := range []string{"2026-11-29", "2026-12-06", "2026-12-13"} {
		s.publish(start, "/arquivos-lpc/2026/"+start+".xlsx", start)
	}
	allow := discoveryFetcher(t, s.URL).Allow
	for i := range allow {
		allow[i].PathPrefix = "/arquivos-precos" + allow[i].PathPrefix
	}
	s.Second = &source.Root{ListingURL: s.URL + secondPage, FilesBase: s.URL + "/arquivos-precos/arquivos-lpc/", Allow: allow}
	return s
}

// ANP moved the survey there for two days in December 2026, without a redirect.
func TestDiscoveryFollowsTheSurveyToTheSecondRoot(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusGone} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			s := movedSurvey(t, status)
			if err := s.discover(t); err != nil {
				t.Fatal(err)
			}
			s.queued(t, secondFile)
			if len(s.Warnings) != 1 || !strings.HasPrefix(s.Warnings[0], "official.known-second-address ") || !strings.Contains(s.Warnings[0], secondPage) {
				t.Errorf("warnings = %q", s.Warnings)
			}
		})
	}
}

// A page that is out of order says nothing about its address.
func TestDiscoveryLeavesTheSecondRootAloneWhileTheFirstOneIsBroken(t *testing.T) {
	for name, prepare := range map[string]func(*survey){
		"out of order": func(*survey) {},
		"redirected":   func(s *survey) { s.redirect(pagePath, "https://dados.example/lpc") },
		"no weeks": func(s *survey) {
			s.statuses = nil
			s.set(pagePath, "<html><p>maintenance</p></html>")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := movedSurvey(t, http.StatusInternalServerError)
			prepare(s)
			_ = s.discover(t) // Without the page the week is late, which other tests check.
			s.queued(t)
			if asked := slices.ContainsFunc(s.files(), func(path string) bool { return strings.HasPrefix(path, "/arquivos-precos/") }); asked {
				t.Errorf("asked for %v", s.files())
			}
		})
	}
}

// Without a second page that has weeks, the usual names of the first root are
// tried, as before.
func TestDiscoveryWithoutBothPagesTriesTheUsualNames(t *testing.T) {
	for name, prepare := range map[string]func(*survey){
		"both away": func(s *survey) { s.statuses[secondPage] = http.StatusNotFound },
		"second without weeks": func(s *survey) {
			s.set(secondPage, "<html><p>maintenance</p></html>")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := movedSurvey(t, http.StatusNotFound)
			prepare(s)
			const usual = "/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx"
			s.set(usual, "workbook")
			if err := s.discover(t); err != nil {
				t.Fatal(err)
			}
			s.queued(t, usual)
			if len(s.Warnings) != 1 || !strings.HasPrefix(s.Warnings[0], "official.listing-unreadable ") {
				t.Errorf("warnings = %q", s.Warnings)
			}
		})
	}
}

// The second root opens its own folder and nothing else.
func TestTheSecondRootOpensNoOtherAddress(t *testing.T) {
	s := movedSurvey(t, http.StatusNotFound)
	s.statuses[secondFile] = http.StatusNotFound // Or its usual name would find it.
	s.set(secondPage, weekOnPage("20/12/2026 a 26/12/2026", "https://dados.example/revendas_lpc_2026_12_20-2026_12_26.xlsx"))
	told(t, s.discover(t), "unknown-address", "dados.example")
	s.queued(t)
}
