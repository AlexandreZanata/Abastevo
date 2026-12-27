package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const pagePath = "/precos-de-combustiveis"

// weekOnPage writes one week as ANP does: the header and then the files.
func weekOnPage(header string, files ...string) string {
	block := "<p><strong>" + header + "</strong></p><ul>" +
		`<li><a href="/arquivos-lpc/2026/resumo.xlsx">Preços médios semanais: Brasil, regiões, estados e municípios</a></li>`
	for _, file := range files {
		block += `<li><a class="external-link" href="` + file + `">Preços por posto revendedor (combustíveis automotivos e GLP P13)</a></li>`
	}
	return block + "</ul>\n"
}

// survey is one ANP page with its files, a clock, and the weeks that the
// platform already published.
type survey struct {
	*discoveryServer
	URL       string
	Now       time.Time
	Published map[string]adapters.Sheet // by the first day of the week
	Ended     []string                  // the keys whose import already ended
	Enqueued  []ImportPayload
	Keys      []string
	Warnings  []string
	Second    *source.Root
}

func newSurvey(t *testing.T, now time.Time, page string, files ...string) *survey {
	t.Helper()
	bodies := map[string]string{pagePath: page}
	for _, file := range files {
		bodies[file] = "workbook " + file
	}
	server, srv := newDiscoveryServer(t, bodies, nil)
	return &survey{discoveryServer: server, URL: srv.URL, Now: now, Published: map[string]adapters.Sheet{}}
}

func (s *survey) discover(t *testing.T) error {
	t.Helper()
	d := Discovery{
		Fetch:       discoveryFetcher(t, s.URL),
		ListingBase: s.URL + "/arquivos-lpc/",
		ListingURL:  s.URL + pagePath,
		Second:      s.Second,
		Enqueue: func(_ context.Context, p ImportPayload, key string) (bool, error) {
			if slices.Contains(s.Ended, key) {
				return true, nil
			}
			s.Enqueued, s.Keys = append(s.Enqueued, p), append(s.Keys, key)
			return false, nil
		},
		Now:              func() time.Time { return s.Now },
		MissingWeekGrace: 3 * 24 * time.Hour,
		Published: func(_ context.Context, start, end time.Time) (adapters.Sheet, error) {
			if want := start.AddDate(0, 0, 6); start.Weekday() != time.Sunday || !end.Equal(want) {
				t.Errorf("asked for the week %s to %s", start, end)
			}
			return s.Published[start.Format(time.DateOnly)], nil
		},
		Warn: func(_ context.Context, code, message string, _ ...any) {
			s.Warnings = append(s.Warnings, code+" "+message)
		},
	}
	return d.Handle(context.Background(), jobs.Job{})
}

// files are the paths asked under the survey folder, in order.
func (s *survey) files() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.requests), func(path string) bool { return path == pagePath })
}

func (s *survey) publish(start, path, body string) {
	sum := sha256.Sum256([]byte(body))
	s.Published[start] = adapters.Sheet{SourceURL: s.URL + path, Checksum: "sha256:" + hex.EncodeToString(sum[:])}
}

// queued fails unless exactly these files were queued.
func (s *survey) queued(t *testing.T, paths ...string) {
	t.Helper()
	got := []string{}
	for _, p := range s.Enqueued {
		got = append(got, strings.TrimPrefix(p.SourceURL, s.URL))
	}
	if !slices.Equal(got, append([]string{}, paths...)) {
		t.Errorf("queued %v, want %v", got, paths)
	}
}

// told fails unless the error is the drift alert with every part in one line.
func told(t *testing.T, err error, parts ...string) {
	t.Helper()
	if !errors.Is(err, ErrSourceDrift) {
		t.Fatalf("error = %v, want ErrSourceDrift", err)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q does not say %q", err, part)
		}
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("error in more than one line: %q", err)
	}
}

func at(day string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", day)
	if err != nil {
		panic(err)
	}
	return t
}

// The page that ANP published, with the three turns of the year in the folders
// where each one really was. The clock stands on the Tuesday after the week.
func TestDiscoveryFindsEachTurnOfTheYearOnThePublishedPage(t *testing.T) {
	raw, err := os.ReadFile("../../../../../../data/fixtures/anp-listing-full.html")
	if err != nil {
		t.Fatal(err)
	}
	for start, file := range map[string]string{
		"2023-12-31": "/arquivos-lpc/2023/Revendas_LPC_2023.12.31_2024.01.06.xlsx",
		"2024-12-29": "/arquivos-lpc/2025/revendas_lpc_2024-12-29_2025-01-04.xlsx",
		"2025-12-28": "/arquivos-lpc/2026/revendas_lpc_2025-12-28_2026-01-03.xlsx",
	} {
		t.Run(start, func(t *testing.T) {
			s := newSurvey(t, at(start+" 12:00").AddDate(0, 0, 9), "", file)
			for _, days := range []int{7, 14, 21} {
				before := at(start+" 00:00").AddDate(0, 0, -days).Format(time.DateOnly)
				s.publish(before, "/arquivos-lpc/"+before, before)
			}
			s.set(pagePath, strings.ReplaceAll(string(raw), strings.TrimSuffix(source.ANPFilesBase, "arquivos-lpc/"), s.URL+"/"))
			if err := s.discover(t); err != nil {
				t.Fatal(err)
			}
			s.queued(t, file)
			if len(s.Enqueued) == 1 && s.Enqueued[0].SurveyStart != start {
				t.Errorf("payload = %+v", s.Enqueued[0])
			}
		})
	}
}

func TestDiscoveryTakesTheWeekThatCrossesTheYearFromThePage(t *testing.T) {
	for _, folder := range []string{"2026", "2027"} {
		t.Run(folder, func(t *testing.T) {
			file := "/arquivos-lpc/" + folder + "/revendas_lpc_2026_12_27-2027_01_02.xlsx"
			s := newSurvey(t, at("2027-01-02 12:00"), weekOnPage("27/12/2026 a 02/01/2027", file), file)
			if err := s.discover(t); err != nil {
				t.Fatal(err)
			}
			s.queued(t, file)
			if p := s.Enqueued[0]; p.SurveyStart != "2026-12-27" || p.SurveyEnd != "2027-01-02" {
				t.Errorf("payload = %+v", p)
			}
		})
	}
}

func TestDiscoveryFollowsANewFileNameOfThePage(t *testing.T) {
	file := "/arquivos-lpc/2026/precos_postos_semana_52.xlsx"
	s := newSurvey(t, at("2026-12-29 12:00"), weekOnPage("20/12/2026 a 26/12/2026", file), file)
	if err := s.discover(t); err != nil {
		t.Fatal(err)
	}
	s.queued(t, file)
	if s.requested("/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx") {
		t.Error("guessed a name although the page links the file")
	}
}

func TestDiscoveryHoldsAnAddressOutsideTheContract(t *testing.T) {
	var strange []string
	other := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		strange = append(strange, r.URL.Path)
	}))
	t.Cleanup(other.Close)
	const usual = "/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx"
	now, header := at("2026-12-27 12:00"), "20/12/2026 a 26/12/2026"

	t.Run("another host", func(t *testing.T) {
		s := newSurvey(t, now, weekOnPage(header, "https://dados.example/lpc/precos_postos_semana_52.xlsx"))
		told(t, s.discover(t), "unknown-address", "2026-12-20..2026-12-26", "https://dados.example/lpc/precos_postos_semana_52.xlsx")
		s.queued(t)
	})
	t.Run("another folder of the same host", func(t *testing.T) {
		moved := "/arquivos-precos/2026/precos_postos_semana_52.xlsx"
		s := newSurvey(t, now, weekOnPage(header, moved), moved)
		told(t, s.discover(t), "unknown-address", s.URL+moved)
		s.queued(t)
		if s.requested(moved) {
			t.Error("asked for a file outside the contract")
		}
	})
	t.Run("a redirect to another host", func(t *testing.T) {
		file := "/arquivos-lpc/2026/precos_postos_semana_52.xlsx"
		s := newSurvey(t, now, weekOnPage(header, file))
		s.redirect(file, other.URL+"/lpc/postos.xlsx")
		told(t, s.discover(t), "unknown-address", other.URL+"/lpc/postos.xlsx")
		s.queued(t)
	})
	t.Run("the usual name still answers", func(t *testing.T) {
		s := newSurvey(t, now, weekOnPage(header, "https://dados.example/lpc/postos.xlsx"), usual)
		if err := s.discover(t); err != nil {
			t.Fatal(err)
		}
		s.queued(t, usual)
	})
	t.Run("a week that is already published", func(t *testing.T) {
		s := newSurvey(t, now, weekOnPage(header, "https://dados.example/lpc/postos.xlsx"))
		s.publish("2026-12-20", usual, "workbook")
		if err := s.discover(t); err != nil {
			t.Fatal(err)
		}
	})
	if len(strange) != 0 {
		t.Errorf("the other host was asked for %v", strange)
	}
}

func TestDiscoveryTellsAFileThatIsNotAWorkbook(t *testing.T) {
	file := "/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.csv"
	s := newSurvey(t, at("2026-12-27 12:00"), weekOnPage("20/12/2026 a 26/12/2026", file), file)
	told(t, s.discover(t), "unreadable-format", file)
	s.queued(t)
	if s.requested(file) {
		t.Error("asked for a file that the import cannot read")
	}
}

func TestDiscoveryTellsAPageWithoutWeekLinks(t *testing.T) {
	names := []string{
		"/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx",
		"/arquivos-lpc/2026/revendas_lpc_2026-12-20_2026-12-26.xlsx",
	}
	for name, page := range map[string]string{
		"only a script":    `<html><script>location.reload()</script></html>`,
		"an error page":    `<h1>Site em manutenção</h1>`,
		"weeks, no files":  weekOnPage("20/12/2026 a 26/12/2026"),
		"an empty answer":  ``,
		"files, no weeks":  `<a href="` + names[0] + `">Preços por posto</a>`,
		"only coming days": weekOnPage("20/12/2027 a 26/12/2027", "/arquivos-lpc/2027/postos.xlsx"),
	} {
		t.Run(name, func(t *testing.T) {
			s := newSurvey(t, at("2026-12-27 12:00"), page)
			told(t, s.discover(t), "no-week-links")
			for _, name := range names {
				if !s.requested(name) {
					t.Errorf("did not try %s", name)
				}
			}
			s.set(names[1], "workbook")
			told(t, s.discover(t), "no-week-links")
			s.queued(t, names[1])
		})
	}
}

// Without the page only the two usual names are tried, in the folders of the
// years that the week touches.
func TestDiscoveryWithoutThePageTriesTheUsualNames(t *testing.T) {
	usual := []string{
		"/arquivos-lpc/2027/revendas_lpc_2027_01_03-2027_01_09.xlsx",
		"/arquivos-lpc/2027/revendas_lpc_2027-01-03_2027-01-09.xlsx",
		"/arquivos-lpc/2027/revendas_lpc_2026_12_27-2027_01_02.xlsx",
		"/arquivos-lpc/2027/revendas_lpc_2026-12-27_2027-01-02.xlsx",
		"/arquivos-lpc/2026/revendas_lpc_2026_12_27-2027_01_02.xlsx",
		"/arquivos-lpc/2026/revendas_lpc_2026-12-27_2027-01-02.xlsx",
	}
	for name, prepare := range map[string]func(*survey){
		"not found":          func(s *survey) { s.statuses = map[string]int{pagePath: http.StatusNotFound} },
		"out of order":       func(s *survey) { s.statuses = map[string]int{pagePath: http.StatusBadGateway} },
		"moved to a new one": func(s *survey) { s.redirect(pagePath, "https://dados.example/lpc") },
		"too large":          func(s *survey) { s.set(pagePath, strings.Repeat("x", maxListingBytes+1)) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSurvey(t, at("2027-01-05 12:00"), "")
			prepare(s)
			for _, start := range []string{"2026-12-06", "2026-12-13", "2026-12-20"} {
				s.publish(start, "/arquivos-lpc/2026/"+start+".xlsx", start)
			}
			if err := s.discover(t); err != nil {
				t.Fatalf("inside the grace: %v", err)
			}
			if got := s.files(); !slices.Equal(got, usual) {
				t.Errorf("asked for %v, want %v", got, usual)
			}
			if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "official.listing-unreadable") {
				t.Errorf("warnings = %q", s.Warnings)
			}
			s.Now = at("2027-01-06 00:01")
			told(t, s.discover(t), "source-gone", "2026-12-27..2027-01-02", "/arquivos-lpc/2027/", "/arquivos-lpc/2026/")
			s.publish("2026-12-27", usual[2], "workbook")
			if err := s.discover(t); err != nil {
				t.Fatalf("the week is published: %v", err)
			}
		})
	}
}

// ANP skipped a week a while ago. When the page is away, the most recent week
// that is over decides alone, on every day of the week.
func TestDiscoveryWithoutThePageForgivesAnOldGap(t *testing.T) {
	for _, today := range []string{"2026-12-27", "2026-12-29", "2026-12-30", "2027-01-02"} {
		t.Run(today, func(t *testing.T) {
			s := newSurvey(t, at(today+" 12:00"), "")
			s.statuses = map[string]int{pagePath: http.StatusBadGateway}
			for _, start := range []string{"2026-11-29", "2026-12-13", "2026-12-20"} {
				s.publish(start, "/arquivos-lpc/2026/"+start+".xlsx", start)
			}
			if err := s.discover(t); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDiscoveryTellsALateSurvey(t *testing.T) {
	const last = "/arquivos-lpc/2026/revendas_lpc_2026_12_13-2026_12_19.xlsx"
	// The last block has a typing error in its year: it is no newer survey.
	page := weekOnPage("13/12/2026 a 19/12/2026", last) + weekOnPage("29/11/2026 a 05/12/2027", last) +
		weekOnPage("06/12/2026 a 12/12/2026", "/arquivos-lpc/2026/revendas_lpc_2026_12_06-2026_12_12.xlsx")
	for days, late := range map[int]bool{4: false, 10: false, 11: false, 12: true, 30: true, 90: true} {
		t.Run(fmt.Sprint(days), func(t *testing.T) {
			s := newSurvey(t, at("2026-12-19 00:00").AddDate(0, 0, days), page, last)
			for _, start := range []string{"2026-11-22", "2026-11-29", "2026-12-06", "2026-12-13"} {
				s.publish(start, last, "workbook "+last)
			}
			err := s.discover(t)
			if !late {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			told(t, err, "survey-late", "2026-12-13..2026-12-19", fmt.Sprintf("%d days", days))
		})
	}
}

func TestLateSurveyFollowsTheContract(t *testing.T) {
	if c := loadANPSourceContract(t); c.MaxLatestWeekAgeDays != maxSurveyAgeDays {
		t.Errorf("the worker waits %d days, the contract says %d", maxSurveyAgeDays, c.MaxLatestWeekAgeDays)
	}
}

// ANP skipped a week: the next one enters, and the gap is said once.
func TestDiscoveryTellsAGapOnce(t *testing.T) {
	const newest, before = "/arquivos-lpc/2027/revendas_lpc_2027_01_03-2027_01_09.xlsx", "/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx"
	s := newSurvey(t, at("2027-01-12 12:00"),
		weekOnPage("03/01/2027 a 09/01/2027", newest)+weekOnPage("20/12/2026 a 26/12/2026", before), newest, before)
	for _, start := range []string{"2026-12-06", "2026-12-13", "2026-12-20"} {
		s.publish(start, before, "workbook "+before)
	}
	if err := s.discover(t); err != nil {
		t.Fatal(err)
	}
	s.queued(t, newest)
	if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "official.survey-gap") || !strings.Contains(s.Warnings[0], "2026-12-27..2027-01-02") {
		t.Fatalf("warnings = %q", s.Warnings)
	}
	s.publish("2027-01-03", newest, "workbook "+newest)
	if err := s.discover(t); err != nil || len(s.Warnings) != 1 {
		t.Fatalf("the next day: %v, warnings %q", err, s.Warnings)
	}
}

func TestDiscoveryHoldsAnotherPeriod(t *testing.T) {
	const file = "/arquivos-lpc/2026/precos_postos_semana_52.xlsx"
	const usual = "/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx"
	page := weekOnPage("21/12/2026 a 27/12/2026", file)
	t.Run("held with both dates", func(t *testing.T) {
		s := newSurvey(t, at("2026-12-28 12:00"), page, file)
		told(t, s.discover(t), "period-changed", "2026-12-21", "2026-12-27")
		s.queued(t)
		if s.requested(file) {
			t.Error("asked for the file of another period")
		}
	})
	t.Run("two weeks in one", func(t *testing.T) {
		s := newSurvey(t, at("2026-12-28 12:00"), weekOnPage("13/12/2026 a 26/12/2026", file), file)
		told(t, s.discover(t), "period-changed", "2026-12-13", "2026-12-26")
		s.queued(t)
	})
	// ANP typed Monday to Sunday twice in November 2025 above normal weeks.
	t.Run("a typing error above the usual name", func(t *testing.T) {
		s := newSurvey(t, at("2026-12-28 12:00"), weekOnPage("21/12/2026 a 27/12/2026", usual), usual)
		if err := s.discover(t); err != nil {
			t.Fatal(err)
		}
		s.queued(t, usual)
		if p := s.Enqueued[0]; p.SurveyStart != "2026-12-20" || p.SurveyEnd != "2026-12-26" {
			t.Errorf("payload = %+v", p)
		}
	})
	t.Run("a week that is already published", func(t *testing.T) {
		s := newSurvey(t, at("2026-12-28 12:00"), page, file)
		s.publish("2026-12-20", usual, "workbook")
		if err := s.discover(t); err != nil {
			t.Fatal(err)
		}
	})
}

func TestDiscoveryWithSeveralFilesInOneWeek(t *testing.T) {
	const folder = "/arquivos-lpc/2026/"
	const usual = folder + "revendas_lpc_2026_12_20-2026_12_26.xlsx"
	for name, c := range map[string]struct {
		files map[string]string // path to body
		order []string
		want  string // empty: held
	}{
		"the same bytes": {
			files: map[string]string{usual: "a", folder + "postos.xlsx": "a"},
			order: []string{usual, folder + "postos.xlsx"}, want: usual,
		},
		"a later correction": {
			files: map[string]string{usual: "a", folder + "revendas_lpc_2026_12_20-2026_12_26-1.xlsx": "b"},
			order: []string{usual, folder + "revendas_lpc_2026_12_20-2026_12_26-1.xlsx"},
			want:  folder + "revendas_lpc_2026_12_20-2026_12_26-1.xlsx",
		},
		"the last of two corrections": {
			files: map[string]string{usual: "a", folder + "revendas_lpc_2026-12-20_2026-12-26-2.xlsx": "c", folder + "revendas_lpc_2026_12_20-2026_12_26-1.xlsx": "b"},
			order: []string{folder + "revendas_lpc_2026-12-20_2026-12-26-2.xlsx", folder + "revendas_lpc_2026_12_20-2026_12_26-1.xlsx", usual},
			want:  folder + "revendas_lpc_2026-12-20_2026-12-26-2.xlsx",
		},
		"the file of another week": {
			files: map[string]string{usual: "a", folder + "revendas_lpc_2026_12_13-2026_12_19.xlsx": "b"},
			order: []string{folder + "revendas_lpc_2026_12_13-2026_12_19.xlsx", usual}, want: usual,
		},
		"one of them does not exist": {
			files: map[string]string{usual: "a"},
			order: []string{folder + "postos.xlsx", usual}, want: usual,
		},
		"two unrelated names": {
			files: map[string]string{usual: "a", folder + "postos.xlsx": "b"},
			order: []string{usual, folder + "postos.xlsx"},
		},
		// Without dates "-1" may be the next week, as in October 2025.
		"two names without dates": {
			files: map[string]string{folder + "revendas_lpc.xlsx": "a", folder + "revendas_lpc-1.xlsx": "b"},
			order: []string{folder + "revendas_lpc.xlsx", folder + "revendas_lpc-1.xlsx"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSurvey(t, at("2026-12-27 12:00"), weekOnPage("20/12/2026 a 26/12/2026", c.order...))
			for path, body := range c.files {
				s.set(path, body)
			}
			err := s.discover(t)
			if c.want == "" {
				told(t, err, append([]string{"two-station-files", "2026-12-20..2026-12-26"}, c.order...)...)
				s.queued(t)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			s.queued(t, c.want)
		})
	}
}

// Somebody chose one of the two by hand: the week waits for nothing any more,
// and the chosen file is still followed.
func TestDiscoveryKeepsThePublishedFileBesideAnother(t *testing.T) {
	const chosen, other = "/arquivos-lpc/2026/postos_a.xlsx", "/arquivos-lpc/2026/postos_b.xlsx"
	s := newSurvey(t, at("2026-12-27 12:00"), weekOnPage("20/12/2026 a 26/12/2026", other, chosen), chosen, other)
	told(t, s.discover(t), "two-station-files")
	s.publish("2026-12-20", chosen, "workbook "+chosen)
	if err := s.discover(t); err != nil {
		t.Fatal(err)
	}
	if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "official.second-station-file 2026-12-20..2026-12-26") {
		t.Errorf("warnings = %q", s.Warnings)
	}
	s.set(chosen, "corrected workbook")
	if err := s.discover(t); err != nil {
		t.Fatal(err)
	}
	s.queued(t, chosen, chosen)
	if len(s.Keys) == 2 && s.Keys[0] == s.Keys[1] {
		t.Error("the corrected file has the key of the old one")
	}
}

// ANP corrected the file under another name. The first file still stands under
// its usual one, and must not come back when the page is away or links nothing.
func TestDiscoveryNeverGuessesAnotherFileForAPublishedWeek(t *testing.T) {
	const usual = "/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx"
	const corrected = "/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26-1.xlsx"
	const before = "/arquivos-lpc/2026/revendas_lpc_2026_12_13-2026_12_19.xlsx"
	for name, prepare := range map[string]func(*survey){
		"the page is away":         func(s *survey) { s.statuses = map[string]int{pagePath: http.StatusBadGateway} },
		"the week left the page":   func(s *survey) { s.set(pagePath, weekOnPage("13/12/2026 a 19/12/2026", before)) },
		"the link does not answer": func(s *survey) { s.statuses = map[string]int{corrected: http.StatusNotFound} },
		"the header has a mistake": func(s *survey) { s.set(pagePath, weekOnPage("21/12/2026 a 27/12/2026", "/arquivos-lpc/2026/p.xlsx")) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSurvey(t, at("2026-12-28 12:00"), weekOnPage("20/12/2026 a 26/12/2026", corrected), usual, corrected, before)
			for _, start := range []string{"2026-11-29", "2026-12-06", "2026-12-13"} {
				s.publish(start, "/arquivos-lpc/2026/before.xlsx", "workbook "+before)
			}
			s.publish("2026-12-20", corrected, "workbook "+corrected)
			prepare(s)
			if err := s.discover(t); err != nil {
				t.Fatal(err)
			}
			s.queued(t)
		})
	}
	t.Run("its own address is still followed", func(t *testing.T) {
		s := newSurvey(t, at("2026-12-28 12:00"), "", usual)
		s.statuses = map[string]int{pagePath: http.StatusBadGateway}
		for _, start := range []string{"2026-11-29", "2026-12-06", "2026-12-13"} {
			s.publish(start, before, "workbook "+before)
		}
		s.publish("2026-12-20", usual, "the first workbook")
		if err := s.discover(t); err != nil {
			t.Fatal(err)
		}
		s.queued(t, usual)
	})
}

// ANP copied the block of the last week, changed the dates and forgot the link.
// The import of that file ended a week ago, so the queue has nothing to do and
// no job would ever say that the new week is missing.
func TestDiscoveryTellsAWeekWhoseFileWasAlreadyImported(t *testing.T) {
	const last, usual = "/arquivos-lpc/2026/revendas_lpc_2026_12_13-2026_12_19.xlsx", "/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx"
	before := weekOnPage("13/12/2026 a 19/12/2026", last)
	s := newSurvey(t, at("2026-12-19 12:00"), before, last)
	if err := s.discover(t); err != nil {
		t.Fatal(err)
	}
	s.queued(t, last)
	s.Ended, s.Enqueued = s.Keys, nil
	s.publish("2026-12-13", last, "workbook "+last)

	s.Now = at("2026-12-26 12:00")
	s.set(pagePath, weekOnPage("20/12/2026 a 26/12/2026", last)+before)
	told(t, s.discover(t), "listed-not-imported", "2026-12-20..2026-12-26", last)
	s.queued(t)
	// The right file may stand under its usual name.
	s.set(usual, "workbook "+usual)
	if err := s.discover(t); err != nil {
		t.Fatal(err)
	}
	s.queued(t, usual)
	if p := s.Enqueued[0]; p.SurveyStart != "2026-12-20" || p.SurveyEnd != "2026-12-26" {
		t.Errorf("payload = %+v", p)
	}
	// Once the week has its prices, the wrong link is no problem.
	s.publish("2026-12-20", usual, "workbook "+usual)
	s.Ended, s.Enqueued = append(s.Ended, s.Keys...), nil
	if err := s.discover(t); err != nil {
		t.Fatal(err)
	}
	s.queued(t)
}

// The release before this one ended the job of a held week as done.
func TestDiscoveryTellsAWeekThatAnEarlierReleaseHeld(t *testing.T) {
	const file = "/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx"
	for name, status := range map[string]int{"on the page": http.StatusOK, "without the page": http.StatusBadGateway} {
		t.Run(name, func(t *testing.T) {
			s := newSurvey(t, at("2026-12-30 12:00"), weekOnPage("20/12/2026 a 26/12/2026", file), file)
			if err := s.discover(t); err != nil {
				t.Fatal(err)
			}
			s.Ended, s.Enqueued = s.Keys, nil
			if status != http.StatusOK {
				s.statuses = map[string]int{pagePath: status}
			}
			err := s.discover(t)
			told(t, err, "listed-not-imported", "2026-12-20..2026-12-26", file)
			if strings.Contains(err.Error(), "source-gone") {
				t.Errorf("the file exists: %v", err)
			}
			s.queued(t)
		})
	}
}

// The import needs it to know a refused content without a download.
func TestDiscoverySaysWhichContentItFound(t *testing.T) {
	const file = "/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx"
	s := newSurvey(t, at("2026-12-27 12:00"), weekOnPage("20/12/2026 a 26/12/2026", file), file)
	if err := s.discover(t); err != nil {
		t.Fatal(err)
	}
	s.queued(t, file)
	if got := s.Enqueued[0].Checksum; !strings.HasPrefix(got, "sha256:") || !strings.HasSuffix(s.Keys[0], got) {
		t.Errorf("checksum = %q, key %q", got, s.Keys[0])
	}
}

func TestDiscoveryTellsAListedFileThatDoesNotExist(t *testing.T) {
	const file = "/arquivos-lpc/2026/revendas_lpc_semana_52.xlsx"
	s := newSurvey(t, at("2026-12-29 12:00"), weekOnPage("20/12/2026 a 26/12/2026", file))
	if err := s.discover(t); err != nil {
		t.Fatalf("inside the grace: %v", err)
	}
	s.Now = at("2026-12-30 00:01")
	told(t, s.discover(t), "file-missing", "2026-12-20..2026-12-26", file)
	usual := "/arquivos-lpc/2026/revendas_lpc_2026-12-20_2026-12-26.xlsx"
	s.set(usual, "workbook")
	if err := s.discover(t); err != nil {
		t.Fatalf("the usual name exists: %v", err)
	}
	s.queued(t, usual)
}

// A week that waited longer than the two scheduled ones still enters.
func TestDiscoveryLooksBackForWeeksThatAreMissing(t *testing.T) {
	file := func(start, end string) string {
		return "/arquivos-lpc/2026/revendas_lpc_" + start + "-" + end + ".xlsx"
	}
	third, fourth, sixth := file("2026_12_06", "2026_12_12"), file("2026_11_29", "2026_12_05"), file("2026_11_15", "2026_11_21")
	present, last := file("2026_12_20", "2026_12_26"), file("2026_12_13", "2026_12_19")
	s := newSurvey(t, at("2026-12-22 12:00"), weekOnPage("13/12/2026 a 19/12/2026", last)+
		weekOnPage("06/12/2026 a 12/12/2026", third)+weekOnPage("29/11/2026 a 05/12/2026", fourth)+
		weekOnPage("22/11/2026 a 28/11/2026")+weekOnPage("15/11/2026 a 21/11/2026", sixth), last, third, fourth, sixth)
	s.publish("2026-12-13", last, "workbook "+last)
	s.publish("2026-11-29", fourth, "workbook "+fourth)
	if err := s.discover(t); err != nil {
		t.Fatal(err)
	}
	s.queued(t, last, third)
	if s.requested(present) != true || s.requested(fourth) || s.requested(sixth) {
		t.Errorf("asked for %v", s.files())
	}
}

// ANP moved a file that is already published: the same bytes are not news.
func TestDiscoveryDoesNotQueuePublishedBytesFromAnotherAddress(t *testing.T) {
	const old, moved = "/arquivos-lpc/2026/revendas_lpc_2026_12_27-2027_01_02.xlsx", "/arquivos-lpc/2027/revendas_lpc_2026_12_27-2027_01_02.xlsx"
	s := newSurvey(t, at("2027-01-05 12:00"), weekOnPage("27/12/2026 a 02/01/2027", moved), moved)
	s.publish("2026-12-27", old, "workbook "+moved)
	if err := s.discover(t); err != nil {
		t.Fatal(err)
	}
	s.queued(t)
	s.set(moved, "corrected workbook")
	if err := s.discover(t); err != nil {
		t.Fatal(err)
	}
	s.queued(t, moved)
}

func TestDiscoveryStillRetriesWhenAFileDoesNotAnswer(t *testing.T) {
	const moved, busy = "https://dados.example/postos.xlsx", "/arquivos-lpc/2026/revendas_lpc_2026_12_13-2026_12_19.xlsx"
	s := newSurvey(t, at("2026-12-26 12:00"), weekOnPage("20/12/2026 a 26/12/2026", moved)+weekOnPage("13/12/2026 a 19/12/2026", busy))
	s.statuses = map[string]int{busy: http.StatusTooManyRequests}
	err := s.discover(t)
	if !errors.Is(err, source.ErrBadStatus) {
		t.Fatalf("error = %v, want retryable ErrBadStatus", err)
	}
	told(t, err, "unknown-address", moved)
}
