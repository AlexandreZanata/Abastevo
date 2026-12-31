package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/go-chi/chi/v5"
)

// BR-RPT-017: what somebody without an account learns about a printed report.
func TestLeanContractReportCheck(t *testing.T) {
	type in struct {
		Found, Shaped bool
		File          int
		Pages         [][2]int
		Page, Digest  *int
	}
	type out struct {
		Code   int     `json:"code"`
		Page   int     `json:"page"`
		Pages  int     `json:"pages"`
		Status string  `json:"status"`
		Proof  *[2]int `json:"proof"`
	}
	// A number stands for a digest, and 0 for a text that is none.
	digest := func(n int) string {
		if n == 0 {
			return "x"
		}
		return fmt.Sprintf("%064x", n)
	}
	issued := time.Date(2026, 12, 12, 12, 30, 15, 0, time.UTC)
	serial := strings.Repeat("0123456789abcdef", 2)
	leancontract.Replay(t, "rest/report-check", func(c in) out {
		publication := app.Publication{File: digest(c.File), IssuedAt: issued}
		for _, page := range c.Pages {
			publication.Pages = append(publication.Pages, domain.PageProof{Text: digest(page[0]), Image: digest(page[1])})
		}
		router := chi.NewRouter()
		RegisterVerification(router, issuanceLookup(func(_ context.Context, hash string) (app.Publication, error) {
			if !c.Found || hash != domain.SerialHash(serial) {
				return app.Publication{}, app.ErrNotFound
			}
			return publication, nil
		}))
		request := map[string]any{"serial": serial}
		if !c.Shaped {
			request["serial"] = serial[1:]
		}
		if c.Page != nil {
			request["page"] = *c.Page
		}
		if c.Digest != nil {
			request["sha256"] = digest(*c.Digest)
		}
		body, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", VerificationPath, strings.NewReader(string(body)))
		r.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, r)
		answer := out{Code: w.Code}
		if c.File != 0 && strings.Contains(w.Body.String(), digest(c.File)) {
			t.Fatal("the answer discloses the digest of the file")
		}
		if w.Code != 200 {
			return answer
		}
		var receipt struct {
			Serial string  `json:"serial"`
			Issued string  `json:"issued_at"`
			Page   int     `json:"page"`
			Pages  int     `json:"pages"`
			Status string  `json:"status"`
			Text   *string `json:"text_sha256"`
			Image  *string `json:"image_sha256"`
		}
		decoder := json.NewDecoder(w.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&receipt) != nil || receipt.Serial != serial || receipt.Issued != "2026-12-12T12:30:15Z" || (receipt.Text == nil) != (receipt.Image == nil) {
			t.Fatalf("unexpected receipt: %+v", receipt)
		}
		answer.Page, answer.Pages, answer.Status = receipt.Page, receipt.Pages, receipt.Status
		if receipt.Text != nil {
			answer.Proof = new([2]int)
			for i, text := range []string{*receipt.Text, *receipt.Image} {
				if _, err := fmt.Sscanf(text, "%x", &answer.Proof[i]); err != nil {
					t.Fatal(err)
				}
			}
		}
		return answer
	})
}
