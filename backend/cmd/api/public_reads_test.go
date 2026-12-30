package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSharedReadsNeverIncludePositionsOrStreams(t *testing.T) {
	for path, want := range map[string]bool{
		"/v1/stations": true, "/v1/stations/4a20a34c-f487-4d26-be84-73e8145175e5/prices": true, "/v1/charging/places": true,
		"/v1/quality/enforcement/stations": true, "/v1/stations/nearby": false, "/v1/forum/posts/x/stream": false,
		"/v1/organizations/x": false, "/v1/community/feed": false, "/v1/community/goal": false,
		"/v1/public/fuel-prices": false, "/v1/community/missions": false, "/v1/stations/4a20a34c-f487-4d26-be84-73e8145175e5/guardian": false, "/v1/data/stations": false, "/health/ready": false,
	} {
		if sharedPublicRead(path).Shared != want {
			t.Errorf("%s shared=%v", path, !want)
		}
	}
	for path, want := range map[string]bool{
		"/v1/community/feed": true, "/v1/community/summary": true, "/v1/community/drivers/ranking": true, "/v1/forum/categories": true,
		"/v1/community/goal": true, "/v1/community/drivers/monthly": true, "/v1/community/missions": false, "/v1/stations/x/guardian": false,
		"/v1/community/drivers/driver-x": false, "/v1/community/drivers/driver-x/photo": false, "/v1/forum/posts": false,
		"/v1/forum/posts/x": false, "/v1/forum/posts/x/comments": false, "/v1/feedback/comments": false, "/v1/contributors": false,
		"/v1/stations": false, "/v1/observations/x": false, "/v1/contributors/me/observations": false,
	} {
		if got := sharedPublicRead(path).Lifetime > 0; got != want {
			t.Errorf("%s is kept against its headers: %v", path, got)
		}
	}
	station := "/v1/stations/4a20a34c-f487-4d26-be84-73e8145175e5"
	for path, want := range map[string]bool{
		station: true, station + "/profile": true, "/v1/quality/summary": true, "/v1/quality/actions/x": true,
		"/v1/stations": false, "/v1/stations/nearby": false, station + "/prices": false, station + "/official-prices": false,
		station + "/announced-prices": false, station + "/promotions": false, station + "/guardian": false, "/v1/stations/by-cnpj/1": false,
		"/v1/charging/observations/history": false, "/v1/charging/places/x": false,
	} {
		if got := sharedPublicRead(path).Young > 0; got != want {
			t.Errorf("%s answers a refreshing reader from memory: %v", path, got)
		}
	}
}

func TestOnlyWritesWithoutAReaderKeepTheSharedAnswers(t *testing.T) {
	for path, want := range map[string]bool{
		"/v1/diagnostics/crashes": true, "/v1/diagnostics/crashes/": false,
		"/v1/usage/web": true, "/v1/identity/challenges": true, "/v1/accounts/sessions/refresh": true,
		"/v1/observations": false, "/v1/forum/posts": false, "/v1/accounts": false, "/v1/accounts/deletion": false,
		"/v1/community/drivers/me/photo": false, "/v1/admin/forum/posts": false, "/v1/usage/web/": false,
		"/v1/accounts/exports/status": true, "/v1/accounts/exports/download": true, "/v1/accounts/exports/other": false,
	} {
		if got := unseenWrite(path); got != want {
			t.Errorf("%s: unseen=%v", path, got)
		}
	}
}

func TestReadSelectors(t *testing.T) {
	get := func(path string) *http.Request { return httptest.NewRequest(http.MethodGet, path, nil) }
	if !costlyPublicRead(get("/v1/stations/nearby?lat=1&lon=1")) || costlyPublicRead(get("/health/ready")) ||
		costlyPublicRead(httptest.NewRequest(http.MethodPost, "/v1/stations", nil)) {
		t.Fatal("costly read selection")
	}
	if !isConversationStream(get("/v1/forum/posts/x/stream")) || isConversationStream(get("/v1/forum/posts/x")) {
		t.Fatal("stream selection")
	}
	subject := clientSubject(func(r *http.Request) (string, error) {
		if r.Host == "bad" {
			return "", errors.New("unresolved")
		}
		return "2001:db8::1", nil
	})
	r := get("/")
	if got := subject(r); got != "2001:db8::/64" {
		t.Fatalf("subject %q", got)
	}
	if r.Host = "bad"; subject(r) != "" {
		t.Fatal("an unresolved client got a subject")
	}
}
