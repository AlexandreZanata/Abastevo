package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/go-chi/chi/v5"
)

type issuanceLookup func(context.Context, string) (app.Publication, error)

func (fn issuanceLookup) PublishedReport(ctx context.Context, s string) (app.Publication, error) {
	return fn(ctx, s)
}

func TestVerifyReportRefusesFilesAndAmbiguityBeforeLookup(t *testing.T) {
	router := chi.NewRouter()
	RegisterVerification(router, issuanceLookup(func(context.Context, string) (app.Publication, error) {
		t.Fatal("looked up an invalid request")
		return app.Publication{}, nil
	}))
	serial := "0123456789abcdef0123456789abcdef"
	key := `"serial":"` + serial + `"`
	for _, input := range []string{
		"%PDF-1.4", "null", "{}", `{"Serial":"` + serial + `"}`, `{"serial":null}`, `{"serial":"x"}`, `{"serial":"` + strings.ToUpper(serial) + `"}`,
		"{" + key + "," + key + "}", "{" + key + "}{}", "{" + key + "}" + strings.Repeat(" ", 512),
		"{" + key + `,"pdf":"%PDF-1.4"}`, "{" + key + `,"page":null}`, "{" + key + `,"page":"1"}`,
		"{" + key + `,"page":0}`, "{" + key + `,"page":33}`, "{" + key + `,"sha256":null}`,
		"{" + key + `,"sha256":""}`, "{" + key + `,"sha256":"x"}`,
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", VerificationPath, strings.NewReader(input))
		r.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, r)
		if w.Code != 400 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), serial) {
			t.Fatalf("malformed response %d", w.Code)
		}
	}
	for _, row := range []struct{ query, media string }{{"?file=foo", "application/json"}, {"", "application/pdf"}, {"", "multipart/form-data"}, {"", ""}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", VerificationPath+row.query, strings.NewReader("{"+key+"}"))
		r.Header.Set("Content-Type", row.media)
		router.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatal("unexpected transport accepted")
		}
	}
}
func TestVerifyReportGivesPageDigestsOnlyForTheVerifiedFile(t *testing.T) {
	serial := "0123456789abcdef0123456789abcdef"
	file := strings.Repeat("a", 64)
	a, b := strings.Repeat("b", 64), strings.Repeat("c", 64)
	pub := app.Publication{File: file, IssuedAt: time.Date(2026, 12, 12, 12, 30, 15, 100, time.FixedZone("BRT", -10800)), Pages: []domain.PageProof{{Text: a, Image: b}, {Text: b, Image: a}}}
	var lookupErr error
	router := chi.NewRouter()
	RegisterVerification(router, issuanceLookup(func(_ context.Context, hash string) (app.Publication, error) {
		if hash != domain.SerialHash(serial) {
			t.Fatal("not a ledger key")
		}
		return pub, lookupErr
	}))
	request := func(params string, want int) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		body := fmt.Sprintf(`{"serial":%q%s}`, serial, params)
		r := httptest.NewRequest(http.MethodPost, VerificationPath, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json; charset=UTF-8")
		router.ServeHTTP(w, r)
		var out map[string]any
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("ETag") != "" || strings.Contains(w.Body.String(), file) || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("unsafe response", w.Code)
		}
		if want != 200 && strings.Contains(w.Body.String(), serial) {
			t.Fatal("receipt disclosed")
		}
		return out
	}
	// Page digests given for a serial alone would confirm a guess of a value
	// that somebody covered on a printed page.
	receipt := func(out map[string]any, page float64, status string) bool {
		return out["serial"] == serial && out["page"] == page && out["pages"] == float64(2) && out["status"] == status && out["issued_at"] == "2026-12-12T15:30:15Z"
	}
	if out := request("", 200); len(out) != 5 || !receipt(out, 1, "REGISTERED") {
		t.Fatal("invalid receipt", out)
	}
	if out := request(`,"page":2,"sha256":"`+file+`"`, 200); len(out) != 7 || !receipt(out, 2, "VERIFIED") || out["text_sha256"] != b || out["image_sha256"] != a {
		t.Fatal("wrong page or verdict", out)
	}
	if out := request(`,"sha256":"`+a+`"`, 200); len(out) != 5 || !receipt(out, 1, "MISMATCH") {
		t.Fatal("matching a page does not authenticate a file", out)
	}
	request(`,"page":3`, 404)
	lookupErr = app.ErrNotFound
	request("", 404)
	lookupErr = errors.New(file)
	request("", 503)
	lookupErr = nil
	pub.Pages[0].Text = ""
	request("", 503)
}
