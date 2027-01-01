package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// The usual names of a station workbook, for a week that the ANP page does not
// link. Weeks run Sunday to Saturday. The current shape uses underscores inside
// each date and a hyphen between them; older weeks use ISO dates joined by an
// underscore. The import keeps only the rows collected inside the week, so a
// wrong header or name publishes nothing. The weekly summary
// (resumo_semanal_lpc_*) is never probed: it holds municipal aggregates without
// station rows, and the import job reads station workbooks only, so each summary
// would park one dead anp-import job.
const (
	detailPattern = "revendas_lpc_%s_%s.xlsx"
	// The scheduled daily run keeps the historical two-week window. A
	// bounded correction sweep can request up to five weeks in its job
	// payload; older corrections still need a controlled backfill.
	defaultRecentWeeks = 2
	maxRecentWeeks     = 5
	// maxListingBytes bounds the ANP page, which has less than half a megabyte.
	maxListingBytes = 4 << 20
	// maxSurveyAgeDays is how old the newest week may be, counted from its last
	// day. The contract and the canary use the same number.
	maxSurveyAgeDays = 11
)

// ErrSourceDrift says that ANP did not publish as the contract expects, so a
// person has to look. The job fails, retries and ends dead, which raises the
// jobs_dead alert instead of discovery skipping the week forever. The message
// has one part per problem, each with its fixed code (domain.ExplainHold).
var ErrSourceDrift = errors.New("discovery: the ANP source is not as expected")

// Discovery finds the station workbook of the recent survey weeks and enqueues
// one import job per changed file content. The ANP page says where the file of
// each week is; the usual names are tried when the page does not say it. Content
// hashing is intentional: the ANP source is not assumed to expose a reliable
// validator, so a replaced file is detected even when its URL or ETag did not
// change. Missing files (weeks not yet published) skip quietly; any other probe
// failure fails the job for bounded retry.
type Discovery struct {
	// NationalRoot enables the independent national summary on the public portal.
	NationalRoot string
	Fetch        *source.Fetcher
	// ListingURL is the ANP page that links the files of every week.
	ListingURL string
	// ListingBase is the folder of the usual names, one folder per year below it.
	ListingBase string
	// Second is the other known place of the survey, tried only while the page
	// does not exist.
	Second *source.Root
	// Enqueue queues the import of one file content. ended says that nothing was
	// queued because the import of this content already ended without an error.
	Enqueue func(ctx context.Context, payload ImportPayload, dedupe string) (ended bool, err error)
	Now     func() time.Time
	// MissingWeekGrace, when positive, is how long after a survey week ends
	// (Saturday 24:00 UTC) its station file may still be missing. Past it, a
	// file that the page links must exist, and without the page the most recent
	// such week must exist under a usual name.
	MissingWeekGrace time.Duration
	// Published returns the file behind the published prices of a week, or the
	// zero Sheet. With it, discovery also looks for the older weeks that are
	// missing.
	Published func(ctx context.Context, start, end time.Time) (adapters.Sheet, error)
	// Warn records what needs no person.
	Warn func(ctx context.Context, code, message string, args ...any)
}

// ImportPayload is the versioned import job envelope.
type ImportPayload struct {
	Version     int    `json:"version"`
	SourceURL   string `json:"source_url"`
	ETag        string `json:"etag"`
	SurveyStart string `json:"survey_start"`
	SurveyEnd   string `json:"survey_end"`
	// Checksum is the content that discovery found. Jobs of older releases do
	// not have it, and older workers ignore it.
	Checksum string `json:"checksum,omitempty"`
}

func (Discovery) Kind() string { return "anp-discovery" }
func (Discovery) Version() int { return 1 }

func (d Discovery) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// WeekStart returns the Sunday opening the week containing t.
func WeekStart(t time.Time) time.Time {
	y, m, day := t.Date()
	midnight := time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
	return midnight.AddDate(0, 0, -int(midnight.Weekday()))
}

// surveyWeek is one week of the survey, from Sunday to Saturday.
type surveyWeek struct{ start, end time.Time }

func weekOf(t time.Time) surveyWeek {
	start := WeekStart(t)
	return surveyWeek{start: start, end: start.AddDate(0, 0, 6)}
}

func (w surveyWeek) String() string {
	return w.start.Format(time.DateOnly) + ".." + w.end.Format(time.DateOnly)
}

func weekStrings(t time.Time) (start, end string) {
	week := weekOf(t)
	return week.start.Format(time.DateOnly), week.end.Format(time.DateOnly)
}

// weekFileNames returns the admitted filename variants for one week, current
// shape first. A caller tries them in order and stops at the first existing
// resource, so a transition week never produces two imports.
func weekFileNames(pattern, start, end string) []string {
	currentPattern := strings.Replace(pattern, "%s_%s", "%s-%s", 1)
	current := fmt.Sprintf(currentPattern,
		replaceDateHyphens(start, "_"), replaceDateHyphens(end, "_"))
	legacy := fmt.Sprintf(pattern, start, end)
	if current == legacy {
		return []string{current}
	}
	return []string{current, legacy}
}

// weekFolders returns the year folders that may hold a week. ANP put the week
// that crosses the year into the folder of the new year in 2024/2025 and
// 2025/2026, and into the one of the old year in 2023/2024.
func weekFolders(start, end string) []string {
	if start[:4] == end[:4] {
		return []string{end[:4]}
	}
	return []string{end[:4], start[:4]}
}

func replaceDateHyphens(date, replacement string) string {
	if len(date) != len("2006-01-02") {
		return date
	}
	return date[0:4] + replacement + date[5:7] + replacement + date[8:10]
}

type discoveryPayload struct {
	Weeks int `json:"weeks"`
}

// Handle looks for the current and the previous survey week; an operator can ask
// for up to five in the job payload. Among the last five, a week that is not
// published yet is always looked for. The content hash is the dedupe identity,
// so unchanged bytes converge and replaced bytes create one new job. What it
// finds is enqueued before it fails with ErrSourceDrift.
func (d Discovery) Handle(ctx context.Context, job jobs.Job) error {
	if d.Fetch == nil {
		return fmt.Errorf("discovery: no fetcher configured")
	}
	if d.Enqueue == nil {
		return fmt.Errorf("discovery: no enqueue configured")
	}
	weeks := defaultRecentWeeks
	if len(job.Payload) > 0 {
		var payload discoveryPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return fmt.Errorf("discovery: bad payload: %w", err)
		}
		if payload.Weeks > 0 {
			weeks = min(payload.Weeks, maxRecentWeeks)
		}
	}
	s := &search{Discovery: d, now: d.now(), content: map[string]string{}}
	stationErr := s.run(ctx, weeks)
	if d.NationalRoot != "" && s.page.err == nil {
		if err := publishNational(ctx, d.NationalRoot, s.Fetch, s.page.links, s.now); err != nil {
			s.warn(ctx, "official.national-unavailable", "No complete national summary was published", "error", jobs.SafeError(err))
		}
	}
	return stationErr
}

// overdue reports whether a week ended more than MissingWeekGrace ago.
func (d Discovery) overdue(now time.Time, week surveyWeek) bool {
	return d.MissingWeekGrace > 0 && now.After(week.end.AddDate(0, 0, 1).Add(d.MissingWeekGrace))
}
