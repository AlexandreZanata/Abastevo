package main

import (
	"net/http"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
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

// Anonymous reads share the ten request connections by room, so a slow or
// abused part of the product never takes the station screens with it.
const (
	roomStations  = "stations"
	roomCommunity = "community"
	roomReference = "reference"
	roomRoutes    = "routes"
	roomPhotos    = "photos"
)

// readRooms leaves two connections that no anonymous read can hold: signed,
// account and company requests have no room and are never refused here. Routes
// are calculated in memory, and a driver photo waits for the storage with no
// connection in hand, so these two are not counted.
var readRooms = map[string]int{roomStations: 4, roomCommunity: 2, roomReference: 2, roomRoutes: 2, roomPhotos: 16}

// readRoomWait is how long a read queues before it is refused: longer than an
// ordinary burst, shorter than a person or an installed app waits.
const readRoomWait = time.Second

// readRoom places an anonymous read. Answers held in memory, the
// conversation streams (they have their own limits) and every request that
// proves an identity stay outside.
func readRoom(r *http.Request) string {
	path := r.URL.Path
	if r.Method != http.MethodGet || isConversationStream(r) {
		return ""
	}
	switch path {
	case "/v1/stations":
		return roomStations
	case "/v1/contributors", "/v1/contributors/stats":
		return roomCommunity
	case "/v1/prices/ranking", "/v1/map/assertions", "/v1/pauta/catalog", "/v1/revendas/catalog":
		return roomReference
	case "/v1/road-costs/trip", "/v1/road-costs/freight":
		return roomRoutes
	}
	switch {
	case strings.HasPrefix(path, "/v1/stations/"):
		return roomStations
	case strings.HasPrefix(path, "/v1/community/drivers/") && strings.HasSuffix(path, "/photo"):
		return roomPhotos
	case strings.HasPrefix(path, "/v1/community/"), strings.HasPrefix(path, "/v1/forum/"), strings.HasPrefix(path, "/v1/feedback/"):
		return roomCommunity
	case strings.HasPrefix(path, "/v1/quality/"), strings.HasPrefix(path, "/v1/charging/"):
		return roomReference
	}
	return ""
}

// transferDeadline keeps the earlier 30 seconds for requests that carry a
// file: the sender's connection, not the database, spends that time.
func transferDeadline(cfg config.Config) func(*http.Request) time.Duration {
	return func(r *http.Request) time.Duration {
		path := r.URL.Path
		if cfg.PrivateStorageRelay() && strings.HasPrefix(path, "/"+cfg.R2.Bucket+"/") ||
			r.Method == http.MethodPut && strings.HasPrefix(path, "/v1/uploads/") ||
			r.Method == http.MethodPost && (path == "/v1/community/drivers/me/photo" ||
				strings.HasPrefix(path, "/v1/profile/claims/") && strings.HasSuffix(path, "/proof") ||
				strings.HasPrefix(path, "/v1/orgs/") && strings.HasSuffix(path, "/content/upload")) {
			return 30 * time.Second
		}
		return 0
	}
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
