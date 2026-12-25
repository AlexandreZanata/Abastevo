package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// Kinds of the price history (B-BR-HIST-01 to 11).
const (
	HistoryPlanKind       = "anp-history-plan"
	HistoryImportKind     = "anp-history-import"
	ComparisonRefreshKind = "official-comparison-refresh"
)

const (
	// DefaultHistoryWeeks covers twenty-four months and the broken week.
	DefaultHistoryWeeks = 105
	// MaxHistoryWeeks bounds what one plan may put on the disk of the server.
	MaxHistoryWeeks = 120
	// historySpacing leaves the server free between two weeks.
	historySpacing = time.Minute
	// HistoryTries is how often a week is tried; the worker sets the waits.
	HistoryTries = 8
	// historyLives bounds how often a new plan queues a week that ended dead.
	historyLives = 3
	refreshTries = 5
)

// The daily backup and the daily registry sync run inside these hours (UTC). No
// week of the history starts then.
const (
	quietFrom  = 6*time.Hour + 15*time.Minute
	quietUntil = 8*time.Hour + 15*time.Minute
)

// HistoryPlan reads the list of weekly files published by ANP and queues one
// import per week, oldest first. Each import asks for the comparisons itself.
type HistoryPlan struct {
	Fetch      *source.Fetcher
	ListingURL string
	DB         platform.DBTX
	Now        func() time.Time
}

// HistoryPlanPayload is the versioned envelope of a plan.
type HistoryPlanPayload struct {
	Version int `json:"version"`
	Weeks   int `json:"weeks"`
}

// HistoryImportPayload is the versioned envelope of one week.
type HistoryImportPayload struct {
	Version   int    `json:"version"`
	SourceURL string `json:"source_url"`
}

// ValidHistoryWeeks bounds the size of a plan.
func ValidHistoryWeeks(weeks int) bool { return weeks >= 1 && weeks <= MaxHistoryWeeks }

// Kind implements jobs.Handler.
func (HistoryPlan) Kind() string { return HistoryPlanKind }

// Version implements jobs.Handler.
func (HistoryPlan) Version() int { return 1 }

// Handle implements jobs.Handler. A second plan of the same day adds only the
// weeks that are missing or ended dead; a plan of another day visits every week,
// and the finished ones answer without writing.
func (p HistoryPlan) Handle(ctx context.Context, job jobs.Job) error {
	var payload HistoryPlanPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil || payload.Version != 1 || !ValidHistoryWeeks(payload.Weeks) {
		return errors.New("history: bad plan payload")
	}
	res, err := p.Fetch.Fetch(ctx, p.ListingURL, "", "")
	if err != nil {
		return err
	}
	defer func() { _ = res.Close() }()
	page, err := os.ReadFile(res.Path)
	if err != nil {
		return err
	}
	files, err := source.StationWorkbooks(p.Fetch.Allow, p.ListingURL, page)
	if err != nil {
		return err
	}
	if len(files) < payload.Weeks {
		return fmt.Errorf("history: the ANP page lists %d station files, %d asked", len(files), payload.Weeks)
	}
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	start := now().UTC()
	day := start.Format("2006-01-02")
	at := start
	for i := payload.Weeks - 1; i >= 0; i-- {
		at = afterQuietHours(at)
		if err := p.queueWeek(ctx, files[i], day, at); err != nil {
			return err
		}
		at = at.Add(historySpacing)
	}
	return nil
}

func (p HistoryPlan) queueWeek(ctx context.Context, file, day string, at time.Time) error {
	payload, err := json.Marshal(HistoryImportPayload{Version: 1, SourceURL: file})
	if err != nil {
		return err
	}
	key := HistoryImportKind + ":" + day + ":" + file
	for life := 1; ; life++ {
		queued, err := jobs.Enqueue(ctx, p.DB, HistoryImportKind, payload, key, HistoryTries, at)
		if err != nil || queued.Status != "dead" || life == historyLives {
			return err
		}
		key = fmt.Sprintf("%s:%s:%s:life-%d", HistoryImportKind, day, file, life+1)
	}
}

func afterQuietHours(at time.Time) time.Time {
	midnight := at.Truncate(24 * time.Hour)
	if clock := at.Sub(midnight); clock >= quietFrom && clock < quietUntil {
		return midnight.Add(quietUntil)
	}
	return at
}

// HistoryImport publishes one past survey week. It never creates a station,
// never notifies anyone and never replaces a week that is already published:
// such a week only receives its city averages.
type HistoryImport struct {
	Fetch  *source.Fetcher
	Parser anp.Parser
	Import *adapters.Importer
	Known  func(ctx context.Context, cnpjs []string) (map[string]string, error)
	// Describe tells who the sellers of a published sheet are.
	Describe Describe
	DB       platform.DBTX // where the refresh of the comparisons is queued
	Now      func() time.Time
}

// Kind implements jobs.Handler.
func (HistoryImport) Kind() string { return HistoryImportKind }

// Version implements jobs.Handler.
func (HistoryImport) Version() int { return 1 }

// Handle implements jobs.Handler.
func (h HistoryImport) Handle(ctx context.Context, job jobs.Job) error {
	var payload HistoryImportPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil || payload.Version != 1 || payload.SourceURL == "" {
		return errors.New("history: bad import payload")
	}
	// A new attempt may fall into the quiet hours too.
	if now := h.now().UTC(); afterQuietHours(now).After(now) {
		return jobs.Postpone(errors.New("history: waiting for the backup and the registry sync"), afterQuietHours(now).Sub(now))
	}
	res, err := h.Fetch.Fetch(ctx, payload.SourceURL, "", "")
	if err != nil {
		return err
	}
	defer func() { _ = res.Close() }()
	file, err := os.Open(res.Path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if err := h.ImportWeek(ctx, payload.SourceURL, res.SHA256, file); err != nil {
		return err
	}
	return h.queueRefresh(ctx)
}

// queueRefresh asks for the comparisons at the next full hour. All weeks that end
// in one hour share that refresh, so a plan of many weeks builds them few times
// and a week that ends late still reaches them.
func (h HistoryImport) queueRefresh(ctx context.Context) error {
	at := afterQuietHours(h.now().UTC().Truncate(time.Hour).Add(time.Hour))
	_, err := jobs.Enqueue(ctx, h.DB, ComparisonRefreshKind, []byte(`{"version":1}`),
		ComparisonRefreshKind+":history:"+at.Format("2006-01-02T15:04"), refreshTries, at)
	return err
}

func (h HistoryImport) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// ImportWeek publishes the week of one workbook, or leaves it as it is. The weeks
// that discovery still watches belong to the weekly import, which also creates
// the stations that are new in them. The sellers of a published week receive the
// name and city that they lack.
func (h HistoryImport) ImportWeek(ctx context.Context, sourceURL, checksum string, workbook io.Reader) error {
	raw, err := io.ReadAll(io.LimitReader(workbook, h.Parser.Limits.MaxCompressedBytes+1))
	if err != nil {
		return err
	}
	week := readSheet(h.Parser, raw)
	if len(week.tally.Found) > 0 {
		return fmt.Errorf("history: the file was refused: %s", odomain.ExplainFindings(week.tally.Found))
	}
	start, end, err := week.sheet.Period()
	if err != nil {
		return err
	}
	if err := h.publishWeek(ctx, week, start, end, sourceURL, checksum); err != nil {
		return err
	}
	return week.describe(ctx, h.Import, h.Describe, start, end, checksum)
}

func (h HistoryImport) publishWeek(ctx context.Context, week *weekSheet, start, end time.Time, sourceURL, checksum string) error {
	published, err := h.Import.CurrentRevision(ctx, start, end)
	if err != nil && !errors.Is(err, odomain.ErrUnknownRevision) {
		return err
	}
	if published == "" && !start.Before(WeekStart(h.now().UTC()).AddDate(0, 0, -7*(defaultRecentWeeks-1))) {
		return nil
	}
	week.keepWindow(start, end)
	known, err := h.Known(ctx, week.cnpjs())
	if err != nil {
		return err
	}
	cities := week.cities(checksum, known)
	if published != "" {
		_, err = h.Import.AttachCities(ctx, published, cities)
		return err
	}
	key := odomain.ImportKey{SourceURL: sourceURL, SourceChecksum: checksum, ParserVersion: ParserVersion}
	attempt, err := h.Import.NextAttempt(ctx, key, start, end)
	if err != nil {
		return err
	}
	begun := adapters.BeginResult{NoOp: true, Findings: attempt.Findings}
	if !attempt.Published && !attempt.Refused {
		key.ParserVersion = attempt.ParserVersion
		if begun, err = h.Import.BeginRun(ctx, key, start, end); err != nil {
			return err
		}
	}
	if begun.NoOp {
		if _, err := h.Import.CurrentRevision(ctx, start, end); !errors.Is(err, odomain.ErrUnknownRevision) {
			return err // The weekly import published it in the meantime.
		}
		return refusedWeek("history", start, begun.Findings)
	}
	prices := week.place(known, func(row normalizedRow) string {
		week.tally.Leave(row.Row.Product)
		return ""
	})
	if _, err := h.Import.StageBatch(ctx, begun.RevisionID, prices, &week.tally); err != nil {
		return err
	}
	done, err := h.Import.FinishPastWeek(ctx, begun.RunID, begun.RevisionID, &week.tally, &cities)
	if err != nil {
		return err
	}
	// Nobody waits for a past week, so a refusal has to end as a dead job.
	if !done.Published && done.Verdict.Reason != "superseded" {
		return refusedWeek("history", start, done.Verdict.Findings)
	}
	return nil
}

// refusedWeek says the same at every try: a dead job keeps only the last error.
func refusedWeek(job string, start time.Time, findings []odomain.Finding) error {
	return fmt.Errorf("%s: the week of %s was refused: %s", job, start.Format(time.DateOnly), odomain.ExplainFindings(findings))
}

// ComparisonRefresh builds the comparisons again after a publication.
type ComparisonRefresh struct {
	Refresh func(ctx context.Context) (adapters.ComparisonRefresh, error)
}

// Kind implements jobs.Handler.
func (ComparisonRefresh) Kind() string { return ComparisonRefreshKind }

// Version implements jobs.Handler.
func (ComparisonRefresh) Version() int { return 1 }

// Handle implements jobs.Handler.
func (c ComparisonRefresh) Handle(ctx context.Context, _ jobs.Job) error {
	_, err := c.Refresh(ctx)
	return err
}
