package jobs

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// search is one run of discovery (B-BR-SOURCE-01 to 05).
type search struct {
	Discovery
	now      time.Time
	page     surveyPage
	content  map[string]string // checksum by address, empty when it answers 404
	problems []string          // what a person has to look at
}

// surveyPage is what the ANP page says about each week, by its Sunday.
type surveyPage struct {
	links  []source.WeekLinks
	weeks  map[string][]source.WeekLinks
	newest surveyWeek // the last one with a station file
	err    error      // why the page cannot be read
}

// hold is one reason that keeps a week out, with what a person needs to see.
type hold struct{ code, detail string }

func (s *search) run(ctx context.Context, weeks int) error {
	s.readPage(ctx)
	if s.page.err == nil && s.page.newest.end.IsZero() {
		s.tell("", hold{odomain.HoldNoWeekLinks, s.ListingURL})
	}
	searched := weeks
	if s.Published != nil {
		searched = maxRecentWeeks
	}
	newest := s.page.newest
	checkedOverdue, fresh := false, false
	for i := range searched {
		week := weekOf(s.now.AddDate(0, 0, -7*i))
		published, err := s.published(ctx, week)
		if err != nil {
			return s.end(err)
		}
		have := published.SourceURL != ""
		if have && week.end.After(newest.end) {
			newest = week
		}
		overdue := s.overdue(s.now, week)
		if have && i >= weeks {
			checkedOverdue = checkedOverdue || overdue
			continue
		}
		found, held, err := s.findWeek(ctx, week, published, i < weeks || s.page.err != nil)
		// A published week waits for nothing.
		if held.code != "" && !have && (overdue || held.code != odomain.HoldFileMissing) {
			s.tell(week.String(), held)
		}
		if err != nil {
			return s.end(err)
		}
		if found && week.end.After(newest.end) {
			newest = week
		}
		if overdue && !checkedOverdue {
			// Only the most recent overdue week decides: older weeks are
			// corrections, and their absence was already reported.
			checkedOverdue = true
			if s.page.err != nil && !found && !have && held.code == "" {
				s.tell(week.String(), hold{odomain.HoldSourceGone, s.usualNames(week)})
			}
		}
		if !found && !have && fresh && held.code == "" && s.page.olderThan(week) {
			s.warn(ctx, "official.survey-gap", "ANP published no station file for "+week.String())
		}
		// The newer week is told only until it is published, so a gap is said once.
		fresh = fresh || found && !have && s.Published != nil
	}
	if s.page.err == nil && !s.page.newest.end.IsZero() {
		if age := int(s.now.UTC().Truncate(24*time.Hour).Sub(newest.end).Hours() / 24); age > maxSurveyAgeDays {
			s.tell(newest.String(), hold{odomain.HoldSurveyLate, fmt.Sprintf("it ended %d days ago", age)})
		}
	}
	return s.end(nil)
}

func (s *search) tell(week string, held hold) {
	s.problems = append(s.problems, strings.TrimSpace(week+" "+odomain.ExplainHold(held.code)+" ("+held.detail+")"))
}

// end joins the problems, and the error that stopped the run, in one line.
func (s *search) end(err error) error {
	if len(s.problems) == 0 {
		return err
	}
	drift := fmt.Errorf("%w: %s", ErrSourceDrift, strings.Join(s.problems, "; "))
	if err != nil {
		return fmt.Errorf("%w; %w", err, drift)
	}
	return drift
}

func (s *search) warn(ctx context.Context, code, message string, args ...any) {
	if s.Warn != nil {
		s.Warn(ctx, code, message, args...)
	}
}

func (s *search) published(ctx context.Context, week surveyWeek) (adapters.Sheet, error) {
	if s.Published == nil {
		return adapters.Sheet{}, nil
	}
	return s.Published(ctx, week.start, week.end)
}

// readPage reads the ANP page once. Without it the usual names are tried.
func (s *search) readPage(ctx context.Context) {
	if s.ListingURL == "" {
		s.page.err = errors.New("no page configured")
		return
	}
	links, err := s.pageWeeks(ctx)
	if errors.Is(err, source.ErrNotFound) && s.Second != nil {
		links, err = s.moveToSecond(ctx, err)
	}
	if err != nil {
		s.page.err = err
		s.warn(ctx, "official.listing-unreadable", "the usual file names are tried instead", "error", jobs.SafeError(err))
		return
	}
	s.page.links = links
	s.page.weeks = map[string][]source.WeekLinks{}
	for _, block := range links {
		// ANP has typed Monday to Sunday above a normal week, and a wrong year
		// on one side, so the middle of the period decides, from both ends.
		first := WeekStart(block.Start.AddDate(0, 0, 3)).Format(time.DateOnly)
		last := WeekStart(block.End.AddDate(0, 0, -3)).Format(time.DateOnly)
		s.page.weeks[first] = append(s.page.weeks[first], block)
		if last != first {
			s.page.weeks[last] = append(s.page.weeks[last], block)
		}
	}
	newest := newestFiles(links, s.now)
	s.page.newest = surveyWeek{newest.Start, newest.End}
}

// newestFiles returns the newest week of the page with a station file. A period that
// ends after the present week is a typing error, not a newer survey.
func newestFiles(links []source.WeekLinks, now time.Time) (newest source.WeekLinks) {
	last := weekOf(now).end.AddDate(0, 0, 1)
	for _, block := range links {
		if block.HasFiles() && block.End.After(newest.End) && !block.End.After(last) {
			newest = block
		}
	}
	return newest
}

// NewestListed says which week is the newest one that the ANP page has files of, by
// its last day, or gives the code of the reason why the page cannot be used
// (B-BR-HEALTH-06). It downloads nothing.
func NewestListed(pageURL string, page []byte, now time.Time) (end time.Time, code string) {
	links, err := source.Weeks(source.SurveyAllowlist(), pageURL, page)
	newest := newestFiles(links, now)
	switch {
	case err != nil || !newest.HasFiles():
		return time.Time{}, odomain.HoldNoWeekLinks
	case len(newest.Stations) == 0:
		return time.Time{}, odomain.HoldUnknownAddress
	}
	// As in readPage, the middle of the period decides which week it is.
	return weekOf(newest.End.AddDate(0, 0, -3)).end, ""
}

// moveToSecond goes on at the second known root when its page has the files of a
// week, and stays at the first one otherwise (B-BR-SOURCE-13).
func (s *search) moveToSecond(ctx context.Context, missing error) ([]source.WeekLinks, error) {
	second := *s
	fetch := *s.Fetch
	fetch.Allow = append(slices.Clone(s.Fetch.Allow), s.Second.Allow...)
	second.Fetch, second.ListingURL, second.ListingBase = &fetch, s.Second.ListingURL, s.Second.FilesBase
	links, err := second.pageWeeks(ctx)
	if err == nil && !slices.ContainsFunc(links, source.WeekLinks.HasFiles) {
		err = errors.New("its page has the files of no week")
	}
	if err != nil {
		return nil, fmt.Errorf("%w; the second address: %w", missing, err)
	}
	s.Fetch, s.ListingURL, s.ListingBase = second.Fetch, second.ListingURL, second.ListingBase
	s.warn(ctx, "official."+odomain.NoticeSecondAddress, s.ListingURL)
	return links, nil
}

func (s *search) pageWeeks(ctx context.Context) ([]source.WeekLinks, error) {
	fetch := *s.Fetch
	fetch.MaxBytes = maxListingBytes
	res, err := fetch.Fetch(ctx, s.ListingURL, "", "")
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Close() }()
	raw, err := os.ReadFile(res.Path)
	if err != nil {
		return nil, err
	}
	return source.Weeks(s.Fetch.Allow, s.ListingURL, raw)
}

func (p surveyPage) olderThan(week surveyWeek) bool {
	for _, blocks := range p.weeks {
		if slices.ContainsFunc(blocks, func(b source.WeekLinks) bool { return b.End.Before(week.start) && len(b.Stations) > 0 }) {
			return true
		}
	}
	return false
}

// findWeek enqueues the station file of one week. The file that the page links
// comes first; the usual names are tried when it links none that can be used. A
// published week is followed only under its own address then.
func (s *search) findWeek(ctx context.Context, week surveyWeek, published adapters.Sheet, guess bool) (found bool, held hold, err error) {
	file, held, err := s.listedFile(ctx, week, published)
	if err != nil || held.code == odomain.HoldTwoStationFiles {
		return false, held, err
	}
	files := []string{}
	if file != "" {
		files, held = append(files, file), hold{odomain.HoldFileMissing, file}
	}
	if guess || held.code != "" {
		for _, usual := range s.usualFiles(week) {
			// Only the page can say that another file is newer than the published
			// one: under a usual name may stand the file that ANP corrected.
			if published.SourceURL == "" || usual == published.SourceURL {
				files = append(files, usual)
			}
		}
	}
	for _, file := range files {
		found, ended, err := s.take(ctx, file, week, published)
		if target, moved := source.RedirectTarget(file, err); moved {
			held = hold{odomain.HoldUnknownAddress, target}
			continue
		}
		if err != nil {
			return false, held, err
		}
		if ended && published.SourceURL == "" {
			// ANP copies the block of a week and forgets the link: the content
			// has its import, and nothing else would say that this week has none.
			held = hold{odomain.HoldNotImported, file}
			continue
		}
		if found {
			return true, hold{}, nil
		}
	}
	return false, held, nil
}

// take enqueues a file that exists, and says when its import had already ended.
// The published bytes under another address are not news.
func (s *search) take(ctx context.Context, file string, week surveyWeek, published adapters.Sheet) (found, ended bool, err error) {
	checksum, err := s.probe(ctx, file)
	if err != nil || checksum == "" {
		return false, false, err
	}
	if checksum == published.Checksum && file != published.SourceURL {
		return true, false, nil
	}
	// The import fetches the bytes again, unless this content was already
	// refused, and BeginRun treats an identical checksum as a no-op. Leaving
	// ETag empty avoids a conditional 304 hiding content that changed after
	// this probe.
	start, end := weekStrings(week.start)
	ended, err = s.Enqueue(ctx, ImportPayload{
		Version: 1, SourceURL: file, SurveyStart: start, SurveyEnd: end, Checksum: checksum,
	}, "anp-import:"+file+":"+checksum)
	return true, ended, err
}

// probe returns the checksum of a file, or none when it does not exist.
func (s *search) probe(ctx context.Context, file string) (string, error) {
	if checksum, ok := s.content[file]; ok {
		return checksum, nil
	}
	_, _, _, checksum, err := s.Fetch.ProbeContent(ctx, file, "")
	if err != nil && !errors.Is(err, source.ErrNotFound) {
		return "", err
	}
	s.content[file] = checksum
	return checksum, nil
}

// usualFiles are the known names in each folder that may hold the week.
func (s *search) usualFiles(week surveyWeek) []string {
	start, end := weekStrings(week.start)
	var files []string
	for _, folder := range weekFolders(start, end) {
		for _, name := range weekFileNames(detailPattern, start, end) {
			files = append(files, s.ListingBase+folder+"/"+name)
		}
	}
	return files
}

func (s *search) usualNames(week surveyWeek) string {
	start, end := weekStrings(week.start)
	folders := weekFolders(start, end)
	for i, folder := range folders {
		folders[i] = s.ListingBase + folder + "/"
	}
	return fmt.Sprintf("tried %s under %s; the page: %v",
		strings.Join(weekFileNames(detailPattern, start, end), ", "), strings.Join(folders, " and "), s.page.err)
}

// listedFile returns the station file that the page links for a week, or why
// what it links cannot be used.
func (s *search) listedFile(ctx context.Context, week surveyWeek, published adapters.Sheet) (file string, held hold, err error) {
	var files, refused []string
	var period string
	for _, block := range s.page.weeks[week.start.Format(time.DateOnly)] {
		own := block.Start.Equal(week.start) && block.End.Equal(week.end)
		if !own {
			period = surveyWeek{block.Start, block.End}.String()
		}
		for _, file := range block.Stations {
			// Under another period only a name with the dates of the week is certain.
			if dated, ok := parseDatedName(file); (own || ok && dated.week == week) && !slices.Contains(files, file) {
				files = append(files, file)
			}
		}
		if own {
			refused = append(refused, block.Refused...)
		}
	}
	files = withoutOtherWeeks(files, week)
	switch {
	case len(files) > 1:
		file, held, err := s.choose(ctx, files)
		if published.SourceURL != "" && held.code != "" {
			s.warn(ctx, "official.second-station-file", week.String()+" is published and the page links another file for it")
			if slices.Contains(files, published.SourceURL) {
				return published.SourceURL, hold{}, nil
			}
		}
		return file, held, err
	case len(files) == 1:
		return files[0], hold{}, nil
	case len(refused) > 0:
		for _, link := range refused {
			if !source.UnderRoot(s.Fetch.Allow, link) {
				return "", hold{odomain.HoldUnknownAddress, link}, nil
			}
		}
		return "", hold{odomain.HoldUnreadableFormat, refused[0]}, nil
	case period != "":
		return "", hold{odomain.HoldPeriodChanged, "the page says " + period}, nil
	}
	return "", hold{}, nil
}

// maxFilesOfAWeek bounds the downloads of one comparison.
const maxFilesOfAWeek = 3

// choose picks one of several station files of a week: the last correction of
// one name ("-1" is how ANP marks it), or any of them when the bytes are equal.
func (s *search) choose(ctx context.Context, files []string) (string, hold, error) {
	if last, ok := lastCorrection(files); ok {
		return last, hold{}, nil
	}
	unclear := hold{odomain.HoldTwoStationFiles, strings.Join(files, " and ")}
	if len(files) > maxFilesOfAWeek {
		return "", unclear, nil
	}
	chosen, checksum := "", ""
	for _, file := range files {
		got, err := s.probe(ctx, file)
		if _, moved := source.RedirectTarget(file, err); moved {
			continue
		}
		if err != nil {
			return "", hold{}, err
		}
		if got == "" || got == checksum {
			continue
		}
		if chosen != "" {
			return "", unclear, nil
		}
		chosen, checksum = file, got
	}
	if chosen == "" {
		chosen = files[0] // None exists; the caller says so.
	}
	return chosen, hold{}, nil
}

// datedName is a file name that states its week, with the number of the
// correction that ANP adds at the end.
type datedName struct {
	prefix     string
	week       surveyWeek
	correction int
}

var datedFile = regexp.MustCompile(`(?i)^(.*?)(\d{4})[-_.](\d{1,2})[-_.](\d{1,2})[-_](\d{4})[-_.](\d{1,2})[-_.](\d{1,2})(?:-(\d{1,2}))?\.xlsx$`)

func parseDatedName(file string) (datedName, bool) {
	target, err := url.Parse(file)
	if err != nil {
		return datedName{}, false
	}
	m := datedFile.FindStringSubmatch(path.Base(target.Path))
	if m == nil {
		return datedName{}, false
	}
	start, startErr := time.Parse("2006-1-2", strings.Join(m[2:5], "-"))
	end, endErr := time.Parse("2006-1-2", strings.Join(m[5:8], "-"))
	if startErr != nil || endErr != nil {
		return datedName{}, false
	}
	correction, _ := strconv.Atoi(m[8]) // Without a number it is the first file.
	return datedName{strings.ToLower(m[1]), surveyWeek{start, end}, correction}, true
}

// withoutOtherWeeks drops the files whose name states another week, unless
// nothing else is left: ANP has typed wrong dates in a name too.
func withoutOtherWeeks(files []string, week surveyWeek) []string {
	own := slices.DeleteFunc(slices.Clone(files), func(file string) bool {
		dated, ok := parseDatedName(file)
		return ok && dated.week != week
	})
	if len(own) == 0 {
		return files
	}
	return own
}

func lastCorrection(files []string) (string, bool) {
	var last string
	var best datedName
	unique := false
	for i, file := range files {
		dated, ok := parseDatedName(file)
		if !ok || i > 0 && (dated.prefix != best.prefix || dated.week != best.week) {
			return "", false
		}
		switch {
		case i == 0 || dated.correction > best.correction:
			last, best, unique = file, dated, true
		case dated.correction == best.correction:
			unique = false
		}
	}
	return last, unique
}
