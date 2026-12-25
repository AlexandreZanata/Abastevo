package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// Station workbook name variants observed on the ANP page. Weeks run Sunday
// to Saturday. The current shape uses underscores inside each date and a
// hyphen between them; older weeks use ISO dates joined by an underscore. Both
// are admitted; the verified survey window comes from the filename, never from
// a label. The weekly summary (resumo_semanal_lpc_*) is never probed: it holds
// municipal aggregates without station rows, and the import job reads station
// workbooks only, so each summary would park one dead anp-import job.
const (
	detailPattern = "revendas_lpc_%s_%s.xlsx"
	// The scheduled daily run keeps the historical two-week window. A
	// bounded correction sweep can request up to five weeks in its job
	// payload; older corrections still need a controlled backfill.
	defaultRecentWeeks = 2
	maxRecentWeeks     = 5
)

// ErrSourceDrift marks an overdue survey week whose station file is missing
// under every admitted name: ANP moved or renamed its files, or stopped
// publishing. The job fails, retries and ends dead, which raises the
// jobs_dead alert instead of discovery skipping the week forever.
var ErrSourceDrift = errors.New("discovery: overdue ANP week missing under every admitted file name")

// Discovery probes the station workbook of bounded recent survey weeks and
// enqueues one import job per changed file content. Content hashing is intentional: the ANP source is not
// assumed to expose a reliable validator, so a replaced file is detected even
// when its URL or ETag did not change. Missing files (weeks not yet published)
// skip quietly; any other probe failure fails the job for bounded retry.
type Discovery struct {
	Fetch       *source.Fetcher
	ListingBase string
	Enqueue     func(ctx context.Context, payload ImportPayload, dedupe string) error
	Now         func() time.Time
	// MissingWeekGrace, when positive, is how long after a survey week ends
	// (Saturday 24:00 UTC) its station file may still be missing. Past it,
	// the most recent such week missing under every admitted name fails the
	// job with ErrSourceDrift. Zero keeps every 404 quiet.
	MissingWeekGrace time.Duration
}

// ImportPayload is the versioned import job envelope.
type ImportPayload struct {
	Version     int    `json:"version"`
	SourceURL   string `json:"source_url"`
	ETag        string `json:"etag"`
	SurveyStart string `json:"survey_start"`
	SurveyEnd   string `json:"survey_end"`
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

func weekStrings(t time.Time) (start, end string) {
	s := WeekStart(t)
	return s.Format("2006-01-02"), s.AddDate(0, 0, 6).Format("2006-01-02")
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

// Handle probes the station workbook of recent survey weeks. The scheduled run
// covers the current and previous week; an operator-triggered correction sweep
// may request up to five weeks in the job payload. A 404 means the week (or
// that filename variant) is not published and skips quietly, except that the
// most recent week past MissingWeekGrace must exist under some admitted name
// or the job fails with ErrSourceDrift after enqueueing what it found. Any
// other probe failure fails the job for retry. The content hash is the dedupe
// identity, so unchanged bytes converge and replaced bytes create one new job.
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
			weeks = payload.Weeks
			if weeks > maxRecentWeeks {
				weeks = maxRecentWeeks
			}
		}
	}
	now := d.now()
	var drift error
	checkedOverdue := false
	for week := 0; week < weeks; week++ {
		ref := now.AddDate(0, 0, -7*week)
		start, end := weekStrings(ref)
		found, err := d.probeWeekFile(ctx, detailPattern, start, end)
		if err != nil {
			return err
		}
		if checkedOverdue || !d.overdue(now, ref) {
			continue
		}
		// Only the most recent overdue week decides: older weeks are
		// corrections, and their absence was already reported.
		checkedOverdue = true
		if !found {
			folders := weekFolders(start, end)
			for i, folder := range folders {
				folders[i] = d.ListingBase + folder + "/"
			}
			drift = fmt.Errorf("%w: %s..%s, probed %s under %s",
				ErrSourceDrift, start, end,
				strings.Join(weekFileNames(detailPattern, start, end), ", "), strings.Join(folders, " and "))
		}
	}
	return drift
}

// overdue reports whether the week containing ref ended more than
// MissingWeekGrace ago.
func (d Discovery) overdue(now, ref time.Time) bool {
	if d.MissingWeekGrace <= 0 {
		return false
	}
	weekEnd := WeekStart(ref).AddDate(0, 0, 7)
	return now.After(weekEnd.Add(d.MissingWeekGrace))
}

// probeWeekFile probes the admitted names of one file, in each folder of the
// week, and enqueues the first one that exists with changed content. found
// reports whether any admitted name exists, changed or not.
func (d Discovery) probeWeekFile(ctx context.Context, pattern, start, end string) (found bool, err error) {
	for _, folder := range weekFolders(start, end) {
		for _, name := range weekFileNames(pattern, start, end) {
			found, err := d.probeFile(ctx, d.ListingBase+folder+"/"+name, start, end)
			if found || err != nil {
				return found, err
			}
		}
	}
	return false, nil
}

func (d Discovery) probeFile(ctx context.Context, rawURL, start, end string) (found bool, err error) {
	changed, _, _, sha, err := d.Fetch.ProbeContent(ctx, rawURL, "")
	if errors.Is(err, source.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !changed || sha == "" {
		return true, nil
	}
	// The import fetches the bytes again and BeginRun treats an identical
	// checksum as a no-op. Leaving ETag empty avoids a conditional 304
	// hiding content that changed after this probe.
	return true, d.Enqueue(ctx, ImportPayload{
		Version: 1, SourceURL: rawURL,
		SurveyStart: start, SurveyEnd: end,
	}, "anp-import:"+rawURL+":"+sha)
}
