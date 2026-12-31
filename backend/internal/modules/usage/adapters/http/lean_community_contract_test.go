package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanCommunityUsageWeb(t *testing.T) {
	type in struct {
		Origins     []string
		OptOut      bool `json:"opt_out"`
		Event, Page string
	}
	type out struct {
		Status  int
		Counted bool
	}
	leancontract.Replay(t, "community/usage-web", func(c in) out {
		var answers []out
		for _, signal := range []string{"DNT", "Sec-GPC"} {
			lookups := 0
			traffic, saved := testTraffic(func(*http.Request) string { lookups++; return "SP" })
			body, _ := json.Marshal(map[string]string{"event": c.Event, "page": c.Page})
			r := httptest.NewRequest(http.MethodPost, "/v1/usage/web", strings.NewReader(string(body)))
			r.Header.Set("Content-Type", "application/json")
			r.Header["Origin"] = c.Origins
			if c.OptOut {
				r.Header.Set(signal, "1")
			}
			w := httptest.NewRecorder()
			traffic.Web(w, r)
			if err := traffic.Recorder.Flush(t.Context()); err != nil {
				t.Fatal(err)
			}
			counted := false
			for key, n := range saved.counts {
				counted = counted || key.Step == domain.Step(c.Event+":"+c.Page) && n == 1
			}
			if !counted && (len(saved.counts) > 0 || lookups > 0) {
				t.Errorf("%+v left %v and looked the state up %d times", c, saved.counts, lookups)
			}
			// Only a page load has a state; a click on the store link is one count and no visit.
			visits := 0
			if counted && c.Event == "visit" {
				visits = 1
			}
			if counted && (len(saved.counts) != 1+visits || lookups != visits) {
				t.Errorf("%+v counted %v and looked the state up %d times", c, saved.counts, lookups)
			}
			answers = append(answers, out{Status: w.Code, Counted: counted})
		}
		if answers[0] != answers[1] {
			t.Errorf("%+v: the two privacy signals differ", c)
		}
		return answers[0]
	})
}
