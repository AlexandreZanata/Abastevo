//go:build measure

// The national-size measurement of the price history (B-BR-HIST-17): the export
// and the portal refresh of the worker, on synthetic stations and prices, with
// the series read by the real query from a seeded database. It is not a test of
// behaviour. ANPFUEL_TEST_DATABASE_URL names an empty PostGIS database that was
// migrated with cmd/migrate (ANPFUEL_DATABASE_URL); from backend/:
//
//	go test -c -tags=measure -o /tmp/measure ./internal/modules/enterpriseexport/adapters/jobs
//	MEASURE_PHASE=seed /tmp/measure -test.run=NationalSize
//	systemd-run --user --scope -p MemoryMax=1G -p MemorySwapMax=0 env GOMAXPROCS=1 GOMEMLIMIT=640MiB \
//	    MEASURE_PHASE=run MEASURE_HISTORY=on MEASURE_DIR=/tmp/on /tmp/measure -test.run=NationalSize
//
// MEASURE_HISTORY=off with another empty MEASURE_DIR gives the build without the
// series. The RESULT lines hold the figures.
package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	directoryapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
	officialread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
	officialapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

const (
	measureStations  = 45_700 // docs/architecture/sources/national-stations.md
	measureCities    = 600    // cities with ANP figures
	measureSellers   = 8      // surveyed stations of each of those cities
	measureWeeks     = 12     // export window of the production worker
	measureSeries    = officialapp.MaxSeriesWeeks
	measureCapital   = "3550308"
	measureInCapital = 2_000
)

var (
	measureNewest = time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	measureFuels  = []struct{ code, unit string }{
		{"GASOLINE_REGULAR", "L"}, {"GASOLINE_ADDITIVED", "L"}, {"ETHANOL", "L"},
		{"DIESEL_S10", "L"}, {"DIESEL_S500", "L"}, {"CNG", "M3"},
	}
)

type measureNation struct {
	all, surveyed []string
	uf            map[string]string
}

func newMeasureNation(t *testing.T) measureNation {
	table := map[string]municipalities.Entry{}
	if err := json.Unmarshal(municipalities.Raw(), &table); err != nil {
		t.Fatalf("municipalities: %v", err)
	}
	n := measureNation{uf: map[string]string{}}
	for code, m := range table {
		n.uf[code] = m.UF
	}
	for code := range n.uf {
		n.all = append(n.all, code)
	}
	slices.Sort(n.all)
	n.surveyed = append(n.surveyed, measureCapital)
	for i := 0; len(n.surveyed) < measureCities; i++ {
		if code := n.all[i*len(n.all)/measureCities%len(n.all)]; code != measureCapital {
			n.surveyed = append(n.surveyed, code)
		}
	}
	return n
}

func (n measureNation) city(station int) string {
	surveyed := measureCities * measureSellers
	switch {
	case station < surveyed:
		return n.surveyed[station/measureSellers]
	case station < surveyed+measureInCapital:
		return measureCapital
	default:
		return n.all[(station*7919)%len(n.all)]
	}
}

// measureCNPJ is a made-up registry number with valid check digits.
func measureCNPJ(station int) string {
	number := fmt.Sprintf("%08d0001", station+10_000_000)
	for range 2 {
		sum, weight := 0, 2
		for i := len(number) - 1; i >= 0; i-- {
			sum += int(number[i]-'0') * weight
			if weight++; weight > 9 {
				weight = 2
			}
		}
		digit := 11 - sum%11
		if digit >= 10 {
			digit = 0
		}
		number += strconv.Itoa(digit)
	}
	return number
}

func measureUUID(kind, n int) string { return fmt.Sprintf("%08d-0000-4000-8000-%012d", kind, n) }

func measureIndex(id string) int {
	n, _ := strconv.Atoi(id[strings.LastIndexByte(id, '-')+1:])
	return n
}

// ExportPage implements enterpriseexport.StationSource.
func (n measureNation) ExportPage(_ context.Context, after string, limit int) ([]directoryapp.ExportStation, string, error) {
	from := 0
	if after != "" {
		from = measureIndex(after) + 1
	}
	page := []directoryapp.ExportStation{}
	for i := from; i < measureStations && len(page) < limit; i++ {
		city := n.city(i)
		station := directoryapp.ExportStation{
			ID: measureUUID(1, i), DisplayName: fmt.Sprintf("AUTO POSTO NACIONAL NÚMERO %05d LTDA", i),
			LegalName: fmt.Sprintf("COMERCIO DE COMBUSTIVEIS NACIONAL %05d LTDA", i), CNPJ: measureCNPJ(i),
			Address: map[string]string{"street": fmt.Sprintf("AVENIDA BRASIL QUADRA %d", i%900), "number": strconv.Itoa(i % 3000),
				"district": "CENTRO", "postal_code": "78000000", "uf": n.uf[city]},
			MunicipalityCode: city, State: n.uf[city], Status: "active", LocationQuality: "unknown",
		}
		if i%2 == 0 {
			station.LocationQuality = "reviewed"
			station.Coordinates = &directoryapp.LatLon{Lat: -15 - float64(i%1000)/1000, Lon: -56 - float64(i%997)/1000}
		}
		page = append(page, station)
	}
	next := ""
	if len(page) > 0 && measureIndex(page[len(page)-1].ID) < measureStations-1 {
		next = page[len(page)-1].ID
	}
	return page, next, nil
}

func measureRevision(week int) officialapp.ExportRevision {
	start := measureNewest.AddDate(0, 0, -7*(measureWeeks-1-week))
	return officialapp.ExportRevision{
		ID: measureUUID(2, week), SurveyStart: start.Format(time.DateOnly), SurveyEnd: start.AddDate(0, 0, 6).Format(time.DateOnly),
		PublishedAt:    start.AddDate(0, 0, 7).Format(time.RFC3339),
		SourceURL:      fmt.Sprintf("https://example.test/anp-%d.xlsx", week),
		SourceChecksum: fmt.Sprintf("sha256:w%d", week), ParserVersion: "anp-v1",
	}
}

// ExportRevisions implements enterpriseexport.PriceSource.
func (n measureNation) ExportRevisions(context.Context, string, string, string, int) ([]officialapp.ExportRevision, string, error) {
	out := []officialapp.ExportRevision{}
	for week := range measureWeeks {
		out = append(out, measureRevision(week))
	}
	return out, "", nil
}

// ExportPrices implements enterpriseexport.PriceSource: every fuel of every
// surveyed station, CNG only in one city of five.
func (n measureNation) ExportPrices(_ context.Context, revision, after string, limit int) ([]officialapp.ExportPrice, string, error) {
	week, from := measureIndex(revision), 0
	if after != "" {
		from = measureIndex(after) + 1
	}
	total := measureCities * measureSellers * len(measureFuels)
	day := measureNewest.AddDate(0, 0, -7*(measureWeeks-1-week)+2).Format(time.DateOnly)
	page := []officialapp.ExportPrice{}
	at := from
	for ; at < total && len(page) < limit; at++ {
		station, fuel := at/len(measureFuels), measureFuels[at%len(measureFuels)]
		if fuel.code == "CNG" && (station/measureSellers)%5 != 0 {
			continue
		}
		page = append(page, officialapp.ExportPrice{
			ID: measureUUID(3+week, at), RevisionID: revision, StationID: measureUUID(1, station),
			FuelProduct: fuel.code, Unit: fuel.unit, AmountMilliBRL: int64(4000 + (station*7+at*13+week*10)%3000), CollectedOn: day,
		})
	}
	next := ""
	if at < total && len(page) > 0 {
		next = page[len(page)-1].ID
	}
	return page, next, nil
}

func measureSeed(t *testing.T, n measureNation) {
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, os.Getenv("ANPFUEL_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for age := range measureSeries {
		run, revision, start := measureUUID(7, age), measureUUID(8, age), measureNewest.AddDate(0, 0, -7*age)
		batch := &pgx.Batch{}
		batch.Queue(`INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status)
			VALUES ($1, 'https://example.test/a.xlsx', $2, '1', 'completed')`, run, run)
		batch.Queue(`INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, published_at, status)
			VALUES ($1, $2, $3, $4, now(), 'published')`, revision, run, start, start.AddDate(0, 0, 6))
		batch.Queue(`INSERT INTO official_current_revisions (survey_start, survey_end, revision_id) VALUES ($1, $2, $3)`,
			start, start.AddDate(0, 0, 6), revision)
		batch.Queue(`INSERT INTO official_city_week_sources (revision_id, source_checksum, unknown_city_rows, station_count)
			VALUES ($1, 'sum', 0, $2)`, revision, measureCities*measureSellers)
		if err := conn.SendBatch(ctx, batch).Close(); err != nil {
			t.Fatal(err)
		}
		rows := [][]any{}
		for i, city := range n.surveyed {
			for j, fuel := range measureFuels {
				price := int64(4000 + (i*7+j*311+age*13)%3000)
				rows = append(rows, []any{revision, city, fuel.code, fuel.unit, measureSellers, measureSellers,
					price * measureSellers, price - 100, price + 100})
			}
		}
		if _, err := conn.CopyFrom(ctx, pgx.Identifier{"official_city_weeks"}, []string{"revision_id", "municipality_code",
			"fuel_product", "unit", "station_count", "observation_count", "sum_milli_brl", "min_milli_brl", "max_milli_brl"},
			pgx.CopyFromRows(rows)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.Exec(ctx, "ANALYZE"); err != nil {
		t.Fatal(err)
	}
}

// cgroupValue reads one number of the process's control group; key selects a
// line of a keyed file. Zero means that it cannot be read.
func cgroupValue(file, key string) int64 {
	raw, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return 0
	}
	_, path, _ := strings.Cut(strings.TrimSpace(string(raw)), "::")
	raw, err = os.ReadFile(filepath.Join("/sys/fs/cgroup", path, file))
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(raw)) {
		fields := strings.Fields(line)
		if key == "" && len(fields) == 1 || len(fields) == 2 && fields[0] == key {
			value, _ := strconv.ParseInt(fields[len(fields)-1], 10, 64)
			return value
		}
	}
	return 0
}

// measured runs one phase and prints its wall and CPU time and the highest
// anonymous (not reclaimable) and total memory of the group during it.
func measured(t *testing.T, name string, work func() error) {
	stop, done := make(chan struct{}), make(chan [2]int64)
	go func() {
		peak := [2]int64{}
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			peak[0] = max(peak[0], cgroupValue("memory.stat", "anon"))
			peak[1] = max(peak[1], cgroupValue("memory.current", ""))
			select {
			case <-stop:
				done <- peak
				return
			case <-tick.C:
			}
		}
	}()
	cpu := func() time.Duration {
		var usage syscall.Rusage
		_ = syscall.Getrusage(syscall.RUSAGE_SELF, &usage)
		return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
	}
	started, used := time.Now(), cpu()
	err := work()
	wall, used := time.Since(started), cpu()-used
	close(stop)
	peak := <-done
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	fmt.Printf("RESULT phase=%s wall_s=%.1f cpu_s=%.1f peak_anon_mib=%d peak_cgroup_mib=%d\n",
		name, wall.Seconds(), used.Seconds(), peak[0]>>20, peak[1]>>20)
}

// measureExport does what Build.Handle does after it has decided to build.
func measureExport(ctx context.Context, n measureNation, root string, history officialapp.CityWeekSeriesReader) error {
	now := measureNewest.AddDate(0, 0, 10)
	candidate, err := CandidateDir(root, now)
	if err != nil {
		return err
	}
	from := measureRevision(0).SurveyStart
	to := measureRevision(measureWeeks - 1).SurveyEnd
	manifest, err := enterpriseexport.Builder{
		Stations: n, Prices: n, PageSize: defaultPageSize, MaxStations: defaultMaxStations,
		MaxRevisions: defaultMaxRevisions, MaxPrices: defaultMaxPrices, History: history,
		Now: func() time.Time { return now },
	}.Build(ctx, enterpriseexport.Options{FromSurvey: from, ToSurvey: to, OutputDir: candidate})
	if err != nil {
		return err
	}
	snapshot, err := enterpriseexport.ReadSnapshot(candidate)
	if err != nil {
		return err
	}
	projection, err := analytics.Compute(analytics.Input{ContentSHA256: manifest.ContentSHA256,
		Stations: snapshot.Stations, Revisions: snapshot.Revisions, Prices: snapshot.Prices}, analytics.Options{})
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(projection, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(filepath.Join(candidate, "analytics-v1.json"), raw, 0o600); err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	for _, file := range manifest.Files {
		fmt.Printf("RESULT export_file=%s bytes=%d rows=%d\n", file.Name, file.Bytes, file.Rows)
	}
	if pin := manifest.Sources.PriceHistory; pin != nil {
		fmt.Printf("RESULT series=%d points=%d weeks=%d\n", pin.Series, pin.Points, len(pin.Weeks))
	}
	return WriteState(root, State{
		SchemaVersion: StateSchemaVersion, BuiltAt: now.Format(time.RFC3339), ObservedAt: now.Format(time.RFC3339),
		CandidateDir: candidate, ContentSHA256: manifest.ContentSHA256, AnalyticsSHA256: "sha256:" + hex.EncodeToString(sum[:]),
		AnalyticsBytes: int64(len(raw)), FromSurvey: from, ToSurvey: to, OfficialRevisions: pinsFromManifest(manifest),
	})
}

func measureSize(t *testing.T, root string) {
	var pages, files, bytes, historyPages, charts int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files, bytes = files+1, bytes+info.Size()
		if d.Name() != "index.html" {
			return nil
		}
		pages++
		if strings.Contains(path, "/historico/") {
			historyPages++
		}
		if strings.Contains(path, "/precos/") {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if strings.Contains(string(raw), "<svg") && strings.Contains(string(raw), "52 semanas") {
				charts++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("RESULT pages=%d files=%d bytes=%d history_pages=%d pages_with_chart_pt=%d\n",
		pages, files, bytes, historyPages, charts)
}

func TestNationalSizeMeasurement(t *testing.T) {
	phase := os.Getenv("MEASURE_PHASE")
	if phase == "" {
		t.Skip("set MEASURE_PHASE=seed or run")
	}
	nation := newMeasureNation(t)
	if phase == "seed" {
		measureSeed(t, nation)
		return
	}
	ctx := t.Context()
	dir := os.Getenv("MEASURE_DIR")
	if dir == "" {
		t.Fatal("set MEASURE_DIR")
	}
	exportRoot, portalRoot := filepath.Join(dir, "export"), filepath.Join(dir, "portal")
	var history officialapp.CityWeekSeriesReader
	if os.Getenv("MEASURE_HISTORY") == "on" {
		conn, err := pgx.Connect(ctx, os.Getenv("ANPFUEL_TEST_DATABASE_URL"))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(context.Background())
		history = officialread.NewExportReader(conn)
	}
	measured(t, "export", func() error { return measureExport(ctx, nation, exportRoot, history) })
	const site = "https://abastevo.com.br"
	measured(t, "refresh", func() error {
		return Refresh{ExportRoot: exportRoot, PortalRoot: portalRoot, SiteURL: site, LandingURL: site, Indexable: true}.
			Handle(ctx, platformjobs.Job{})
	})
	fmt.Printf("RESULT group_peak_mib=%d oom_kills=%d\n",
		cgroupValue("memory.peak", "")>>20, cgroupValue("memory.events", "oom_kill"))
	release, _, err := portalgen.CurrentRelease(portalRoot, site, false)
	if err != nil {
		t.Fatalf("no release: %v", err)
	}
	fmt.Printf("RESULT release=%s\n", release.ContentSHA256)
	measureSize(t, filepath.Join(portalRoot, portalgen.ReleaseDir, strings.TrimPrefix(release.ContentSHA256, "sha256:")))
}
