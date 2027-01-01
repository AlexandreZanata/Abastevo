//go:build integration

package main

import (
	"io"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// Opt in to the two-minute startup window and an equally sampled steady
// interval. Uses a real process and its private loopback metrics.
func TestWarmPublicProcessWindows(t *testing.T) {
	if os.Getenv("ANPFUEL_MEASURE_WARM") != "1" {
		t.Skip("opt-in real-time startup windows")
	}
	f := orgtest.New(t)
	private, scrape := metricsAddress(t)
	start := time.Now()
	h, _ := startAPIProcess(t, f.AdminDSN, "ANPFUEL_FORUM_ENABLED=true", "ANPFUEL_NEARBY_INDEX_ENABLED=true", "ANPFUEL_PUBLIC_CACHE_MB=8", private)
	h.becomesReady()
	t.Logf("ready in %v", time.Since(start))
	misses := func() int {
		return int(metricValue(t, scrape(), `public_cache_reads_total{outcome="miss"}`))
	}
	dbReads := func() int64 {
		var reads int64
		if err := f.Admin.QueryRow(t.Context(), "SELECT xact_commit+xact_rollback FROM pg_stat_database WHERE datname=current_database()").Scan(&reads); err != nil {
			t.Fatal(err)
		}
		return reads
	}
	for _, phase := range []string{"startup", "steady"} {
		before, dbBefore := misses(), dbReads()
		ticker := time.NewTicker(200 * time.Millisecond)
		var values []time.Duration
		refused := 0
		for i := range 600 {
			then := time.Now()
			resp, err := h.client.Get(h.base + startupPaths[i%len(startupPaths)])
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				refused++
			}
			values = append(values, time.Since(then))
			if i == 2 && phase == "startup" {
				t.Logf("first three misses=%d", misses()-before)
			}
			<-ticker.C
		}
		ticker.Stop()
		slices.Sort(values)
		t.Logf("window=%s reads=%d p95=%v refused=%d origin misses=%d database transactions including probes=%d", phase, len(values), values[569], refused, misses()-before, dbReads()-dbBefore)
		if refused != 0 {
			t.Fatal("unexpected public refusals")
		}
	}
}
