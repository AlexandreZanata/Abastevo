package main

import (
	"net/http"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

// publicCacheTTL is far below the origin's max-age, so a moderation decision
// or a new price reaches readers almost as fast as without the cache.
const publicCacheTTL = 15 * time.Second

// sharedPublicRead selects the anonymous reads of the edge cache allowlist.
// A nearby request holds the reader's position, so not even its URL may be
// kept in memory.
func sharedPublicRead(path string) bool {
	if path == "/v1/stations/nearby" {
		return false
	}
	return path == "/v1/stations" || strings.HasPrefix(path, "/v1/stations/") ||
		strings.HasPrefix(path, "/v1/quality/") || strings.HasPrefix(path, "/v1/charging/")
}

// costlyPublicRead selects anonymous reads that scan, sort or measure many
// rows per call.
func costlyPublicRead(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	switch r.URL.Path {
	case "/v1/stations", "/v1/stations/nearby", "/v1/prices/ranking", "/v1/quality/enforcement/stations", "/v1/community/feed", "/v1/community/drivers/ranking":
		return true
	}
	return false
}

// clientSubject groups a client the way the read limiter does.
func clientSubject(clientIP func(*http.Request) (string, error)) func(*http.Request) string {
	return func(r *http.Request) string {
		address, err := clientIP(r)
		if err != nil {
			return ""
		}
		subject, ok := readlimit.Subject(address)
		if !ok {
			return ""
		}
		return subject.String()
	}
}

func isConversationStream(r *http.Request) bool {
	return r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/forum/posts/") && strings.HasSuffix(r.URL.Path, "/stream")
}
