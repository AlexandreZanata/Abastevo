package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
)

type fakeCrashes struct {
	saved []domain.Crash
	err   error
}

func (f *fakeCrashes) RecordCrash(_ context.Context, c domain.Crash) error {
	f.saved = append(f.saved, c)
	return f.err
}
func (f *fakeCrashes) CrashGroups(context.Context) ([]domain.CrashGroup, error) { return nil, f.err }

func TestCrashAdmission(t *testing.T) {
	const good = `{"version":"3.1.96","android":35,"model":"Test-1","screen":"map","frames":["com.anpfuel.Map.open:11"]}`
	for _, tc := range []struct {
		name, body string
		enabled    bool
		wait       time.Duration
		err        error
		status     int
	}{
		{"off", good, false, 0, nil, 404}, {"ok", good, true, 0, nil, 204},
		{"empty", strings.Replace(good, `"com.anpfuel.Map.open:11"`, "", 1), true, 0, nil, 204},
		{"unknown", strings.Replace(good, "{", `{"message":"private",`, 1), true, 0, nil, 400},
		{"message", strings.Replace(good, "open:11", "open:11 private", 1), true, 0, nil, 400},
		{"route", strings.Replace(good, "map", "map/123", 1), true, 0, nil, 400},
		{"large", good + strings.Repeat(" ", 8192), true, 0, nil, 413},
		{"quota", good, true, time.Hour, nil, 429}, {"broken", good, true, 0, errors.New("down"), 503},
		{"extra", good + good, true, 0, nil, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeCrashes{}
			h := CrashHandler{Enabled: tc.enabled, Store: f, Spend: func(*http.Request) (time.Duration, error) {
				if !tc.enabled {
					t.Fatal("spent while off")
				}
				return tc.wait, tc.err
			}}
			r := httptest.NewRequest("POST", "/v1/diagnostics/crashes", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.Submit(w, r)
			if w.Code != tc.status || (len(f.saved) == 1) != (tc.status == 204) || strings.Contains(w.Body.String(), "private") {
				t.Fatalf("code %d, writes %d", w.Code, len(f.saved))
			}
		})
	}
}
