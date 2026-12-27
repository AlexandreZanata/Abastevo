//go:build integration

package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/clientbudget"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

func TestCrashLoopbackAndRealClientLimit(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, secret, 8)
	limiter, err := clientbudget.New(pool, []byte(strings.Repeat("k", 32)), nil, "android-crash.v1", 6, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	h := CrashHandler{Enabled: true, Store: adapters.Store{Pool: pool}, Spend: limiter.Spend}
	server := httptest.NewServer(http.HandlerFunc(h.Submit))
	defer server.Close()
	const payload = `{"version":"3.1.0","android":35,"model":"Sample","screen":"home","frames":["app.Map.open:11"]}`
	var wg sync.WaitGroup
	codes := make(chan int, 10)
	// Stay within a single fixed quota window.
	if left := time.Until(time.Now().Truncate(time.Hour).Add(time.Hour)); left < 10*time.Second {
		time.Sleep(left + time.Second)
	}
	for range cap(codes) {
		wg.Go(func() {
			res, err := server.Client().Post(server.URL+"/v1/diagnostics/crashes", "application/json", strings.NewReader(payload))
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			codes <- res.StatusCode
		})
	}
	wg.Wait()
	close(codes)
	counts := map[int]int{}
	for code := range codes {
		counts[code]++
	}
	if counts[204] != 6 || counts[429] != 4 {
		t.Fatal(counts)
	}
	w := httptest.NewRecorder()
	h.Groups(w, httptest.NewRequest("GET", "/v1/admin/crashes", nil))
	var body struct {
		Groups []domain.CrashGroup `json:"groups"`
	}
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body.Groups) != 1 || body.Groups[0].Count != 6 || body.Groups[0].Report.Frames[0] != "app.Map.open:11" {
		t.Fatal("missing aggregate")
	}
}
