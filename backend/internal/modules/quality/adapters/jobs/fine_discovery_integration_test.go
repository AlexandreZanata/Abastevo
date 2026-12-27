//go:build integration

package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	quality "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/quality"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters/native"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/application"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
)

func listFines(refs *[]native.FineRef) func(context.Context) (native.FineListing, error) {
	return func(context.Context) (native.FineListing, error) { return native.FineListing{Refs: *refs}, nil }
}

func TestFineDiscoveryNamesUnknownFilesAndReadsTheKnownOnes(t *testing.T) {
	p := freshJobsDB(t)
	ctx := context.Background()
	ref := func(year string) native.FineRef {
		return native.FineRef{URL: "https://www.gov.br" + native.FineResourcePrefix + "multas-aplicadas-" + year + ".csv", Period: year}
	}
	listing := native.FineListing{Refs: []native.FineRef{ref("2025"), ref("2026")}, Unknown: []string{"https://www.gov.br/sicom-2026.xlsx"}}
	d := FineDiscovery{Pool: p, Serial: adapters.NativeSourceSerial(p), List: func(context.Context) (native.FineListing, error) {
		if len(listing.Refs) == 0 {
			return listing, errors.New("private listing failure")
		}
		return listing, nil
	}, Inspect: func(_ context.Context, r native.FineRef) (application.InventoryEntry, error) {
		return application.InventoryEntry{URL: r.URL, Label: r.Period, SHA256: strings.Repeat("a", 64), Bytes: 100}, nil
	}, Enqueue: func(ctx context.Context, payload ImportPayload, key string) (platformjobs.EnqueueResult, error) {
		raw, e := json.Marshal(payload)
		if e != nil {
			return platformjobs.EnqueueResult{}, e
		}
		return platformjobs.Enqueue(ctx, p, NativeFineImportKind, raw, key, 3, time.Time{})
	}}
	queued := func() string {
		var years string
		if e := p.QueryRow(ctx, "SELECT coalesce(string_agg(payload->>'edition', ',' ORDER BY payload->>'edition'), '') FROM job_queue WHERE kind=$1", NativeFineImportKind).Scan(&years); e != nil {
			t.Fatal(e)
		}
		return years
	}
	told := func(e error) {
		t.Helper()
		if e == nil || !strings.Contains(e.Error(), "unknown-address: ") || !strings.Contains(e.Error(), "https://www.gov.br/sicom-2026.xlsx") || strings.Contains(e.Error(), "private") {
			t.Fatal("unknown file not named", e)
		}
	}
	told(d.Handle(ctx, platformjobs.Job{}))
	told(d.Handle(ctx, platformjobs.Job{}))
	if got := queued(); got != "2025,2026" {
		t.Fatal("known files not queued", got)
	}
	listing.Refs = nil
	told(d.Handle(ctx, platformjobs.Job{}))
	listing = native.FineListing{Refs: []native.FineRef{ref("2025"), ref("2026")}}
	if e := d.Handle(ctx, platformjobs.Job{}); e != nil {
		t.Fatal("known page reported", e)
	}
	if got := queued(); got != "2025,2026" {
		t.Fatal("known files queued again", got)
	}
}

func TestFineDiscoveryCursorRecoveryCorrectionDeadBudgetAndConcurrency(t *testing.T) {
	p := freshJobsDB(t)
	ctx := context.Background()
	ref := func(year string) native.FineRef {
		return native.FineRef{URL: "https://www.gov.br" + native.FineResourcePrefix + "multas-aplicadas-" + year + ".csv", Period: year}
	}
	refs := []native.FineRef{ref("2025"), ref("2020"), ref("2024")}
	var inspected []string
	hashes := map[string]string{"2020": strings.Repeat("a", 64), "2024": strings.Repeat("b", 64), "2025": strings.Repeat("c", 64)}
	d := FineDiscovery{Pool: p, Serial: adapters.NativeSourceSerial(p), List: listFines(&refs), Inspect: func(_ context.Context, r native.FineRef) (application.InventoryEntry, error) {
		inspected = append(inspected, r.Period)
		return application.InventoryEntry{URL: r.URL, Label: r.Period, SHA256: hashes[r.Period], Bytes: 100}, nil
	}, Enqueue: func(ctx context.Context, payload ImportPayload, key string) (platformjobs.EnqueueResult, error) {
		b, e := json.Marshal(payload)
		if e != nil {
			return platformjobs.EnqueueResult{}, e
		}
		return platformjobs.Enqueue(ctx, p, NativeFineImportKind, b, key, 3, time.Time{})
	}}
	cursor := func() string {
		row, e := quality.New(p).GetDiscoveryCursor(ctx, d.Kind())
		if errors.Is(e, pgx.ErrNoRows) {
			return ""
		}
		if e != nil {
			t.Fatal(e)
		}
		return row.CursorUrl
	}
	count := func(want int) {
		var n int
		if e := p.QueryRow(ctx, "SELECT count(*) FROM job_queue WHERE kind=$1", NativeFineImportKind).Scan(&n); e != nil || n != want {
			t.Fatal("unexpected import jobs", n, want, e)
		}
	}
	// Lost cursor acknowledgment after enqueue must converge the next retry.
	if _, e := p.Exec(ctx, `CREATE FUNCTION synthetic_fine_cursor_failure() RETURNS trigger LANGUAGE plpgsql AS $test$ BEGIN RAISE EXCEPTION 'private failure'; END $test$;
CREATE TRIGGER synthetic_fine_cursor_failure BEFORE INSERT OR UPDATE ON quality_discovery_cursors FOR EACH ROW EXECUTE FUNCTION synthetic_fine_cursor_failure()`); e != nil {
		t.Fatal(e)
	}
	if e := d.Handle(ctx, platformjobs.Job{}); e == nil || strings.Contains(e.Error(), "private") {
		t.Fatal("lost cursor acknowledgment accepted/leaked", e)
	}
	count(1)
	if cursor() != "" {
		t.Fatal("failed cursor advanced")
	}
	if _, e := p.Exec(ctx, "DROP TRIGGER synthetic_fine_cursor_failure ON quality_discovery_cursors; DROP FUNCTION synthetic_fine_cursor_failure()"); e != nil {
		t.Fatal(e)
	}
	for range 3 {
		if e := d.Handle(ctx, platformjobs.Job{}); e != nil {
			t.Fatal(e)
		}
	}
	count(3)
	if strings.Join(inspected, ",") != "2020,2020,2024,2025" || cursor() != ref("2025").URL {
		t.Fatal("starvation/unbounded inspection", inspected)
	}
	if _, e := p.Exec(ctx, "UPDATE job_queue SET status='dead',attempts=3 WHERE kind=$1", NativeFineImportKind); e != nil {
		t.Fatal(e)
	}
	for range 3 {
		if e := d.Handle(ctx, platformjobs.Job{}); e != nil {
			t.Fatal(e)
		}
	}
	count(3)
	var untouched int
	if e := p.QueryRow(ctx, "SELECT count(*) FROM job_queue WHERE kind=$1 AND status='dead' AND attempts=3", NativeFineImportKind).Scan(&untouched); e != nil || untouched != 3 {
		t.Fatal("dead attempt budget reset", untouched, e)
	}
	hashes["2024"] = strings.Repeat("d", 64)
	for range 2 {
		if e := d.Handle(ctx, platformjobs.Job{}); e != nil {
			t.Fatal(e)
		}
	}
	count(4)
	if cursor() != ref("2024").URL {
		t.Fatal("correction cursor not advanced")
	}
	// Three simultaneous runs serialize the shared cursor and each inspect one
	// successive resource, instead of regressing/duplicating scan progress.
	before := len(inspected)
	var wg sync.WaitGroup
	errs := make(chan error, 3)
	for range 3 {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- d.Handle(ctx, platformjobs.Job{}) }()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	if strings.Join(inspected[before:], ",") != "2025,2020,2024" || cursor() != ref("2024").URL {
		t.Fatal("cursor serialization failed", inspected[before:])
	}
	count(4)
	var foreign int
	if e := p.QueryRow(ctx, "SELECT count(*) FROM quality_discovery_cursors WHERE kind='quality-discovery'").Scan(&foreign); e != nil || foreign != 0 {
		t.Fatal("PMQC cursor touched", foreign, e)
	}
}

func TestFineDiscoveryFailuresKeepCursorAndEnqueueNothing(t *testing.T) {
	p := freshJobsDB(t)
	ctx := context.Background()
	ref := native.FineRef{URL: "https://www.gov.br" + native.FineResourcePrefix + "multas-aplicadas-2025.csv", Period: "2025"}
	entry := application.InventoryEntry{URL: ref.URL, Label: ref.Period, SHA256: strings.Repeat("a", 64), Bytes: 10}
	d := FineDiscovery{Pool: p, Serial: adapters.NativeSourceSerial(p), List: listFines(&[]native.FineRef{ref}), Inspect: func(context.Context, native.FineRef) (application.InventoryEntry, error) { return entry, nil }, Enqueue: func(context.Context, ImportPayload, string) (platformjobs.EnqueueResult, error) {
		return platformjobs.EnqueueResult{}, errors.New("private enqueue failure")
	}}
	for _, tc := range []struct {
		name   string
		change func(*FineDiscovery)
	}{
		{"list failure", func(d *FineDiscovery) {
			d.List = func(context.Context) (native.FineListing, error) {
				return native.FineListing{}, errors.New("private source failure")
			}
		}},
		{"duplicate refs", func(d *FineDiscovery) {
			d.List = listFines(&[]native.FineRef{ref, ref})
		}},
		{"foreign period", func(d *FineDiscovery) {
			r := ref
			r.Period = "2024"
			d.List = listFines(&[]native.FineRef{r})
		}},
		{"inspect failure", func(d *FineDiscovery) {
			d.Inspect = func(context.Context, native.FineRef) (application.InventoryEntry, error) {
				return application.InventoryEntry{}, errors.New("private body")
			}
		}},
		{"wrong identity", func(d *FineDiscovery) {
			d.Inspect = func(context.Context, native.FineRef) (application.InventoryEntry, error) {
				r := entry
				r.URL += "?x"
				return r, nil
			}
		}},
		{"invalid hash", func(d *FineDiscovery) {
			d.Inspect = func(context.Context, native.FineRef) (application.InventoryEntry, error) {
				r := entry
				r.SHA256 = "bad"
				return r, nil
			}
		}},
		{"oversize", func(d *FineDiscovery) {
			d.Inspect = func(context.Context, native.FineRef) (application.InventoryEntry, error) {
				r := entry
				r.Bytes = 101 << 20
				return r, nil
			}
		}},
		{"enqueue failure", func(*FineDiscovery) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := d
			tc.change(&c)
			if e := c.Handle(ctx, platformjobs.Job{}); e == nil || strings.Contains(e.Error(), "private") {
				t.Fatal("failure accepted/leaked", e)
			}
			var n int
			if e := p.QueryRow(ctx, "SELECT (SELECT count(*) FROM quality_discovery_cursors)+(SELECT count(*) FROM job_queue)").Scan(&n); e != nil || n != 0 {
				t.Fatal("failed planning advanced", n, e)
			}
		})
	}
}

func TestFineDiscoverySevenVerifiedResourcesKeepPeriodAndOneStepBudget(t *testing.T) {
	p := freshJobsDB(t)
	ctx := context.Background()
	var page strings.Builder
	for _, file := range []string{"multas-aplicadas-2025.csv", "multas-aplicadas-2016a2019.csv", "multas-aplicadas-2020.csv", "multas-2021-junho22.xlsx", "multas-aplicadas-2022.csv", "multas-aplicadas-2023.csv", "multas-aplicadas-2024.csv"} {
		page.WriteString(`<a href="https://www.gov.br` + native.FineResourcePrefix + file + `">misleading label</a>`)
	}
	listing, e := native.ParseFineListingPage(native.FineListingPage, []byte(page.String()))
	refs := listing.Refs
	if e != nil || len(refs) != 7 {
		t.Fatal("seven source hrefs", e)
	}
	var inspected []string
	d := FineDiscovery{Pool: p, Serial: adapters.NativeSourceSerial(p), List: listFines(&refs), Inspect: func(_ context.Context, ref native.FineRef) (application.InventoryEntry, error) {
		inspected = append(inspected, ref.Period)
		return application.InventoryEntry{URL: ref.URL, Label: ref.Period, SHA256: strings.Repeat("a", 64), Bytes: 100}, nil
	}, Enqueue: func(ctx context.Context, payload ImportPayload, key string) (platformjobs.EnqueueResult, error) {
		raw, e := json.Marshal(payload)
		if e != nil {
			return platformjobs.EnqueueResult{}, e
		}
		if _, e = decodeFinePayload(raw); e != nil {
			return platformjobs.EnqueueResult{}, e
		}
		return platformjobs.Enqueue(ctx, p, NativeFineImportKind, raw, key, 3, time.Time{})
	}}
	for cycle := 0; cycle < 2; cycle++ {
		for i, ref := range refs {
			before := len(inspected)
			if e := d.Handle(ctx, platformjobs.Job{}); e != nil {
				t.Fatal(e)
			}
			if len(inspected) != before+1 || inspected[before] != ref.Period {
				t.Fatal("unbounded/skipped discovery", i)
			}
			cursor, e := quality.New(p).GetDiscoveryCursor(ctx, d.Kind())
			if e != nil || cursor.CursorUrl != ref.URL {
				t.Fatal("cursor progression", e)
			}
		}
		var total int
		if e := p.QueryRow(ctx, `SELECT count(*) FROM job_queue WHERE kind=$1`, NativeFineImportKind).Scan(&total); e != nil || total != 7 {
			t.Fatal("periods collapsed/invented", total, e)
		}
		if cycle == 0 {
			if _, e := p.Exec(ctx, `UPDATE job_queue SET status='dead',attempts=3 WHERE kind=$1`, NativeFineImportKind); e != nil {
				t.Fatal(e)
			}
		}
	}
	var untouched int
	if e := p.QueryRow(ctx, `SELECT count(*) FROM job_queue WHERE kind=$1 AND status='dead' AND attempts=3`, NativeFineImportKind).Scan(&untouched); e != nil || untouched != 7 {
		t.Fatal("dead job budgets changed", untouched, e)
	}
	rows, e := p.Query(ctx, `SELECT payload FROM job_queue WHERE kind=$1`, NativeFineImportKind)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var raw []byte
		if e := rows.Scan(&raw); e != nil {
			t.Fatal(e)
		}
		payload, e := decodeFinePayload(raw)
		if e != nil || seen[payload.Edition] {
			t.Fatal("queued profile lost", e)
		}
		seen[payload.Edition] = true
	}
	if rows.Err() != nil || len(seen) != 7 || !seen["2016-2019"] || !seen["2021"] {
		t.Fatal("group or misnamed CSV was guessed away", rows.Err())
	}
}
