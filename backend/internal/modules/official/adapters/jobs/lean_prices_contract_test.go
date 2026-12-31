package jobs

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The week of the cases, from Sunday 2026-12-20 to Saturday 2026-12-26.
var leanPricesSunday = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

func leanPricesDay(offset int) time.Time { return leanPricesSunday.AddDate(0, 0, offset) }

func leanPricesTitles(title *[2]int) []string {
	if title == nil {
		return []string{"LEVANTAMENTO DE PREÇOS"}
	}
	return []string{fmt.Sprintf("PERÍODO: %s A %s", leanPricesDay(title[0]).Format(brazilianDay), leanPricesDay(title[1]).Format(brazilianDay))}
}

// A day that no reading of the text gives is the zero time, as parseCollected answers.
func TestLeanPricesWeekWindow(t *testing.T) {
	type in struct {
		Rows  [][2]*int `json:"rows"`
		Title *[2]int   `json:"title"`
	}
	type out struct {
		Kept      int    `json:"kept"`
		DateOrder int64  `json:"date_order"`
		Outside   int64  `json:"outside"`
		Title     string `json:"title"`
	}
	leancontract.Replay(t, "prices/week-window", func(c in) out {
		week := &weekSheet{sheet: anp.Sheet{Titles: leanPricesTitles(c.Title)}}
		for _, r := range c.Rows {
			var row normalizedRow
			if r[0] != nil {
				row.Row.CollectedOn = leanPricesDay(*r[0])
			}
			if r[1] != nil {
				row.MonthFirst = leanPricesDay(*r[1])
			}
			week.rows = append(week.rows, row)
		}
		week.keepWindow(leanPricesDay(0), leanPricesDay(6))
		for _, row := range week.rows {
			if day := row.Row.CollectedOn; day.Before(leanPricesDay(0)) || day.After(leanPricesDay(6)) {
				t.Errorf("a row of %s was kept", day)
			}
		}
		answer := out{
			Kept: len(week.rows), DateOrder: week.tally.Counts[odomain.RowDateOrder], Outside: week.tally.Counts[odomain.RowOutsideWeek],
		}
		if len(week.tally.Found) > 0 {
			answer.Title = week.tally.Found[0].Code
		}
		return answer
	})
}

func TestLeanPricesWeekPeriod(t *testing.T) {
	type in struct {
		Title *[2]int `json:"title"`
	}
	leancontract.Replay(t, "prices/week-period", func(c in) *[2]int {
		start, end, err := anp.Sheet{Titles: leanPricesTitles(c.Title)}.Period()
		if err != nil {
			return nil
		}
		days := func(day time.Time) int { return int(day.Sub(leanPricesSunday).Hours() / 24) }
		return &[2]int{days(start), days(end)}
	})
}

func TestLeanPricesWeekFolders(t *testing.T) {
	type in struct {
		Sunday int `json:"sunday"`
	}
	leancontract.Replay(t, "prices/week-folders", func(c in) [][2]string {
		sunday := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, c.Sunday)
		// Any day of the week leads to it.
		week := weekOf(sunday.AddDate(0, 0, c.Sunday%7).Add(23 * time.Hour))
		if !week.start.Equal(sunday) {
			t.Errorf("the week of %s starts on %s", sunday, week.start)
		}
		names := weekFileNames(detailPattern, week.start.Format(time.DateOnly), week.end.Format(time.DateOnly))
		files := [][2]string{}
		for _, file := range (&search{Discovery: Discovery{ListingBase: "https://anp.test/"}}).usualFiles(week) {
			folder, name, _ := strings.Cut(strings.TrimPrefix(file, "https://anp.test/"), "/")
			files = append(files, [2]string{folder, []string{"present", "old", "?"}[slices.Index(append(slices.Clone(names), name), name)]})
		}
		return files
	})
}

const leanPricesFolder = "https://anp.test/arquivos-lpc/"

// The addresses of the cases, by their number.
var leanPricesFiles = []string{
	leanPricesFolder + "2026/revendas_lpc_2026_12_20-2026_12_26.xlsx",
	leanPricesFolder + "2026/revendas_lpc_2026-12-20_2026-12-26.xlsx",
	leanPricesFolder + "2026/revendas_lpc_2026_12_20-2026_12_26-1.xlsx",
	leanPricesFolder + "2026/revendas_lpc_2026_12_20-2026_12_26-2.xlsx",
	leanPricesFolder + "2026/postos.xlsx",
	leanPricesFolder + "2026/postos-novo.xlsx",
	leanPricesFolder + "2026/revendas_lpc_2026_12_13-2026_12_19.xlsx",
	leanPricesFolder + "2026/postos-final.xlsx",
	leanPricesFolder + "2026/postos-outro.xlsx",
}

// The content of every address is known before, so nothing is asked for.
func TestLeanPricesWeekFile(t *testing.T) {
	type in struct {
		Stations  []int    `json:"stations"`
		Refused   string   `json:"refused"`
		Published *[2]int  `json:"published"`
		Guess     bool     `json:"guess"`
		Content   [][2]int `json:"content"`
		Ended     []int    `json:"ended"`
	}
	type out struct {
		Found  bool    `json:"found"`
		Held   string  `json:"held"`
		Queued *[2]int `json:"queued"`
	}
	allow := []source.Entry{{ID: "listed", Host: "anp.test", PathPrefix: "/arquivos-lpc/", Kind: source.KindListedWorkbook, FileGlob: "*.xlsx"}}
	leancontract.Replay(t, "prices/week-file", func(c in) out {
		var answer out
		s := &search{content: map[string]string{}, Discovery: Discovery{
			Fetch: &source.Fetcher{Allow: allow}, ListingBase: leanPricesFolder,
			Enqueue: func(_ context.Context, p ImportPayload, _ string) (bool, error) {
				file := slices.Index(leanPricesFiles, p.SourceURL)
				if slices.Contains(c.Ended, file) {
					return true, nil
				}
				if answer.Queued != nil {
					t.Errorf("two files were queued: %d and %d", answer.Queued[0], file)
				}
				content, err := strconv.Atoi(p.Checksum)
				if err != nil {
					t.Fatal(err)
				}
				answer.Queued = &[2]int{file, content}
				return false, nil
			},
		}}
		for _, file := range leanPricesFiles {
			s.content[file] = ""
		}
		for _, content := range c.Content {
			s.content[leanPricesFiles[content[0]]] = strconv.Itoa(content[1])
		}
		block := source.WeekLinks{Start: leanPricesDay(0), End: leanPricesDay(6)}
		for _, file := range c.Stations {
			block.Stations = append(block.Stations, leanPricesFiles[file])
		}
		switch c.Refused {
		case "a pdf":
			block.Refused = []string{leanPricesFolder + "2026/postos.pdf"}
		case "another folder":
			block.Refused = []string{"https://anp.test/outra-pasta/postos.xlsx"}
		}
		s.page.weeks = map[string][]source.WeekLinks{leanPricesSunday.Format(time.DateOnly): {block}}
		var published adapters.Sheet
		if c.Published != nil {
			published = adapters.Sheet{SourceURL: leanPricesFiles[c.Published[0]], Checksum: strconv.Itoa(c.Published[1])}
		}
		found, held, err := s.findWeek(context.Background(), weekOf(leanPricesSunday), published, c.Guess)
		if err != nil {
			t.Fatal(err)
		}
		answer.Found, answer.Held = found, held.code
		return answer
	})
}

// Without a page every looked-at week is found under its usual name, so the queue
// says which weeks were looked at.
func TestLeanPricesWeeksSearched(t *testing.T) {
	// The cases start from the number of weeks; the rule itself says the current and the previous one.
	if defaultRecentWeeks != 2 || maxRecentWeeks != 5 {
		t.Fatalf("a run looks at %d weeks and at most %d, the rule says 2 and 5", defaultRecentWeeks, maxRecentWeeks)
	}
	type in struct {
		Weeks     int     `json:"weeks"`
		Published [5]bool `json:"published"`
	}
	leancontract.Replay(t, "prices/weeks-searched", func(c in) []int {
		looked := []int{}
		ago := func(start time.Time) int { return int(leanPricesSunday.Sub(start).Hours() / 24 / 7) }
		s := &search{now: leanPricesSunday.Add(60 * time.Hour), content: map[string]string{}, Discovery: Discovery{
			ListingBase: leanPricesFolder,
			Enqueue: func(_ context.Context, p ImportPayload, _ string) (bool, error) {
				start, err := time.Parse(time.DateOnly, p.SurveyStart)
				looked = append(looked, ago(start))
				return false, err
			},
		}}
		s.Published = func(_ context.Context, start, _ time.Time) (adapters.Sheet, error) {
			if !c.Published[ago(start)] {
				return adapters.Sheet{}, nil
			}
			return adapters.Sheet{SourceURL: s.usualFiles(weekOf(start))[0], Checksum: "before"}, nil
		}
		for i := range 8 {
			for _, file := range s.usualFiles(weekOf(leanPricesDay(-7 * i))) {
				s.content[file] = "now"
			}
		}
		if err := s.run(context.Background(), c.Weeks); err != nil {
			t.Fatal(err)
		}
		return looked
	})
}
