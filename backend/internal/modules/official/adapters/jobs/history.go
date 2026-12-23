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

// Kinds of the price history (B-BR-HIST-01 to 08).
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
	historyTries   = 5
)

// The daily backup and the daily registry sync run inside these hours (UTC). No
// week of the history starts then.
const (
	quietFrom  = 6*time.Hour + 15*time.Minute
	quietUntil = 8*time.Hour + 15*time.Minute
)

// HistoryPlan reads the list of weekly files published by ANP and queues one
// import per week, oldest first, then one refresh of the comparisons.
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

// Handle implements jobs.Handler. A second plan of the same day queues nothing
// again; a plan of another day visits every week, and the finished ones answer
// without writing.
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
		week, err := json.Marshal(HistoryImportPayload{Version: 1, SourceURL: files[i]})
		if err != nil {
			return err
		}
		if _, err := jobs.Enqueue(ctx, p.DB, HistoryImportKind, week,
			HistoryImportKind+":"+day+":"+files[i], historyTries, at); err != nil {
			return err
		}
		at = at.Add(historySpacing)
	}
	_, err = jobs.Enqueue(ctx, p.DB, ComparisonRefreshKind, []byte(`{"version":1}`),
		ComparisonRefreshKind+":history:"+day, historyTries, afterQuietHours(at.Add(5*historySpacing)))
	return err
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
	Now    func() time.Time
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
	return h.ImportWeek(ctx, payload.SourceURL, res.SHA256, file)
}

// ImportWeek publishes the week of one workbook, or leaves it as it is.
func (h HistoryImport) ImportWeek(ctx context.Context, sourceURL, checksum string, workbook io.Reader) error {
	raw, err := io.ReadAll(io.LimitReader(workbook, h.Parser.Limits.MaxCompressedBytes+1))
	if err != nil {
		return err
	}
	week, err := readSheet(h.Parser, raw)
	if err != nil {
		return err
	}
	start, end, err := week.sheet.Period()
	if err != nil {
		return err
	}
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	if !end.AddDate(0, 0, 1).Before(now()) {
		return fmt.Errorf("history: the week of %s is not over", start.Format("2006-01-02"))
	}
	week.keepWindow(start, end)
	known, err := h.Known(ctx, week.cnpjs())
	if err != nil {
		return err
	}
	cities := week.cities(checksum, known)
	published, err := h.Import.CurrentRevision(ctx, start, end)
	if err == nil {
		_, err = h.Import.AttachCities(ctx, published, cities)
		return err
	}
	if !errors.Is(err, odomain.ErrUnknownRevision) {
		return err
	}
	begun, err := h.Import.BeginRun(ctx, odomain.ImportKey{
		SourceURL: sourceURL, SourceChecksum: checksum, ParserVersion: ParserVersion,
	}, start, end)
	if err != nil || begun.NoOp {
		return err
	}
	prices := week.place(known, func(row normalizedRow) string {
		week.tally.Leave(row.Row.Product)
		return ""
	})
	if _, err := h.Import.StageBatch(ctx, begun.RevisionID, prices, &week.tally); err != nil {
		return err
	}
	_, err = h.Import.FinishWeek(ctx, begun.RunID, begun.RevisionID, &week.tally, &cities)
	return err
}

// keepWindow quarantines the rows collected outside the survey week.
func (w *weekSheet) keepWindow(start, end time.Time) {
	kept := w.rows[:0]
	for _, row := range w.rows {
		if row.Row.CollectedOn.Before(start) || row.Row.CollectedOn.After(end) {
			w.tally.Add("outside-window", row.CNPJ)
			continue
		}
		kept = append(kept, row)
	}
	w.rows = kept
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
