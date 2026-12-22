package read

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/loadshed"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

// The room bounds the loads, not only the readers: whoever starts a load keeps
// its place until the load ends, or one client that asks and leaves would hold
// every connection of the request pool.
func TestAbandonedRankingsStayInTheirRoom(t *testing.T) {
	cache := newCoverageCache(128, time.Minute, time.Now)
	var running, most atomic.Int64
	load := func(ctx context.Context) (rankingCoverage, error) {
		n := running.Add(1)
		defer running.Add(-1)
		for {
			m := most.Load()
			if n <= m || most.CompareAndSwap(m, n) {
				break
			}
		}
		select {
		case <-time.After(200 * time.Millisecond):
		case <-ctx.Done():
		}
		return rankingCoverage{}, nil
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = cache.get(r.Context(), rankingCoverageKey{revision: r.URL.Query().Get("k")}, load)
	})
	all := func(*http.Request) bool { return true }
	client := func(*http.Request) (string, error) { return "192.0.2.1", nil }
	room := loadshed.New(map[string]int{"reference": 3}, 3*time.Second, func(*http.Request) string { return "reference" }, nil)
	server := httptest.NewServer(readlimit.New(20, client, all, nil).Middleware(room.Middleware(handler)))
	defer server.Close()
	var wait sync.WaitGroup
	for i := range 120 {
		wait.Go(func() {
			time.Sleep(time.Duration(i) * 5 * time.Millisecond)
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Millisecond)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/?k=%d", server.URL, i), nil)
			if res, err := http.DefaultClient.Do(req); err == nil {
				res.Body.Close()
			}
		})
	}
	wait.Wait()
	if most.Load() > 3 {
		t.Errorf("a room of 3 let %d loads run at once", most.Load())
	}
}
