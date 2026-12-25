package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	communityread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/read"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
)

// The community reads are never stored by a client, so a condition that matches
// still gets the whole answer (docs/operations/capacity.md). Changing this is a
// privacy decision: a removed price could then stay on a device.
func TestCommunityReadsAnswerInFullToAConditionalRequest(t *testing.T) {
	router := chi.NewRouter()
	FeedHandler{
		Read: func(context.Context, application.FeedFilter) ([]communityread.FeedItem, string, error) {
			return nil, "", nil
		},
		Summary: func(context.Context, application.FeedFilter) ([]communityread.CitySummaryItem, error) {
			return nil, nil
		},
	}.RegisterRoutes(router)
	for _, path := range []string{
		"/v1/community/feed?state=MT&municipality_code=5107925&fuel_product=GASOLINE_REGULAR",
		"/v1/community/summary?state=MT&municipality_code=5107925",
	} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("If-None-Match", "*")
		answer := httptest.NewRecorder()
		router.ServeHTTP(answer, request)
		if answer.Code != http.StatusOK || answer.Body.Len() == 0 {
			t.Errorf("%s: status %d with %d bytes, want the whole answer", path, answer.Code, answer.Body.Len())
		}
		if got := answer.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control %q, want no-store", path, got)
		}
	}
}
