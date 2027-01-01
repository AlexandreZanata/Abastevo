//go:build integration && linux

package adapters_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/media"
	importer "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5/pgxpool"
)

type measuredJob struct {
	name    string
	work    func(context.Context) error
	age     time.Duration
	runs    int
	failure error
}

func (j *measuredJob) Kind() string { return j.name }
func (j *measuredJob) Version() int { return 1 }
func (j *measuredJob) Handle(ctx context.Context, item jobs.Job) error {
	j.age = time.Since(item.CreatedAt)
	j.runs++
	j.failure = j.work(ctx)
	return j.failure
}

func workerSnapshot(t *testing.T, updated bool) string {
	t.Helper()
	path := t.TempDir()
	stamp, digest := "2026-10-24T12:00:00Z", "sha256:"+strings.Repeat("a", 64)
	if updated {
		stamp, digest = "2026-10-24T16:10:00Z", "sha256:"+strings.Repeat("b", 64)
	}
	write := func(file string, rows ...any) {
		var body bytes.Buffer
		for _, row := range rows {
			if err := json.NewEncoder(&body).Encode(row); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(path, file), body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json", enterpriseexport.Manifest{SchemaVersion: enterpriseexport.SchemaVersion, ContentVersion: enterpriseexport.ContentVersion, PublicFieldPolicy: enterpriseexport.PublicFieldPolicy, BuiltAt: stamp, ContentSHA256: digest})
	rev := enterpriseexport.Revision{RevisionID: "00000000-0000-4000-8000-000000000011", SurveyStart: "2026-10-11", SurveyEnd: "2026-10-17", PublishedAt: "2026-10-18T12:00:00Z", SourceURL: "https://example.test/fixture.xlsx", SourceChecksum: "sha256:synthetic", ParserVersion: "anp-v1"}
	write("revisions.jsonl", rev)
	input := analytics.Input{ContentSHA256: digest, Revisions: []enterpriseexport.Revision{rev}}
	var stations, prices []any
	for i := range 350 {
		s := enterpriseexport.Station{StationID: fmt.Sprintf("10000000-0000-4000-8000-%012d", i), DisplayName: fmt.Sprintf("Synthetic %d", i), State: "SP", MunicipalityCode: "3550308", OperationStatus: "active", LocationQuality: "unknown"}
		if i%10 == 0 {
			s.State, s.MunicipalityCode = "MG", "3106200"
			if updated {
				s.DisplayName += " Revised"
			}
		}
		p := enterpriseexport.Price{PriceID: fmt.Sprintf("synthetic-%d", i), RevisionID: rev.RevisionID, StationID: s.StationID, FuelProduct: "GASOLINE_REGULAR", Unit: "L", AmountMilliBRL: 6000, Currency: "BRL", CollectedOn: "2026-10-15"}
		input.Stations = append(input.Stations, s)
		input.Prices = append(input.Prices, p)
		stations = append(stations, s)
		prices = append(prices, p)
	}
	write("stations.jsonl", stations...)
	write("prices.jsonl", prices...)
	projection, err := analytics.Compute(input, analytics.Options{})
	if err != nil {
		t.Fatal(err)
	}
	write("analytics-v1.json", projection)
	return path
}

// Each run gets distinct archive metadata so the durable importer exercises
// publication instead of returning early for an unchanged workbook.
func weeklyImport(t *testing.T, pool *pgxpool.Pool, sheet []byte, revision string) func(context.Context) error {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(sheet), int64(len(sheet)))
	if err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	next := zip.NewWriter(&buffer)
	if err := next.SetComment(revision); err != nil {
		t.Fatal(err)
	}
	for _, file := range archive.File {
		if err := next.Copy(file); err != nil {
			t.Fatal(err)
		}
	}
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/synthetic.xlsx" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(buffer.Bytes())
	}))
	t.Cleanup(srv.Close)
	host, p, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(p)
	if err != nil {
		t.Fatal(err)
	}
	addr := netip.MustParseAddr(host)
	if !addr.IsLoopback() {
		t.Fatal("test loopback required")
	}
	fetch := source.NewFetcher([]source.Entry{{ID: "fixture", Host: host, PathPrefix: "/", FileGlob: "*.xlsx", Ports: []int{port}}})
	fetch.InsecureTLS = true // httptest certificate, bound to this exact loopback endpoint
	fetch.IPAllow = func(candidate netip.Addr) bool { return candidate.Unmap() == addr.Unmap() }
	published := false
	im := official.Import{Fetch: &fetch, Parser: anp.Parser{Limits: anp.DefaultLimits()}, Import: importer.NewImporter(pool), DB: pool,
		Resolve: func(ctx context.Context, cnpj, name string, address map[string]string) (string, error) {
			station, err := directory.NewRepository(pool).ResolveCNPJ(ctx, cnpj, name, address)
			return station.ID, err
		}, AfterPublish: func(context.Context, string) error { published = true; return nil }}
	raw, err := json.Marshal(official.ImportPayload{Version: 1, SourceURL: srv.URL + "/synthetic.xlsx", SurveyStart: "2026-10-11", SurveyEnd: "2026-10-17"})
	if err != nil {
		t.Fatal(err)
	}
	return func(ctx context.Context) error {
		for range 100 {
			if check := official.CheckWorkbook(im.Parser, sheet); check.Rows != 3 {
				return errors.New("workbook failed")
			}
		}
		if err := im.Handle(ctx, jobs.Job{Payload: raw}); err != nil {
			return err
		}
		if !published {
			return errors.New("weekly import was not published")
		}
		return nil
	}
}

// TestWorkerPeakAndPublication measures overlap before scheduling limits.
// The queue, publication, image check, report and workbook import run in
// one process. No resources outside the disposable fixture are contacted.
func TestWorkerPeakAndPublication(t *testing.T) {
	if os.Getenv("ANPFUEL_MEASURE_WORKER") != "1" {
		t.Skip("opt-in overlapping worker load")
	}
	fleet := newCapacityFleet(t, nil)
	fleet.grow(t, 1)
	db := fleet.x.f.RuntimePool(t, 10)
	public := capacityPublic(t, fleet.x, db)
	report := reportRecoveryFixture(t, fleet.x, db)
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 4000, 3000)), nil); err != nil {
		t.Fatal(err)
	}
	sheet, err := os.ReadFile("../../../../../contracts/testdata/map/anp-station-prices-real-layout-v1.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "root")
	const site = "https://portal.example"
	seed := &portalgen.PageReuse{}
	out := filepath.Join(t.TempDir(), "initial")
	first, err := portalgen.Generate(portalgen.Options{SnapshotDir: workerSnapshot(t, false), OutputDir: out, SiteURL: site, Reuse: seed})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := portalgen.Promote(portalgen.PromoteOptions{ArtifactDir: out, RootDir: root, SiteURL: site}); err != nil {
		t.Fatal(err)
	}
	next := workerSnapshot(t, true)
	previous := ""
	role, password := fleet.x.f.ProvisionScriptRole(t)
	workerDB := fleet.x.f.ScriptRuntimePool(t, role, password, 10)
	for _, incremental := range []bool{false, true} {
		out = filepath.Join(t.TempDir(), "candidate")
		publishRoot := filepath.Join(t.TempDir(), "root")
		var reuse *portalgen.PageReuse
		if incremental {
			reuse = &portalgen.PageReuse{Root: root, Content: first.ContentSHA256, Previous: seed.Index}
			publishRoot = root
		}
		var result portalgen.Result
		var publishing time.Duration
		work := []*measuredJob{
			{name: "portal", work: func(ctx context.Context) error {
				then := time.Now()
				generated, err := portalgen.Generate(portalgen.Options{Context: ctx, SnapshotDir: next, OutputDir: out, SiteURL: site, Reuse: reuse})
				if err != nil {
					return err
				}
				result = generated
				_, err = portalgen.Promote(portalgen.PromoteOptions{ArtifactDir: out, RootDir: publishRoot, SiteURL: site, Context: ctx})
				publishing = time.Since(then)
				return err
			}},
			{name: "weekly", work: weeklyImport(t, workerDB, sheet, fmt.Sprint(incremental))},
			{name: "photo", work: func(context.Context) error { _, err := media.Sanitize(photo.Bytes()); return err }},
			{name: "report", work: report},
		}
		runtime.GC()
		var g sync.WaitGroup
		ctx, cancel := context.WithCancel(t.Context())
		var reads []time.Duration
		var heap, peakRSS uint64
		done := make(chan struct{})
		go func() {
			defer close(done)
			for ctx.Err() == nil {
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				heap = max(heap, m.HeapAlloc)
				if info, err := os.ReadFile("/proc/self/statm"); err == nil {
					var size, rss uint64
					_, _ = fmt.Sscan(string(info), &size, &rss)
					peakRSS = max(peakRSS, rss*uint64(os.Getpagesize()))
				}
				started := time.Now()
				if code := readPublic(ctx, public); code != 200 && ctx.Err() == nil {
					t.Error("public read", code)
				}
				reads = append(reads, time.Since(started))
				time.Sleep(20 * time.Millisecond)
			}
		}()
		cpu, start := capacityCPU(), time.Now()
		for _, job := range work {
			if _, err := jobs.Enqueue(t.Context(), db, job.name, []byte(`{"version":1}`), "", 2, time.Time{}); err != nil {
				t.Fatal(err)
			}
		}
		for _, job := range work {
			g.Go(func() {
				d := jobs.Dispatcher{Queue: jobs.NewQueue(db), Handlers: map[string]jobs.Handler{job.name: job}, Kind: job.name, WorkerID: "test"}
				if found, err := d.RunOnce(ctx); !found || err != nil {
					t.Error("worker", job.name, found, err)
				}
			})
		}
		g.Wait()
		cancel()
		<-done
		var oldest time.Duration
		for _, job := range work {
			oldest = max(oldest, job.age)
			var n int
			if err := db.QueryRow(t.Context(), "SELECT count(*) FROM job_queue WHERE kind=$1 AND status<>'done'", job.name).Scan(&n); err != nil || n != 0 || job.runs != 1 {
				t.Fatal("unfinished worker job", job.name, n, err, job.failure)
			}
		}
		if previous != "" && previous != result.ContentSHA256 {
			t.Fatal("incremental release differed from full release")
		}
		previous = result.ContentSHA256
		reused := 0
		if reuse != nil {
			reused = reuse.Reused
			if reused == 0 {
				t.Fatal("regional change triggered a full rebuild")
			}
		}
		t.Logf("pages=%d reused=%d rendered=%d publish=%v drain=%v CPU=%v maxHeapMiB=%.1f peakRSSMiB=%.1f queueAge=%v public=%d p95=%v", result.Pages, reused, result.Pages-reused, publishing, time.Since(start), capacityCPU()-cpu, float64(heap)/(1<<20), float64(peakRSS)/(1<<20), oldest, len(reads), fleetP95(reads))
	}
}
