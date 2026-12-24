//go:build integration

package jobs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	parentdirectory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

func seedCityFigures(t *testing.T, pool *pgxpool.Pool, revision string, price int64) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO official_city_week_sources (revision_id, source_checksum, unknown_city_rows, station_count)
		VALUES ($1, 'sum', 0, 5)`, revision); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO official_city_weeks (revision_id, municipality_code, fuel_product, unit,
		station_count, observation_count, sum_milli_brl, min_milli_brl, max_milli_brl)
		VALUES ($1, '5103403', 'ETHANOL', 'L', 5, 5, 5 * $2::bigint, $2, $2)`, revision, price); err != nil {
		t.Fatal(err)
	}
}

func historyOf(t *testing.T, root string) (State, *enterpriseexport.PriceHistoryPin) {
	t.Helper()
	state, ok := LoadState(root)
	if !ok || !state.Valid() {
		t.Fatalf("state = %+v, %v", state, ok)
	}
	raw, err := os.ReadFile(filepath.Join(state.CandidateDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest enterpriseexport.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	pin := manifest.Sources.PriceHistory
	if (pin == nil) != (state.PriceHistory == "") {
		t.Fatalf("state key %q, pin %+v", state.PriceHistory, pin)
	}
	return state, pin
}

func TestBuildAndReconcileNoticeThePriceHistory(t *testing.T) {
	pool := freshJobsPool(t)
	ctx := context.Background()
	root := t.TempDir()
	station, err := parentdirectory.NewRepository(pool).ResolveCNPJ(ctx, "04218406000104", "Posto A", nil)
	if err != nil {
		t.Fatal(err)
	}
	newest := time.Date(2025, 9, 7, 0, 0, 0, 0, time.UTC)
	week := func(age int, checksum string) string {
		start := newest.AddDate(0, 0, -7*age)
		return seedJobsWeek(t, pool, station.ID, checksum, start, start.AddDate(0, 0, 6), 5999)
	}
	latest := week(0, "now")

	builder := Build{Pool: pool, Root: root, WindowWeeks: 2, PriceHistory: true}
	enqueued := []string{}
	reconcile := Reconcile{Pool: pool, Root: root, WindowWeeks: 2, PriceHistory: true,
		Enqueue: func(_ context.Context, _ BuildPayload, dedupe string) (platformjobs.EnqueueResult, error) {
			enqueued = append(enqueued, dedupe)
			return platformjobs.EnqueueResult{}, nil
		}}
	// build runs one build and reports whether it made a new candidate.
	build := func() bool {
		before, _ := LoadState(root)
		if err := builder.Handle(ctx, platformjobs.Job{}); err != nil {
			t.Fatalf("build: %v", err)
		}
		after, _ := LoadState(root)
		return before.CandidateDir != after.CandidateDir
	}
	asks := func() bool {
		count := len(enqueued)
		if err := reconcile.Handle(ctx, platformjobs.Job{}); err != nil {
			t.Fatalf("reconcile: %v", err)
		}
		return len(enqueued) > count
	}

	// Without city figures there is no section and nothing to notice.
	if !build() {
		t.Fatal("no first build")
	}
	if _, pin := historyOf(t, root); pin != nil {
		t.Fatalf("empty history pinned: %+v", pin)
	}
	if asks() || build() {
		t.Fatal("unchanged data rebuilt")
	}

	// Figures of the newest week appear.
	seedCityFigures(t, pool, latest, 4000)
	if !asks() || !build() {
		t.Fatal("the series did not appear")
	}
	first, pin := historyOf(t, root)
	if pin == nil || len(pin.Weeks) != 1 || pin.Points != 3 {
		t.Fatalf("pin = %+v", pin)
	}
	if asks() || build() {
		t.Fatal("unchanged series rebuilt")
	}

	// A week far outside the station window is imported.
	seedCityFigures(t, pool, week(30, "old"), 3000)
	if !asks() || !build() {
		t.Fatal("a past week was not noticed")
	}
	second, pin := historyOf(t, root)
	if len(pin.Weeks) != 2 || second.ContentSHA256 == first.ContentSHA256 || second.PriceHistory == first.PriceHistory {
		t.Fatalf("past week: pin = %+v", pin)
	}

	// Its sheet is corrected: another revision of the same week.
	seedCityFigures(t, pool, week(30, "corrected"), 3100)
	if !asks() || !build() {
		t.Fatal("a corrected past week was not noticed")
	}
	third, _ := historyOf(t, root)
	if third.ContentSHA256 == second.ContentSHA256 {
		t.Fatal("the correction kept the digest")
	}

	// The portal still builds from a snapshot with the section.
	if _, err := portalgen.Generate(portalgen.Options{SnapshotDir: third.CandidateDir, OutputDir: filepath.Join(t.TempDir(), "portal")}); err != nil {
		t.Fatalf("portal: %v", err)
	}

	// The switch off brings back the export without the section, once.
	builder.PriceHistory, reconcile.PriceHistory = false, false
	if !asks() || !build() {
		t.Fatal("the switch was not noticed")
	}
	if _, pin := historyOf(t, root); pin != nil {
		t.Fatalf("switched off: %+v", pin)
	}
	if asks() || build() {
		t.Fatal("switched off rebuilt again")
	}
}
