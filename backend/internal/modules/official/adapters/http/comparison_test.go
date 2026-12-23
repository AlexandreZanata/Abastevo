package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

const (
	testFamily  = "11111111-1111-4111-8111-111111111111"
	testStation = "22222222-2222-4222-8222-222222222222"
)

type comparisonProbe struct {
	err   error
	reads int
}

func (p *comparisonProbe) Comparisons(context.Context, []string) ([]application.ComparisonFacts, error) {
	p.reads++
	return nil, p.err
}

func askComparison(h ComparisonHandler, contentType, body string) *httptest.ResponseRecorder {
	router := chi.NewRouter()
	h.RegisterRoutes(router)
	r := httptest.NewRequest(http.MethodPost, "/v1/prices/comparison", strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

func TestComparisonNeedsProofAndCapability(t *testing.T) {
	body := func(ids string) string {
		return `{"family_id":"` + testFamily + `","access_token":"synthetic","station_ids":[` + ids + `]}`
	}
	good := body(`"` + testStation + `"`)
	many := `"` + testStation + `"`
	for i := range application.MaxComparedStations {
		many += `,"` + strings.Replace(testStation, "22222222-", "2222222"+string(rune('a'+i%6))+"-", 1)[:24] + strings.Repeat(string(rune('a'+i%6)), 10) + string(rune('0'+i/10)) + string(rune('0'+i%10)) + `"`
	}
	for name, tc := range map[string]struct {
		kind, body             string
		owner, allowed, stored error
		status, reads          int
	}{
		"allowed":         {body: good, status: 200, reads: 1},
		"not json":        {kind: "text/plain", body: good, status: 400},
		"broken":          {body: `{"family_id":`, status: 400},
		"no station":      {body: body(""), status: 400},
		"bad station":     {body: body(`"' OR 1=1"`), status: 400},
		"same twice":      {body: body(`"` + testStation + `","` + testStation + `"`), status: 400},
		"too many":        {body: body(many), status: 400},
		"no session":      {body: `{"station_ids":["` + testStation + `"]}`, status: 400},
		"refused proof":   {body: good, owner: ErrComparisonAuth, status: 401},
		"free account":    {body: good, allowed: ErrComparisonDenied, status: 403},
		"proof is down":   {body: good, owner: errors.New("down"), status: 503},
		"database down":   {body: good, stored: errors.New("down"), status: 503, reads: 1},
		"capability down": {body: good, allowed: errors.New("down"), status: 503},
	} {
		t.Run(name, func(t *testing.T) {
			probe := &comparisonProbe{err: tc.stored}
			h := ComparisonHandler{
				Read:    probe,
				Owner:   func(*http.Request, string, string) (string, error) { return "owner", tc.owner },
				Allowed: func(context.Context, string) error { return tc.allowed },
			}
			if tc.kind == "" {
				tc.kind = "application/json"
			}
			w := askComparison(h, tc.kind, tc.body)
			if w.Code != tc.status || probe.reads != tc.reads {
				t.Fatalf("status %d after %d reads, want %d after %d: %s", w.Code, probe.reads, tc.status, tc.reads, w.Body)
			}
			if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
				t.Errorf("a private answer may be stored: %v", w.Header())
			}
			if tc.status == 200 && !strings.Contains(w.Body.String(), `"stations":[{"station_id":"`+testStation+`","fuels":[]}]`) {
				t.Errorf("body = %s", w.Body)
			}
		})
	}
}
