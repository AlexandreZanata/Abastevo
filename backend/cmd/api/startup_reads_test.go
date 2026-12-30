package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/publiccache"
)

func TestWarmReadsFillOnlyFixedAnonymousBoards(t *testing.T) {
	c := publiccache.New(1<<20, publicCacheTTL, sharedPublicRead, nil)
	var warm startupReads
	router := chi.NewRouter()
	traffic, loads := 0, 0
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { traffic++; next.ServeHTTP(w, r) })
	})
	router.Use(warm.capture, c.Middleware)
	router.Get("/*", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/community/drivers/ranking", "/v1/community/drivers/monthly", "/v1/forum/categories":
		default:
			t.Fatal("disallowed warming", r.URL.Path)
		}
		if r.URL.RawQuery != "" || len(r.Header) != 0 {
			t.Fatal("unexpected query or credentials")
		}
		loads++
		httpapi.WriteJSON(w, r, 200, "no-store", []byte(`{"items":[]}`))
	})
	if warm.ready(t.Context()) == nil {
		t.Fatal("ready before warming")
	}
	warm.run(t.Context(), nil)
	if traffic != 0 || loads != 3 || warm.ready(t.Context()) != nil {
		t.Fatalf("attributed %d of %d warmups", traffic, loads)
	}
	for _, path := range startupPaths {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	if loads != 3 || traffic != 3 {
		t.Fatal(loads, traffic)
	}
}

func TestWarmReadsRespectNearbyAndShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	var warm startupReads
	warm.capture(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("raced station load") }))
	warm.run(ctx, func() error { return errors.New("no nearby snapshot yet") })
	if warm.ready(t.Context()) != nil {
		t.Fatal("startup held indefinitely")
	}
}

func TestWarmReadsReleaseReadinessAtDeadlineEvenWithAStuckBoard(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	var warm startupReads
	hold := make(chan struct{})
	defer close(hold)
	warm.capture(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-hold }))
	go warm.run(ctx, nil)
	<-ctx.Done()
	for i := 0; i < 100 && warm.ready(t.Context()) != nil; i++ {
		time.Sleep(time.Millisecond * 5)
	}
	if warm.ready(t.Context()) != nil {
		t.Fatal("stuck board held readiness")
	}
}
