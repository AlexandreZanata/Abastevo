package main

import (
	"net/http"
	"path"
	"strings"
	"time"

	helpdeskhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/adapters/http"
	helpdeskdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
	exporthttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters/http"
	privacyhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpserver"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/publiccache"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

// publicCacheTTL is far below the origin's max-age, so a moderation decision
// or a new price reaches readers almost as fast as without the cache.
const publicCacheTTL = 15 * time.Second

// youngAnswer is the age that a reader who asks for a new representation still
// takes. Installed apps ask for one every time they open these screens.
const youngAnswer = 5 * time.Second

// boardLifetime keeps the community boards. Their handlers read nothing but
// the query, so the answer is the same for everybody; a change made outside
// this process, such as one by the worker, shows after this time at most.
const boardLifetime = 5 * time.Second

// unseenWrite names the frequent requests that change no shared answer: a
// counted page view, the challenge before a signed request, the renewal of a
// session, the reads of an account export and of a report receipt, which are
// POSTs, the operations that company phones send, which write only private
// company records, the private Fiscal integrations, and everything about help
// reports, which only their owner and support see.
func unseenWrite(path string) bool {
	return path == "/v1/diagnostics/crashes" || path == "/v1/usage/web" || path == "/v1/identity/challenges" || path == "/v1/accounts/sessions/refresh" ||
		path == privacyhttp.AccountExportStatusPath || path == privacyhttp.AccountExportDownloadPath ||
		path == exporthttp.VerificationPath || strings.HasPrefix(path, "/v1/helpdesk/") ||
		strings.HasPrefix(path, "/v1/orgs/") && strings.HasSuffix(path, "/sync/operations") || httpserver.IsFiscalMachinePath(path)
}

// sharedPublicRead selects the anonymous reads of the edge cache allowlist.
// A nearby or mission request holds the reader's position, so not even its URL
// may be kept in memory. Young answers are for screens whose data comes from imports
// or from a station owner; a price or a charging report that a person has just
// sent stays out. The community boards say no-store to every client and are
// kept only here.
func sharedPublicRead(path string) publiccache.Rule {
	switch {
	case path == "/v1/stations/nearby":
		return publiccache.Rule{}
	case path == "/v1/community/feed", path == "/v1/community/summary", path == "/v1/community/drivers/ranking", path == "/v1/forum/categories",
		path == "/v1/community/goal", path == "/v1/community/drivers/monthly":
		return publiccache.Rule{Lifetime: boardLifetime}
	case strings.HasPrefix(path, "/v1/quality/"):
		return publiccache.Rule{Shared: true, Young: youngAnswer}
	case strings.HasPrefix(path, "/v1/stations/"):
		_, part, _ := strings.Cut(strings.TrimPrefix(path, "/v1/stations/"), "/")
		if part == "" || part == "profile" {
			return publiccache.Rule{Shared: true, Young: youngAnswer}
		}
		if part == "guardian" { // turning the title off counts on the next read
			return publiccache.Rule{}
		}
		return publiccache.Rule{Shared: true}
	}
	return publiccache.Rule{Shared: path == "/v1/stations" || strings.HasPrefix(path, "/v1/charging/")}
}

// costlyPublicRead selects anonymous reads that scan, sort or measure many
// rows per call.
func costlyPublicRead(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	switch r.URL.Path {
	case "/v1/stations", "/v1/stations/nearby", "/v1/prices/ranking", "/v1/public/fuel-prices", "/v1/quality/enforcement/stations", "/v1/community/feed", "/v1/community/drivers/ranking",
		"/v1/community/drivers/monthly", "/v1/community/goal", "/v1/community/missions":
		return true
	}
	return false
}

// clientAllowances bounds one client address per kind of work, each with its
// own saving, so a busy route planner or forum never refuses the station
// screens. perSecond is the configured allowance of the costly station reads;
// zero turns every allowance off, which is the recovery when the client
// address cannot be trusted. now may be nil.
func clientAllowances(perSecond int, client func(*http.Request) (string, error), refused func(kind string), now func() time.Time) []func(http.Handler) http.Handler {
	if perSecond <= 0 {
		return nil
	}
	chain := []func(http.Handler) http.Handler{fiscalAllowance(client, refused, now)}
	for kind, limiter := range map[string]*readlimit.Limiter{
		"screens": readlimit.New(perSecond, client, costlyPublicRead, now),
		// A new pair of cities costs up to 60 ms of the only processor.
		"routes": readlimit.NewBurst(2, 20, client, routeCalculation, now),
		// Carriers put many people behind one address: generous on purpose.
		"boards":   readlimit.NewBurst(20, 200, client, sharedBoardRead, now),
		"accounts": readlimit.NewBurst(10, 100, client, unprovenAccountRequest, now),
		// A page view sends one and does not wait for the answer.
		"counts": readlimit.NewBurst(10, 100, client, websiteCount, now),
		// A person checks one page at a time; an office can share one address.
		"receipts": readlimit.NewBurst(5, 50, client, receiptLookup, now),
		// Five recordings of one message are a hundred parts.
		"transfers": readlimit.NewBurst(10, 200, client, helpdeskTransfer, now),
		// The integrations of several companies can share one address.
		"datasets": readlimit.NewBurst(10, 100, client, datasetRequest, now),
		// A map package is downloaded in parts.
		"maps": readlimit.NewBurst(10, 200, client, func(r *http.Request) bool { return readRoom(r) == roomMaps }, now),
	} {
		if refused != nil {
			limiter.Refused = func() { refused(kind) }
		}
		chain = append(chain, limiter.Middleware) // each request is of one kind, so the order is free
	}
	return chain
}

// Share one pre-lookup budget across all signed Fiscal operations and all
// claimed client and organization IDs. Use the dataset rate in an independent
// bucket so neither integration can spend the other's allowance.
func fiscalAllowance(client func(*http.Request) (string, error), refused func(string), now func() time.Time) func(http.Handler) http.Handler {
	subject := clientSubject(client)
	limit := readlimit.NewAllowance[string](100, time.Second/10, now)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || !httpserver.IsFiscalMachinePath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			id := subject(r)
			if id == "" {
				httpserver.WriteFiscalFailure(w, http.StatusServiceUnavailable)
				return
			}
			if wait := limit.Spend(id); wait > 0 {
				if refused != nil {
					refused("fiscal")
				}
				w.Header().Set("Retry-After", readlimit.RetryAfter(wait))
				httpserver.WriteFiscalFailure(w, http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func routeCalculation(r *http.Request) bool { return readRoom(r) == roomRoutes }

// sharedBoardRead selects the other anonymous reads that scan several rows and
// that no person needs many times per second.
func sharedBoardRead(r *http.Request) bool {
	return !costlyPublicRead(r) && (readRoom(r) == roomCommunity || r.Method == http.MethodGet && r.URL.Path == "/v1/map/assertions")
}

// unprovenAccountRequest selects the account writes that reach the database
// before the caller has proved anything.
func unprovenAccountRequest(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	switch r.URL.Path {
	case "/v1/accounts/recovery", "/v1/accounts/keys/login", "/v1/accounts/sessions/refresh", "/v1/accounts/providers/login", "/v1/accounts/email/codes",
		"/v1/helpdesk/web-sessions":
		return true
	}
	return false
}

// websiteCount selects the anonymous event of a page of the site.
func websiteCount(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/v1/usage/web"
}

// receiptLookup selects the public check of a report receipt.
func receiptLookup(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == exporthttp.VerificationPath
}

// datasetRequest selects the calls that the integrations of the companies make
// to the data interface.
func datasetRequest(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/data/orgs/")
}

// helpdeskTransfer selects the requests that carry or read the bytes of an
// attachment, which prove themselves only by their address.
func helpdeskTransfer(r *http.Request) bool {
	return r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/v1/helpdesk/files/") ||
		r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/helpdesk/content/")
}

// Anonymous reads share the request connections by room, so a slow or abused
// part of the product never takes the station screens with it.
const (
	roomStations  = "stations"
	roomNearby    = "nearby"
	roomCommunity = "community"
	roomRevendas  = "revendas"
	roomReference = "reference"
	roomRoutes    = "routes"
	roomPhotos    = "photos"
	roomMaps      = "maps"
)

// readRooms leaves two connections that no anonymous read can hold: signed,
// account and company requests have no room and are never refused here. A
// nearby search is answered from memory, but without that copy it costs the
// database ten times a station screen, so it never shares their room. A place
// is mostly spent waiting for the processor between two queries, not in the
// database: four places for the station screens refused readers while the
// database was half idle. Routes and the Revendas catalog use memory only, a
// driver photo waits for the storage and a map package for its reader. These
// four hold no connection, so they are not counted.
var readRooms = map[string]int{
	roomStations: 8, roomNearby: 2, roomCommunity: 3, roomReference: 3,
	roomRoutes: 2, roomPhotos: 16, roomRevendas: 3, roomMaps: 16,
}

// readRoomWait is how long a read queues before it is refused: longer than the
// pause after a release or while the host is short of processor time, shorter
// than a person or an installed app waits.
const readRoomWait = 3 * time.Second

// readRoom places an anonymous read. Answers held in memory, the
// conversation streams (they have their own limits) and every read that needs
// a proven identity stay outside.
func readRoom(r *http.Request) string {
	path := r.URL.Path
	if r.Method != http.MethodGet || isConversationStream(r) {
		return ""
	}
	switch path {
	case "/v1/stations":
		return roomStations
	case "/v1/stations/nearby":
		return roomNearby
	case "/v1/contributors", "/v1/contributors/stats":
		return roomCommunity
	case "/v1/revendas/catalog":
		return roomRevendas
	case "/v1/prices/ranking", "/v1/public/fuel-prices", "/v1/map/assertions", "/v1/pauta/catalog":
		return roomReference
	case "/v1/road-costs/trip", "/v1/road-costs/freight":
		return roomRoutes
	}
	switch {
	case strings.HasPrefix(path, "/v1/stations/"):
		return roomStations
	case strings.HasPrefix(path, "/v1/community/drivers/") && strings.HasSuffix(path, "/photo"):
		return roomPhotos
	case strings.HasPrefix(path, "/v1/community/"), strings.HasPrefix(path, "/v1/forum/"), strings.HasPrefix(path, "/v1/feedback/"),
		// Anybody may read this tally. A signature only adds the reader's own
		// vote, and it is checked too late to decide about the room.
		strings.HasPrefix(path, "/v1/observations/") && strings.HasSuffix(path, "/helpfulness"):
		return roomCommunity
	case strings.HasPrefix(path, "/v1/quality/"), strings.HasPrefix(path, "/v1/charging/"), strings.HasPrefix(path, "/v1/revendas/proposals/"):
		return roomReference
	case strings.HasPrefix(path, "/v1/map/packages/"), strings.HasPrefix(path, "/v1/map/regions/"):
		return roomMaps
	}
	return ""
}

// transferDeadline keeps the earlier 30 seconds for requests that carry a
// file: the sender's connection, not the database, spends that time.
func transferDeadline(cfg config.Config) func(*http.Request) time.Duration {
	return func(r *http.Request) time.Duration {
		path := r.URL.Path
		switch {
		case r.Method == http.MethodPut && strings.HasPrefix(path, "/v1/helpdesk/files/"):
			return helpdeskhttp.PartTimeout
		// An attachment is streamed for as long as its reader takes.
		case r.Method == http.MethodGet && (strings.HasPrefix(path, "/v1/helpdesk/content/") ||
			strings.HasPrefix(path, "/v1/admin/helpdesk/files/")):
			return helpdeskhttp.ContentDeadline(helpdeskdomain.MaxRecordingBytes)
		case exportContent(r):
			return exporthttp.ContentTimeout
		}
		if cfg.PrivateStorageRelay() && strings.HasPrefix(path, "/"+cfg.R2.Bucket+"/") ||
			r.Method == http.MethodPut && strings.HasPrefix(path, "/v1/uploads/") ||
			r.Method == http.MethodPost && (path == "/v1/community/drivers/me/photo" ||
				path == privacyhttp.AccountExportDownloadPath ||
				strings.HasPrefix(path, "/v1/profile/claims/") && strings.HasSuffix(path, "/proof") ||
				strings.HasPrefix(path, "/v1/orgs/") && strings.HasSuffix(path, "/content/upload")) {
			return 30 * time.Second
		}
		return 0
	}
}

// exportContent selects the download of a ready company export, whose whole
// file travels inside one JSON answer.
func exportContent(r *http.Request) bool {
	match, _ := path.Match("/v1/orgs/*/reports/exports/*/content", r.URL.Path)
	return match && r.Method == http.MethodPost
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
