// Command api is the public HTTP process role.
//
// Routes land in later tasks (health in P01-T06, domain reads in P02+);
// this task wires the bounded server lifecycle with signal-aware drain.
// No business code lives here.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/cmd/internal/claimdocuments"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	dbdirectory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	dbstationprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	accountapple "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters/apple"
	accounthttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters/http"
	accountkeyprover "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters/keyprover"
	accountoidc "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters/oidc"
	accountapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	adminadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	agreeadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/agreement/adapters"
	agreeweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/agreement/adapters/http"
	agreeapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/agreement/application"
	alertsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters"
	alertshttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters/http"
	charginghttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/adapters/http"
	chargingprepared "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/adapters/prepared"
	chargingread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/adapters/read"
	cloudadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/cloudsync/adapters"
	cloudhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/cloudsync/adapters/http"
	clouddomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/cloudsync/domain"
	communityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters"
	communityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/http"
	communityread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/read"
	communityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	communitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
	contributoradapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/adapters"
	contributorhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/adapters/http"
	contributorapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/application"
	contributordomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/domain"
	directoryadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	directorycorrection "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/correction"
	directoryhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/http"
	directoryintake "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/intake"
	directoryread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/read"
	directoryapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
	directorydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/domain"
	driveradapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driver/adapters"
	driverhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driver/adapters/http"
	driverapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driver/application"
	entitlementadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/adapters"
	evidenceadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
	evidencehttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/http"
	evidencestorage "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	evidenceapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	evidencedomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
	feedbackadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/adapters"
	feedbackhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/adapters/http"
	feedbackapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/application"
	feedbackdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/domain"
	fiscalbilling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/billing"
	forumadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/adapters"
	forumhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/adapters/http"
	forumstream "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/adapters/stream"
	forumapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/application"
	forumdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	identityauth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/auth"
	identityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/http"
	identitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	ledgeradapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/ledger/adapters"
	ledgerhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/ledger/adapters/http"
	mapdata "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/mapdata"
	mapdist "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/mapdist"
	markethttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/market/adapters/http"
	market "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/market/application"
	metricsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/metrics/adapters"
	metricshttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/metrics/adapters/http"
	metricsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/metrics/application"
	moderationadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/adapters"
	moderationapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/application"
	moderationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	notificationsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/notifications/adapters"
	officialhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/http"
	officialread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	orgaudit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	orgexportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	pautaadmin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/adapters/http"
	privacyadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters"
	privacyhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters/http"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	qualityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters"
	qualityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters/http"
	qualitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/domain"
	staffadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/staff/adapters"
	staffhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/staff/adapters/http"
	staffapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/staff/application"
	profileadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/adapters"
	profileapplication "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
	subscriptionadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters"
	subscriptionhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters/http"
	subscriptiondomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	usageadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/adapters"
	usagehttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/adapters/http"
	usageapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/backoffice"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/clientbudget"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/health"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpserver"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	legal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/legalterms"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/loadshed"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/moderationsuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/modulehealth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/publiccache"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/metrics"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// unixClock adapts wall time to the account domain Clock port.
type unixClock struct{}

func (unixClock) NowUnix() int64 { return time.Now().Unix() }

// trainingTerms serves the published terms pair for the current optional OCR evaluation.
type trainingTerms struct {
	digest string
}

func (t trainingTerms) CurrentVersion() string { return legal.Version }
func (t trainingTerms) CurrentDigest() string  { return t.digest }

// newUUID mints v4 identifiers for server-owned facts.
func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	hexed := hex.EncodeToString(b[:])
	return hexed[0:8] + "-" + hexed[8:12] + "-" + hexed[12:16] + "-" +
		hexed[16:20] + "-" + hexed[20:32], nil
}

// registerChargingSurfaces mounts the existing charging command, history
// and ranking handlers. Kept as one composition function so route wiring
// has a direct regression test without opening a database.
func registerChargingSurfaces(r chi.Router, store chargingprepared.ObservationStore, sessions func(context.Context, string, string) (string, error), enabled func() bool, pool *pgxpool.Pool) {
	charginghttp.CommandsHandler{Store: store, Sessions: sessions}.RegisterRoutes(r)
	charginghttp.HistoryHandler{Pool: pool, Enabled: enabled}.RegisterHistoryRoutes(r)
	charginghttp.RankHandler{Enabled: enabled}.RegisterRankRoutes(r)
}

type metricsLedgerReader struct{ store *ledgeradapters.Store }

func (m metricsLedgerReader) ListRecords(ctx context.Context, accountID, dataset, vehicleID, from, to string, limit int) ([]metricsapp.LedgerRecord, error) {
	if dataset != "refuel" {
		return nil, errors.New("metrics: invalid input")
	}
	rows, err := m.store.ConsumptionRows(ctx, accountID, vehicleID, from, to, limit)
	if err != nil {
		return nil, err
	}
	out := make([]metricsapp.LedgerRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, metricsapp.LedgerRecord{Dataset: dataset, ID: row.ID, VehicleID: row.VehicleID, Payload: row.Payload, SegmentNo: row.SegmentNo, HasGap: row.HasGap})
	}
	return out, nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "anpfuel api:", err)
		os.Exit(1)
	}
}

// The reviewed edition is embedded and cannot change during this process.
var loadFleet = sync.OnceValues(market.OpenEmbedded)

func run() error { return runWithRouterCheck(nil) }

// The optional check observes the fully composed production router before any
// listener opens. Tests use this seam to detect private entry/contract drift.
func runWithRouterCheck(check func(chi.Router) error) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger, err := telemetry.New(os.Stdout, cfg.LogLevel, telemetry.RoleAPI)
	if err != nil {
		return err
	}
	for _, reused := range cfg.ReusedSecrets() {
		logger.Warn(context.Background(), "config.secret-reused", "a secret serves two purposes", slog.String("issue", reused))
	}
	router := httpserver.NewRouter(logger)
	// Private service metrics (P08-T05): bounded request counters by
	// method, route template and status class. The exposition stays on
	// the loopback-only metrics listener wired below, never on the
	// public router.
	metricsReg := metrics.NewRegistry()
	httpRequests, err := metricsReg.Counter("http_requests_total", "Requests by method, route template and status class.", "method", "route", "class")
	if err != nil {
		return err
	}
	httpSeconds, err := metricsReg.Counter("http_request_seconds_total", "Request seconds by method, route template and status class.", "method", "route", "class")
	if err != nil {
		return err
	}
	// Usage funnel (B-BR-USAGE-01): the same template and status feed one
	// daily counter per fixed step; its store is set once the pool exists.
	usageRecorder := &usageapp.Recorder{Now: time.Now, OnError: func(error) {
		logger.Warn(context.Background(), "usage.flush_failed", "usage counts kept for the next write")
	}}
	// SEC02-B: bill the proxy-observed forwarding address only from
	// explicitly trusted immediate proxies (ANPFUEL_TRUSTED_PROXIES);
	// validated at startup, empty trusts nothing (peer-only billing).
	trustedProxies, err := identityhttp.ParseTrustedProxies(cfg.TrustedProxies)
	if err != nil {
		return err
	}
	regions, err := usageadapters.LoadRegions("/var/run/abastevo-regions/uf.gz")
	if err != nil {
		logger.Warn(context.Background(), "usage.regions_invalid", "regional attribution unavailable")
	}
	clientIP := identityhttp.Resolver{TrustedProxies: trustedProxies}.ClientIP
	traffic := usagehttp.Traffic{Recorder: usageRecorder, Region: func(r *http.Request) string {
		ip, err := clientIP(r)
		if err != nil {
			return "unknown"
		}
		return regions.Lookup(ip)
	}}
	if err := traffic.ObserveOriginRefusals(metricsReg); err != nil {
		return err
	}
	router.Use(traffic.Measure)
	router.Use(metrics.Observe(metricsReg, httpRequests, httpSeconds, usageRecorder.Observe))
	moduleAnswers := modulehealth.NewSampler(modulehealth.Contracts())
	moduleAnswers.Patient = func(r *http.Request) bool { return isConversationStream(r) || transferDeadline(cfg)(r) > 0 }
	router.Use(moduleAnswers.Middleware)
	organizationTelemetry, err := orgapi.Observe(metricsReg)
	if err != nil {
		return err
	}
	router.Use(organizationTelemetry)
	cacheReads, err := metricsReg.Counter("public_cache_reads_total", "Cacheable reads by outcome.", "outcome")
	if err != nil {
		return err
	}
	refusals, err := metricsReg.Counter("http_refused_total", "Requests refused before any work, by cause and kind.", "cause", "kind")
	if err != nil {
		return err
	}
	readPressure := platformjobs.NewReadPressure()
	refused := func(cause string) func(string) {
		return func(kind string) {
			if cause == "busy" {
				readPressure.Busy()
			}
			_ = refusals.Inc(metricsReg, map[string]string{"cause": cause, "kind": kind})
		}
	}
	sharedReads := publiccache.New(cfg.PublicCacheMegabytes<<20, publicCacheTTL, sharedPublicRead, nil)
	sharedReads.Unseen = unseenWrite
	sharedReads.Observe = func(outcome string) { _ = cacheReads.Inc(metricsReg, map[string]string{"outcome": outcome}) }
	// The cache answers first: only reads that reach storage spend the
	// client's allowance and take a place in their room.
	startup := startupReads{failed: func() {
		logger.Error(context.Background(), "api.boards-unavailable", "startup board preparation stopped")
	}}
	router.Use(httpserver.AnswerExpired, startup.capture, sharedReads.Middleware)
	// The defence sees what the cache did not answer, the refusals of the next
	// limits included (B-BR-DEF, ADR-036).
	defense := newActiveDefense(cfg.Defense, logger, clientIP, regions.Lookup)
	if err := defense.measure(metricsReg); err != nil {
		return err
	}
	router.Use(defense.middleware)
	router.Use(clientAllowances(cfg.PublicReadsPerSecond, clientIP, refused("client"), nil)...)
	// Keep the private machine budget active in isolated testing, including
	// deployments with anonymous read budgets switched off.
	if cfg.PublicReadsPerSecond <= 0 && cfg.Fiscal.Mode == "test" {
		router.Use(fiscalAllowance(clientIP, refused("client"), nil))
	}
	router.Use(loadshed.New(readRooms, readRoomWait, readRoom, refused("busy")).Middleware)
	// Innermost, so that it names the slow routes and not those that queued
	// behind them.
	router.Use(httpserver.WarnSlow(logger, time.Second, func(r *http.Request) bool {
		return isConversationStream(r) || transferDeadline(cfg)(r) > 0
	}))
	// Lazy pool: the process boots (live, not ready) while PostgreSQL is
	// down. Closed after the server drains, at shutdown.
	pool, err := database.Open(context.Background(), cfg.DatabaseURL, database.RequestOptions())
	if err != nil {
		return err
	}
	defer pool.Close()
	// A full request pool is a slow page, not a lost database: health keeps
	// its own connections, so readiness never waits behind readers.
	probes, err := database.Open(context.Background(), cfg.DatabaseURL, database.ProbeOptions())
	if err != nil {
		return err
	}
	defer probes.Close()
	// The embedded chain is hashed once here; readiness then only reads the
	// ledger, and the handler shares one verdict per health.DefaultCacheTTL.
	schemaChecker, err := migrate.NewChecker(dbmigrations.Files)
	if err != nil {
		return err
	}
	checks := databaseChecks(probes.Ping, func(ctx context.Context) (migrate.Database, error) {
		return schemaChecker.Inspect(ctx, probes.Underlying())
	})
	var restoreGate trackingRestore
	if cfg.EnterpriseEnabled {
		checks = append(checks, health.Check{Name: "tracking-restore", Fn: restoreGate.ready})
	}
	var nearby *directoryread.NearbyIndex
	if cfg.NearbyIndexEnabled {
		nearby = directoryread.NewNearbyIndex(pool.Underlying())
		indexCtx, stopIndex := context.WithCancel(context.Background())
		defer stopIndex()
		go nearby.Run(indexCtx, func(err error) {
			logger.Warn(context.Background(), "directory.nearby-index", "nearby index not refreshed", slog.String("error", err.Error()))
		})
		checks = append(checks, health.Check{Name: "nearby-index", Fn: func(context.Context) error { return nearby.Ready() }})
	}
	if cfg.PublicCacheMegabytes > 0 {
		checks = append(checks, health.Check{Name: "public-boards", Fn: startup.ready})
	}
	healthHandler, err := health.New(logger, 0, checks...)
	if err != nil {
		return err
	}
	router.Get("/health/live", healthHandler.Live)
	router.Get("/health/ready", healthHandler.Ready)
	// Scrape-time collectors (P08-T05): cheap readers evaluated per
	// scrape; failures report NaN (unknown), never stale values.
	rawPool := pool.Underlying()
	usageStore := usageadapters.Store{Pool: rawPool}
	usageRecorder.Store = usageStore
	primaryPool := rawPool // of both servers
	if cfg.UsageDatabaseURL != "" {
		// The own database may be a standby, which cannot store the counts.
		counters, err := database.Open(context.Background(), cfg.UsageDatabaseURL, database.CounterOptions())
		if err != nil {
			return err
		}
		defer counters.Close()
		primaryPool = counters.Underlying()
		usageRecorder.Store = usageadapters.Store{Pool: primaryPool}
	}
	router.Post("/v1/usage/web", traffic.Web)
	jobQueue := platformjobs.NewQueue(rawPool)
	scrapeCtx := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.Background(), 2*time.Second)
	}
	if _, err := metricsReg.GaugeFunc("db_up", "Database reachability: 1 up, 0 down.", func() float64 {
		ctx, cancel := scrapeCtx()
		defer cancel()
		if err := probes.Ping(ctx); err != nil {
			return 0
		}
		return 1
	}); err != nil {
		return err
	}
	replication := func() (recovery, age float64) {
		ctx, cancel := scrapeCtx()
		defer cancel()
		return replicationMetrics(migrate.ReadDatabase(ctx, probes.Underlying()))
	}
	if _, err := metricsReg.GaugeFunc("database_in_recovery", "Database role: 1 standby, 0 primary.", func() float64 {
		recovery, _ := replication()
		return recovery
	}); err != nil {
		return err
	}
	if _, err := metricsReg.GaugeFunc("replica_replay_age_seconds", "Age of the last transaction a standby applied; 0 on a primary.", func() float64 {
		_, age := replication()
		return age
	}); err != nil {
		return err
	}
	if _, err := metricsReg.GaugeFunc("db_pool_acquired", "Acquired pool connections.", func() float64 {
		return float64(rawPool.Stat().AcquiredConns())
	}); err != nil {
		return err
	}
	if _, err := metricsReg.GaugeFunc("db_pool_idle", "Idle pool connections.", func() float64 {
		return float64(rawPool.Stat().IdleConns())
	}); err != nil {
		return err
	}
	if _, err := metricsReg.GaugeFunc("db_pool_max", "Most connections the request pool opens.", func() float64 {
		return float64(rawPool.Stat().MaxConns())
	}); err != nil {
		return err
	}
	for name, total := range map[string]struct {
		help string
		read func(*pgxpool.Stat) float64
	}{
		"db_pool_waits_total":          {"Requests that found no idle connection.", func(s *pgxpool.Stat) float64 { return float64(s.EmptyAcquireCount()) }},
		"db_pool_wait_seconds_total":   {"Seconds those requests waited for one.", func(s *pgxpool.Stat) float64 { return s.EmptyAcquireWaitTime().Seconds() }},
		"db_pool_canceled_waits_total": {"Requests that gave up waiting for a connection.", func(s *pgxpool.Stat) float64 { return float64(s.CanceledAcquireCount()) }},
	} {
		if _, err := metricsReg.CounterFunc(name, total.help, func() float64 { return total.read(rawPool.Stat()) }); err != nil {
			return err
		}
	}
	if _, err := metricsReg.GaugeFunc("jobs_queued", "Queued jobs awaiting claim.", func() float64 {
		ctx, cancel := scrapeCtx()
		defer cancel()
		queued, _, _, err := jobQueue.Backlog(ctx)
		if err != nil {
			return math.NaN()
		}
		return float64(queued)
	}); err != nil {
		return err
	}
	if _, err := metricsReg.GaugeFunc("jobs_dead", "Dead-lettered jobs needing audited replay.", func() float64 {
		ctx, cancel := scrapeCtx()
		defer cancel()
		_, dead, _, err := jobQueue.Backlog(ctx)
		if err != nil {
			return math.NaN()
		}
		return float64(dead)
	}); err != nil {
		return err
	}
	if _, err := metricsReg.GaugeFunc("jobs_oldest_queued_seconds", "Age of the oldest queued job.", func() float64 {
		ctx, cancel := scrapeCtx()
		defer cancel()
		_, _, oldest, err := jobQueue.Backlog(ctx)
		if err != nil || oldest.IsZero() {
			return math.NaN()
		}
		return time.Since(oldest).Seconds()
	}); err != nil {
		return err
	}
	// Anonymous catalog reads (P02-T08). Only this composition root wires
	// modules together: the official handler gets station existence as a
	// closure so modules never cross-read.
	stations := directoryread.NewReader(pool.Underlying())
	prices := officialread.NewReader(pool.Underlying()).CacheRankingCoverage(
		cfg.PriceRankingCacheEntries, time.Duration(cfg.PriceRankingCacheTTLSeconds)*time.Second)
	communityPrices := communityread.NewReader(pool.Underlying())
	communityhttp.FeedHandler{Read: communityPrices.Feed, Summary: communityPrices.CitySummary, Secrets: cfg.CursorSecret}.RegisterRoutes(router)
	monthlyVisits := newMonthlyVisits(pool.Underlying())
	registerCommunityMissions(router, pool.Underlying(), cfg.CursorSecret, cfg.CoinsEnabled, monthlyVisits)
	directory := directoryhttp.Handler{Stations: stations, Secrets: cfg.CursorSecret}
	if nearby != nil {
		directory.Pages = nearby
	}
	directory.RegisterRoutes(router)
	mapdata.Handler{Store: mapdata.NewStore(rawPool), Secrets: cfg.CursorSecret}.RegisterRoutes(router)
	if cfg.MapDistributionDir != "" {
		keys, err := mapdist.ParsePublicKeys(cfg.MapDistributionKeys)
		if err != nil {
			return fmt.Errorf("map distribution keys: %w", err)
		}
		dist, err := mapdist.Load(cfg.MapDistributionDir, keys)
		if err != nil {
			return fmt.Errorf("map distribution: %w", err)
		}
		mapdist.Handler{Dist: dist}.RegisterRoutes(router)
	}
	// Public station profiles (P30-T02). Same composition rule: the
	// profile handler gets the canonical reader as a closure so
	// modules never cross-read. Anonymous; no badge without a grant.
	accountStore := accountadapters.NewPGStoreWithCodeLimit(pool.Underlying(), cfg.MailMaxCodesPerHour)
	accountStore.MaxAccountsPerHour = cfg.MaxAccountsPerHour
	if accountStore.OnBudgetRefused, err = accountBudgetSignal(metricsReg, logger); err != nil {
		return err
	}
	// PAY-20: verified payment runtime. Provider clients exist only for
	// maintenance-ready channels; sales stay off and operator proofs stay
	// unimplemented, so dependent commands fail closed. Owner proofs are
	// attached below once the account service exists. Account deletion
	// keeps recording its durable billing-exit intent before mutation.
	payments := composePayments(cfg.Payments, pool.Underlying(), time.Now, nil)
	registerPaymentRoutes(router, payments)
	logger.Info(context.Background(), "api.payments",
		"stripe_maintenance_ready", payments.Preflight.Stripe.MaintenanceReady,
		"pix_manual_maintenance_ready", payments.Preflight.PixManual.MaintenanceReady,
		"pix_automatic_maintenance_ready", payments.Preflight.PixAutomatic.MaintenanceReady,
		"stripe_new_sales_ready", payments.Preflight.Stripe.NewSalesReady,
		"pix_manual_new_sales_ready", payments.Preflight.PixManual.NewSalesReady,
		"pix_automatic_new_sales_ready", payments.Preflight.PixAutomatic.NewSalesReady)
	billingExit := payments.Billing
	profileadapters.Handler{
		Store: profileadapters.Store{Q: dbstationprofile.New(pool.Underlying())},
		Representation: func(ctx context.Context, stationID, cnpj string) (bool, error) {
			// A company change in the official registry ends the badge at once.
			if station, err := stations.Detail(ctx, stationID); err != nil {
				return false, err
			} else if station.CNPJNormalized != nil && *station.CNPJNormalized != cnpj {
				return false, nil
			}
			return (profileadapters.ReviewDecisions{Pool: pool.Underlying()}).HasRepresentation(ctx, stationID, cnpj, stations.Open, func(ctx context.Context, accountID string) (bool, error) {
				account, found, err := accountStore.GetAccount(ctx, accountID)
				if err != nil || !found {
					return false, err
				}
				return account.Active(), nil
			})
		},
		Read: func(ctx context.Context, stationID string) (string, string, *float64, *float64, error) {
			station, err := stations.Detail(ctx, stationID)
			if err != nil {
				return "", "", nil, nil, err
			}
			var lat, lon *float64
			if station.Coordinates != nil {
				lat, lon = &station.Coordinates.Lat, &station.Coordinates.Lon
			}
			return station.DisplayName, station.LocationQuality, lat, lon, nil
		},
	}.RegisterRoutes(router)
	rankingCache := officialhttp.NewRankingCache(
		cfg.PriceRankingCacheEntries, 10_000,
		time.Duration(cfg.PriceRankingCacheTTLSeconds)*time.Second, time.Now,
	)
	ranking := officialhttp.RankingHandler{
		Read: prices, Enabled: cfg.PriceRankingEnabled,
		Secrets: cfg.CursorSecret, Cache: rankingCache,
	}
	ranking.RegisterRoutes(router)
	officialhttp.NewFuelAnswerHandler(ranking, answerCity).RegisterRoutes(router)
	officialhttp.Handler{
		Prices:  prices,
		Secrets: cfg.CursorSecret,
		StationsExist: func(ctx context.Context, id string) (bool, error) {
			_, err := stations.Detail(ctx, id)
			if err == nil {
				return true, nil
			}
			if errors.Is(err, directoryapp.ErrUnknownStation) {
				return false, nil
			}
			return false, err
		},
		// Projected community section (P06-T05): one indexed row per
		// exact key, mapped onto the public shape without contributor
		// identities. Missing keys stay null, never an ANP fill-in.
		CommunityGroups: func(ctx context.Context, stationID, fuel string) ([]officialhttp.CommunityGroup, error) {
			rows, err := communityPrices.StationPrices(ctx, stationID, fuel)
			if err != nil {
				return nil, err
			}
			out := make([]officialhttp.CommunityGroup, 0, len(rows))
			for _, row := range rows {
				view := row.View
				out = append(out, officialhttp.CommunityGroup{Product: row.Product, Unit: row.Unit, Price: officialhttp.CommunityPrice{
					Availability: view.Availability, Confidence: view.Confidence, Freshness: view.Freshness, AmountMilli: view.AmountMilliBrl, HasAmount: view.HasAmount,
					Supporters: view.Supporters, Confirmations: view.Confirmations, RepresentativeID: view.RepresentativeID,
					AnchorReceivedAt: view.AnchorReceivedAt, HasAnchor: view.HasAnchor, ExpiresAt: view.ExpiresAt, HasExpiry: view.HasExpiry,
					AlgorithmVersion: view.AlgorithmVersion, ProjectionVersion: view.ProjectionVersion,
				}})
			}
			return out, nil
		},
		Community: func(ctx context.Context, stationID, product, unit, conditionKind, qualifier string) (officialhttp.CommunityPrice, bool, error) {
			view, err := communityPrices.CurrentPrice(ctx, stationID, product, unit, conditionKind, qualifier)
			if err != nil {
				return officialhttp.CommunityPrice{}, false, err
			}
			if !view.Found {
				return officialhttp.CommunityPrice{}, false, nil
			}
			return officialhttp.CommunityPrice{
				Availability: view.Availability, Confidence: view.Confidence,
				Freshness: view.Freshness, AmountMilli: view.AmountMilliBrl,
				HasAmount: view.HasAmount, Supporters: view.Supporters,
				Confirmations:    view.Confirmations,
				RepresentativeID: view.RepresentativeID,
				AnchorReceivedAt: view.AnchorReceivedAt, HasAnchor: view.HasAnchor,
				ExpiresAt: view.ExpiresAt, HasExpiry: view.HasExpiry,
				AlgorithmVersion:  view.AlgorithmVersion,
				ProjectionVersion: view.ProjectionVersion,
			}, true, nil
		},
	}.RegisterRoutes(router)
	// Anonymous quality ledger reads (FQ-08). Same composition rule: the
	// handler gets station existence as a closure so modules never
	// cross-read. Disabled by ANPFUEL_QUALITY_READS_ENABLED=false, which
	// answers 404 without touching storage.
	qualityReads := companyQualityReader(pool.Underlying())
	qualityReadsEnabled := cfg.QualityReadsEnabled
	qualityhttp.Handler{
		Read:    qualityReads,
		Secrets: cfg.CursorSecret,
		StationsExist: func(ctx context.Context, id string) (bool, error) {
			_, err := stations.Detail(ctx, id)
			if err == nil {
				return true, nil
			}
			if errors.Is(err, directoryapp.ErrUnknownStation) {
				return false, nil
			}
			return false, err
		},
		Enabled:        func() bool { return qualityReadsEnabled },
		CompanyEnabled: func() bool { return cfg.QualityCompanyReadsEnabled },
	}.RegisterRoutes(router)
	// Anonymous charging/reference reads (EE-09). Same composition rule:
	// the handler gets pool-local reads; disabled by
	// ANPFUEL_CHARGING_READS_ENABLED=false, which answers 404 without
	// touching storage.
	charginghttp.Handler{
		Read:         chargingread.NewReader(pool.Underlying()),
		Secrets:      cfg.CursorSecret,
		Enabled:      func() bool { return cfg.ChargingReadsEnabled },
		PilotEnabled: cfg.Env == config.EnvStaging && cfg.CanonicalHost == config.OwnedHost,
	}.RegisterRoutes(router)
	fleet, err := loadFleet()
	if err != nil {
		return fmt.Errorf("api: fleet: %w", err)
	}
	markethttp.Register(router, fleet)
	roadCosts, err := registerRoadCosts(router, cfg, logger)
	if err != nil {
		return err
	}
	// Community writes and owner reads (P04-T04). Same closure rule: every
	// cross-module collaborator arrives as a narrow function built here.
	communityStore := communityadapters.NewStore(pool.Underlying())
	identityRegistrar := identityadapters.NewRegistrar(pool.Underlying())
	identityRunner := identityadapters.NewRunner(pool.Underlying())
	identityLimiter := identityadapters.NewLimiter(pool.Underlying(), identitydomain.DefaultQuotaPolicy())
	// SEC02-C: deliberate global ceilings, separate from per-client/key
	// fairness; zero disables an operation (no global cap).
	globalBreaker := identityhttp.NewGlobalBreaker(cfg.GlobalQuotaChallenge, cfg.GlobalQuotaRegister, cfg.GlobalQuotaWrite)
	addressLimiter := identityadapters.NewAddressLimiter(pool.Underlying(), identitydomain.AddressQuotaPolicy(), identitydomain.WideAddressQuotaPolicy())
	identityhttp.Handler{Registrar: identityRegistrar, Authority: cfg.CanonicalHost, QuotaSecret: cfg.CursorSecret, CheckQuota: identityLimiter.Check, CheckAddress: addressLimiter.Check, KnownKey: identityRegistrar.KnownKey, TrustedProxies: trustedProxies, GlobalBreaker: globalBreaker}.RegisterRoutes(router)
	accountMail, err := newAccountMail(cfg)
	if err != nil {
		return err
	}
	// FREE provider verification (P13-T03C). Production JWKS over HTTPS
	// with the frozen 1h cache plus the DB-backed nonce ledger; stub
	// issuers stay test-only. Audience stays server-side.
	accountVerifier := &accountoidc.Verifier{
		Clock:    time.Now,
		Issuers:  map[string]string{"google": accountdomain.IssuerGoogle, "apple": accountdomain.IssuerApple},
		Audience: "anpfuel-backend",
		Keys: &accountoidc.CachedKeys{
			Source: accountoidc.HTTPKeys{URLs: accountoidc.ProductionJWKS()},
			TTL:    time.Duration(accountdomain.JWKSCacheTTLSeconds) * time.Second,
			Now:    time.Now,
		},
		Nonces:                  accountadapters.NewPGNonces(pool.Underlying()),
		Skew:                    time.Duration(accountdomain.OIDCClockSkewSeconds) * time.Second,
		CacheTTL:                time.Duration(accountdomain.JWKSCacheTTLSeconds) * time.Second,
		GoogleNativeAudience:    cfg.GoogleSignIn.NativeAudience,
		CompanyGoogleAudience:   cfg.GoogleSignIn.CompanyAudience,
		GoogleAuthorizedParties: cfg.GoogleSignIn.AuthorizedParties,
	}
	// Contributor device-key proofs (P13-T04C) resolve through the
	// identity-owned key source: one narrow closure, no cross-module
	// table imports.
	accountKeys := accountkeyprover.Prover{
		Keys: func(ctx context.Context, fingerprint string) (string, string, string, bool, error) {
			key, err := identityRegistrar.FindDeviceKey(ctx, fingerprint)
			if err != nil {
				return "", "", "", false, deviceKeyError(err)
			}
			return key.ContributorID, key.JWKX, key.JWKY, key.Revoked, nil
		},
		Now: time.Now,
	}
	// The account store doubles as the social-write gate source
	// (P13-T04D): one shared handle feeds the service and the
	// community CheckAccount closures below.
	accountService := &accountapp.Service{
		Clock:       unixClock{},
		Hasher:      accountdomain.SHA256Hasher{},
		Mail:        accountMail,
		MailEnabled: accountMail != nil,
		OnCodeDeliveryFailure: func(ctx context.Context, compensationFailed bool) {
			logger.Warn(ctx, "account.mail_delivery", "verification code delivery failed", slog.Bool("compensation_failed", compensationFailed))
		},
		Store:    accountStore,
		Verifier: accountVerifier,
		// Native audiences are deployment-owned. Each remains distinct
		// from the legacy provider-link audience.
		NativeAudiences: map[string]string{"apple": cfg.AppleSignIn.NativeAudience, "google": cfg.GoogleSignIn.NativeAudience},
		KeyProver:       accountKeys,
		CodeGen:         accountdomain.GenerateCode,
		TokenGen:        accountdomain.GenerateToken,
		AliasGen:        accountdomain.GenerateAlias,
		KeyGen:          accountdomain.GenerateAccountKey,
		IDGen:           newUUID,
	}
	if cfg.EnterpriseEnabled {
		accountService.CompanyGoogleAudience = cfg.GoogleSignIn.CompanyAudience
	}
	accountService.RequestBillingExit = billingExit.RequestAccountExit
	if err := registerRevendas(router, pool.Underlying(), cfg.Revendas, accountService); err != nil {
		return err
	}
	if err := registerPauta(router, pool.Underlying(), cfg.Pauta, accountService); err != nil {
		return err
	}
	marketGuard, err := registerMarketPro(router, pool.Underlying(), cfg.MarketPro, accountService, cfg.CursorSecret, trustedProxies)
	if err != nil {
		return err
	}
	registerMarketInsights(router, marketGuard, fleet)
	if err := registerCommercialAPI(router, pool.Underlying(), cfg, accountService, trustedProxies, roadCosts); err != nil {
		return err
	}
	// Sign in with Apple grant capture (P13-T05, App Store 5.1.1(v)):
	// with revocation credentials configured, a native sign-in's
	// authorization code is redeemed into a sealed refresh token that
	// account deletion revokes. Unreadable configured key files refuse
	// startup; absent configuration leaves capture off.
	if cfg.AppleSignIn.RevocationConfigured() {
		appleClient, err := accountapple.NewClient(cfg.AppleSignIn.TeamID, cfg.AppleSignIn.KeyID, cfg.AppleSignIn.NativeAudience, cfg.AppleSignIn.PrivateKeyFile, cfg.AppleSignIn.GrantKeyFile)
		if err != nil {
			return errors.New("api: Sign in with Apple credentials unavailable")
		}
		accountService.Grants = appleClient
		accountService.OnGrantFailure = func(ctx context.Context, provider string, err error) {
			logger.Warn(ctx, "account.provider_grant", "provider grant not captured", slog.String("provider", provider), slog.String("reason", accountapple.Reason(err)))
		}
	}
	// PAY-20: proof-gated owner commands verify one live session per
	// action through the account service; the proof value itself never
	// leaves this closure.
	payments.Billing.Proof = accountOwnerProof{validate: accountService.ValidateAccess}
	// Diagnostics spend a dedicated allowance, independent of accounts.
	crashBudget, err := clientbudget.New(rawPool, cfg.CursorSecret, trustedProxies, "android-crash.v1", 6, time.Hour)
	if err != nil {
		return err
	}
	crashes := usagehttp.CrashHandler{Enabled: cfg.CrashReportsEnabled, Store: usageStore, Spend: crashBudget.Spend}
	router.Post("/v1/diagnostics/crashes", crashes.Submit)
	// Per-client allowances on anonymous account creation and email codes,
	// billed to the trusted-proxy client address before the shared hourly
	// budgets, so one client cannot drain sign-up or mail for everyone.
	accountCreationBudget, accountCodeBudget, err := clientbudget.Account(pool.Underlying(), cfg.CursorSecret, trustedProxies)
	if err != nil {
		return err
	}
	accountRecoveryBudget, err := clientbudget.Recovery(pool.Underlying(), cfg.CursorSecret, trustedProxies)
	if err != nil {
		return err
	}
	accounthttp.Handler{
		Created: func(r *http.Request) { traffic.AccountCreated(r); defense.accountMade(r) }, Service: accountService, Audience: "anpfuel-backend",
		CreationBudget: accountCreationBudget.Spend, CodeBudget: accountCodeBudget.Spend,
		RecoveryBudget: accountRecoveryBudget.Spend,
		PreviewExit:    (&orgpg.AccountContextStore{Pool: pool.Underlying()}).PreviewExit,
	}.RegisterRoutes(router)
	// Export files use the existing private bucket when configured; without it
	// every export transfer is unavailable. No export format is admitted yet.
	var exportStorage *orgexportpg.StorageConfig
	if cfg.R2 != nil {
		if err := evidencestorage.UseInternalEndpoint(cfg.R2.Endpoint, cfg.R2.InternalEndpoint); err != nil {
			return err
		}
		exportStorage = &orgexportpg.StorageConfig{Endpoint: cfg.R2.Endpoint, Bucket: cfg.R2.Bucket, Region: cfg.R2.Region,
			Credentials: evidencestorage.Credentials{AccessKeyID: cfg.R2.AccessKeyID, SecretAccessKey: cfg.R2.SecretAccessKey}}
	}
	var accountingKeys *os.Root
	if cfg.EnterpriseEnabled && cfg.EnterpriseBillingEnabled && exportStorage != nil && cfg.EnterpriseAccountingKeyRoot != "" {
		accountingKeys, err = os.OpenRoot(cfg.EnterpriseAccountingKeyRoot)
		if err != nil {
			return errors.New("api: enterprise accounting key directory unavailable")
		}
		defer accountingKeys.Close()
	}
	fiscalService, fiscalHook, err := fiscalbilling.Register(pool.Underlying(), cfg.Fiscal)
	if err != nil {
		return err
	}
	// Only configured test billing receives events. It keeps receiving delayed
	// ones while the workspace is closed (B-BR-FIS-190).
	if cfg.Fiscal.Mode != "" {
		router.Method(http.MethodPost, "/v1/fiscal/webhook", fiscalWebhookGuard(fiscalHook, clientIP, refused("client"), nil))
	}
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Fiscal: cfg.Fiscal.Enabled, FiscalArchiveMonths: cfg.Fiscal.ArchiveMonths, FiscalBilling: fiscalService, Enabled: cfg.EnterpriseEnabled, PilotOnly: cfg.Env != config.EnvDevelopment, BillingEnabled: cfg.EnterpriseBillingEnabled, ScheduledWork: cfg.EnterpriseScheduledWorkEnabled, Origin: "https://" + cfg.CanonicalHost, CursorSecret: cfg.CursorSecret, Pool: pool.Underlying(), Accounts: accountService, DeviceLimit: cfg.EnterpriseDeviceLimit, ExportStorage: exportStorage, AccountingKeys: accountingKeys, MeterPlausibilityOff: !cfg.EnterpriseMeterPlausibility, TrustedProxies: trustedProxies}); err != nil {
		return err
	}
	// Station/fuel feedback (P14-T03). Same closure rule: session
	// ownership, account liveness and station existence arrive as
	// narrow functions; only active accounts write, reads stay
	// public. Session failures split into forbidden (dead account)
	// versus invalid (bad/expired proof) without importing the
	// account domain into the feedback handler.
	feedbackStore := feedbackadapters.NewPGStore(pool.Underlying())
	moderationStore := moderationadapters.NewStore(pool.Underlying())
	feedbackService := &feedbackapp.Service{
		Clock:    unixClock{},
		Store:    feedbackStore,
		Comments: feedbackStore,
		Votes:    feedbackStore,
		CheckAccount: func(ctx context.Context, accountID string) error {
			acc, found, err := accountStore.GetAccount(ctx, accountID)
			if err != nil {
				return err
			}
			if !found || !acc.Active() {
				return feedbackdomain.ErrAuthorForbidden
			}
			return nil
		},
		StationExists: func(ctx context.Context, stationID string) (bool, error) {
			if !contributordomain.ValidUUID(strings.ToLower(stationID)) {
				return false, nil
			}
			_, err := stations.Detail(ctx, stationID)
			if err == nil {
				return true, nil
			}
			if errors.Is(err, directoryapp.ErrUnknownStation) {
				return false, nil
			}
			return false, err
		},
		// The shared limiter knows only its own operations, so a report spends
		// the write budget of a subject of its own and never uses up the other
		// writes of the account.
		ReportQuota: func(ctx context.Context, accountID, operation string) (time.Duration, error) {
			digest := sha256.Sum256([]byte("feedback-" + operation + ":" + accountID))
			retryAfter, err := identityLimiter.Check(ctx, hex.EncodeToString(digest[:]), identitydomain.OperationWrite)
			if err != nil {
				var denied *identityadapters.QuotaError
				if errors.As(err, &denied) {
					return denied.RetryAfter, &feedbackdomain.QuotaDeniedError{RetryAfterSeconds: int64(math.Ceil(denied.RetryAfter.Seconds()))}
				}
				return 0, err
			}
			return retryAfter, nil
		},
		OpenCase: func(ctx context.Context, reporterAccountID, commentID, reason string) (string, error) {
			res, err := moderationapp.Open(ctx, moderationapp.Ports{
				Clock: time.Now,
				NewID: newUUID,
				Store: moderationStore,
			}, moderationapp.OpenDTO{
				TargetType: moderationdomain.TargetComment,
				TargetID:   commentID,
				Reason:     reason,
				Detail:     "reported via feedback API",
			})
			if err != nil {
				return "", err
			}
			return res.CaseID, nil
		},
		IDGen: newUUID,
	}
	// A dispatch hint accelerates the durable account intent. The recurring
	// worker recovers independently if this best-effort enqueue is unavailable.
	accountService.RequestErasure = func(ctx context.Context, _ string, _ []string) error {
		_, err := platformjobs.Enqueue(ctx, pool.Underlying(), "account-erasure-reconcile", []byte(`{"version":1}`), "account-erasure-hint:"+time.Now().UTC().Format("200601021504"), 5, time.Time{})
		return err
	}

	// Community charging writes and derived reads (MAP-02): the handlers
	// already existed but were not mounted, so the documented routes
	// answered 404. Free account sessions authorize writes; public history
	// and tariff ranking follow the existing charging-read gate.
	registerChargingSurfaces(router,
		chargingprepared.ObservationStore{Pool: rawPool, Cases: moderationsuite.ChargingCases(rawPool)},
		func(ctx context.Context, familyID, accessToken string) (string, error) {
			return accountService.ValidateAccess(ctx, familyID, accessToken)
		},
		func() bool { return cfg.ChargingReadsEnabled },
		rawPool,
	)

	feedbackhttp.Handler{
		Offline: offlineFeedback(cfg.FeedbackOfflineEnabled, feedbackStore, feedbackService, accountStore, accountService.Hasher, identityLimiter, moderationStore),
		Service: feedbackService, Secrets: cfg.CursorSecret,
		Sessions: feedbackSession(accountService.ValidateAccess),
	}.RegisterRoutes(router)
	// Private station intake (P27-T01). Only this composition root wires
	// modules together: the intake handler gets session validation as a
	// closure so modules never cross-read. Suspended/deleted accounts
	// cannot write; anything else invalid is a 401 (the handler maps
	// service verdicts itself).
	directoryintake.Handler{
		Service: directoryapp.IntakeService{
			Store: directoryadapters.IntakeStore{Q: dbdirectory.New(pool.Underlying()), Pool: pool.Underlying()},
			Clock: time.Now,
			NewID: newUUID,
		},
		Sessions: func(ctx context.Context, familyID, accessToken string) (string, error) {
			id, err := accountService.ValidateAccess(ctx, familyID, accessToken)
			if err != nil {
				switch accountdomain.VerdictCode(err) {
				case "account-suspended", "account-deleted":
					return "", directoryapp.ErrAuthorForbidden
				default:
					return "", err
				}
			}
			return id, nil
		},
	}.RegisterRoutes(router)
	// Community station corrections (MC-B3, B-BR-COR-01..08). Same
	// composition rule as intake: the session validator arrives as a
	// closure; accepted locations append a reviewed revision later.
	directorycorrection.Handler{
		Service: directoryapp.CorrectionService{
			Store: directoryadapters.CorrectionStore{
				Pool: pool.Underlying(),
				Repo: directoryadapters.NewRepository(pool.Underlying()),
			},
			Clock: time.Now,
			NewID: newUUID,
		},
		Sessions: func(ctx context.Context, familyID, accessToken string) (string, error) {
			id, err := accountService.ValidateAccess(ctx, familyID, accessToken)
			if err != nil {
				switch accountdomain.VerdictCode(err) {
				case "account-suspended", "account-deleted":
					return "", directoryapp.ErrCorrectionForbidden
				default:
					return "", err
				}
			}
			return id, nil
		},
	}.RegisterRoutes(router)
	// Private representation claims (P30-T03). Same composition rule:
	// session validation and the current operator link arrive as
	// closures so modules never cross-read. No grant flows from
	// submission, CNPJ knowledge or client flags.
	profileStore := profileadapters.Store{Q: dbstationprofile.New(pool.Underlying())}
	profileClaimPorts := profileapplication.ClaimPorts{
		Store: profileadapters.ClaimStore{Q: dbstationprofile.New(pool.Underlying())},
		Tx:    profileadapters.Transactions{Pool: pool.Underlying()},
		Clock: time.Now,
		NewID: newUUID,
		OperatorOf: func(ctx context.Context, stationID string) (string, string, bool, error) {
			// The official registry names the company of nearly every station.
			station, err := stations.Detail(ctx, stationID)
			if err != nil {
				return "", "", false, err
			}
			if station.CNPJNormalized != nil && *station.CNPJNormalized != "" {
				return *station.CNPJNormalized, "registry", true, nil
			}
			operator, found, err := profileStore.CurrentOperator(ctx, stationID)
			if err != nil || !found {
				return "", "", false, err
			}
			return operator.CNPJ, operator.Source, true, nil
		},
	}
	privateProfiles := router.With(privateProfileUnavailable)
	// Requests and documents (B-BR-BO-37): closed unless the switch is on, and
	// then every request needs the device's signature and the same account's
	// session. Without the switch nothing reaches storage.
	claimRoutes, claimBytes := privateProfiles, profileapplication.ProofBytes(nil)
	if cfg.StationClaimsEnabled {
		claimBytes = claimdocuments.Storage{Config: cfg.R2}
		claimVerifier := &identityauth.Verifier{Pool: pool.Underlying(), Authority: cfg.CanonicalHost, MaxBody: maxProfileBody}
		claimRoutes = router.With(documentSlots(4), requireSignedProfile(func(r *http.Request) (string, error) {
			id, err := claimVerifier.Verify(r.Context(), r)
			if err != nil {
				return "", err
			}
			owner, _, err := accountStore.FindBindingOwner(r.Context(), id.ContributorID)
			return owner, err
		}))
	}
	claimSessions := signedProfileSession(func(ctx context.Context, familyID, accessToken string) (string, error) {
		return accountService.ValidateAccess(ctx, familyID, accessToken)
	})
	profileadapters.ClaimHandler{Ports: profileClaimPorts, Sessions: claimSessions}.RegisterRoutes(claimRoutes)
	profileadapters.ProofHandler{
		Ports: profileapplication.ProofPorts{
			Proofs: profileadapters.ProofStore{Q: dbstationprofile.New(pool.Underlying())},
			Claims: profileadapters.ClaimStore{Q: dbstationprofile.New(pool.Underlying())},
			Tx:     profileadapters.Transactions{Pool: pool.Underlying()},
			Clock:  time.Now, NewID: newUUID, Bytes: claimBytes,
		},
		Sessions: claimSessions,
	}.RegisterRoutes(claimRoutes)
	// Scoped business management (P31-T04). Same composition rule:
	// grant/operator checks, feedback reply submission and business
	// attribution arrive as closures so modules never cross-read.
	// Every privilege enforces server-side before any app button.
	profileManageStore := profileadapters.Store{Q: dbstationprofile.New(pool.Underlying())}
	profileManagePorts := func(r *http.Request) profileapplication.ManagePorts {
		_ = r
		return profileapplication.ManagePorts{
			Grants:   profileadapters.ReviewDecisions{Pool: pool.Underlying()},
			Profiles: profileManageStore,
			OperatorOf: func(ctx context.Context, stationID string) (string, bool, error) {
				operator, found, err := profileManageStore.CurrentOperator(ctx, stationID)
				if err != nil || !found {
					return "", false, err
				}
				return operator.CNPJ, true, nil
			},
			AccountLive: func(ctx context.Context, accountID string) (bool, error) {
				acc, found, err := accountStore.GetAccount(ctx, accountID)
				if err != nil || !found {
					return false, err
				}
				return acc.Active(), nil
			},
			StationOpen: stations.Open,
			SubmitReply: func(ctx context.Context, accountID, stationID, product, text string) (string, error) {
				stored, err := feedbackService.SubmitComment(ctx, accountID, stationID, product, text)
				if err != nil {
					return "", err
				}
				return stored.ID, nil
			},
			Attribute: func(ctx context.Context, commentID, accountID, stationID, grantID string) error {
				return feedbackService.AttributeBusinessComment(ctx, accountID, commentID, stationID, grantID)
			},
		}
	}
	profileadapters.ManageHandler{
		EditPorts:  profileManagePorts,
		ReplyPorts: profileManagePorts,
		Sessions: func(ctx context.Context, familyID, accessToken string) (string, error) {
			return accountService.ValidateAccess(ctx, familyID, accessToken)
		},
	}.RegisterRoutes(privateProfiles)
	// EMP-STN-002/004 (Phase F7): the station's own attributed commercial
	// source. The public reads are anonymous and source-labelled; the
	// managed writes recheck the live price.publish scope, account and
	// operator server-side and stay behind the same composition boundary.
	profileCommerceReads := profileadapters.CommerceStore{Q: dbstationprofile.New(pool.Underlying())}
	profileCommercePorts := func(r *http.Request) profileapplication.CommercePorts {
		_ = r
		return profileapplication.CommercePorts{
			Grants:     profileadapters.ReviewDecisions{Pool: pool.Underlying()},
			Prices:     profileCommerceReads,
			Promotions: profileCommerceReads,
			OperatorOf: func(ctx context.Context, stationID string) (string, bool, error) {
				operator, found, err := profileManageStore.CurrentOperator(ctx, stationID)
				if err != nil || !found {
					return "", false, err
				}
				return operator.CNPJ, true, nil
			},
			AccountLive: func(ctx context.Context, accountID string) (bool, error) {
				acc, found, err := accountStore.GetAccount(ctx, accountID)
				if err != nil || !found {
					return false, err
				}
				return acc.Active(), nil
			},
			StationOpen: stations.Open,
			Now:         time.Now,
			NewID:       newUUID,
		}
	}
	profileadapters.CommerceHandler{
		Ports: profileCommercePorts,
		Reads: profileCommerceReads,
		Sessions: func(ctx context.Context, familyID, accessToken string) (string, error) {
			return accountService.ValidateAccess(ctx, familyID, accessToken)
		},
		Now: time.Now,
	}.RegisterPublicRoutes(router)
	profileadapters.CommerceHandler{
		Ports: profileCommercePorts,
		Reads: profileCommerceReads,
		Sessions: func(ctx context.Context, familyID, accessToken string) (string, error) {
			return accountService.ValidateAccess(ctx, familyID, accessToken)
		},
		Now: time.Now,
	}.RegisterManageRoutes(privateProfiles)
	// EMP-AGREE-002/005 (Phase F7): the station party's agreements, its
	// explicit decisions and the once-only redemption confirmation. The
	// same composition boundary holds them until the recorded Stage-D
	// override is activated.
	agreementCatalog, err := orgaudit.NewCatalog(agreeadapters.AuditDefinitions())
	if err != nil {
		return err
	}
	agreementStationStore := &agreeadapters.Store{
		Pool:  pool.Underlying(),
		Audit: auditpg.NewStore(pool.Underlying(), agreementCatalog),
		NewID: newUUID,
		Now:   time.Now,
	}
	agreeweb.StationHandler{
		Service: agreeapp.Service{Enabled: true, Repository: agreementStationStore, Now: time.Now, NewID: newUUID, NewCode: platformjobs.NewVoucherCode},
		Sessions: func(ctx context.Context, familyID, accessToken string) (string, error) {
			return accountService.ValidateAccess(ctx, familyID, accessToken)
		},
		Authority: profileapplication.StationAuthority{
			Grants: profileadapters.ReviewDecisions{Pool: pool.Underlying()},
			OperatorOf: func(ctx context.Context, stationID string) (string, bool, error) {
				operator, found, err := profileManageStore.CurrentOperator(ctx, stationID)
				if err != nil || !found {
					return "", false, err
				}
				return operator.CNPJ, true, nil
			},
			AccountLive: func(ctx context.Context, accountID string) (bool, error) {
				acc, found, err := accountStore.GetAccount(ctx, accountID)
				if err != nil || !found {
					return false, err
				}
				return acc.Active(), nil
			},
			StationOpen: stations.Open,
		},
	}.RegisterStationRoutes(privateProfiles)
	logger.Info(context.Background(), "api.mail-sink", "sink", cfg.MailMode)
	authVerifier := &identityauth.Verifier{Pool: pool.Underlying(), Authority: cfg.CanonicalHost}
	// Store billing (B-BR-STORE-01..10): Google Play and App Store channels
	// start only with complete configuration; otherwise every port stays nil
	// and free status/export keep using existing owner sessions.
	premiumStore := subscriptionadapters.NewStore(pool.Underlying())
	storefront := subscriptionadapters.NewStorefront(premiumStore, storeChannels(cfg.StoreBilling), time.Now)
	for _, issue := range append(append([]string{}, cfg.StoreBilling.Issues...), storefront.Issues...) {
		logger.Warn(context.Background(), "subscription.store-channel-off", "issue", issue)
	}
	premiumService := storefront.Storefront
	// Rewarded ads (B-BR-ADS-11): off until the ad unit is configured.
	for _, issue := range cfg.RewardedAds.Issues {
		event := "subscription.rewarded-ads-off"
		if cfg.RewardedAds.Configured {
			event = "subscription.rewarded-ads-ios-off"
		}
		logger.Warn(context.Background(), event, "issue", issue)
	}
	premiumHTTP := subscriptionhttp.Handler{
		Service: premiumService, CursorSecret: cfg.CursorSecret, Ads: rewardedAds(cfg.RewardedAds, premiumStore),
		Sessions: func(ctx context.Context, family, access string) (string, error) {
			id, err := accountService.ValidateAccess(ctx, family, access)
			if err != nil {
				switch accountdomain.VerdictCode(err) {
				case "invalid-value", "oidc-unavailable", "key-unavailable":
					return "", subscriptiondomain.ErrUnavailable
				default:
					return "", subscriptiondomain.ErrUnauthorized
				}
			}
			return id, nil
		},
		SignedOwner: func(r *http.Request, accountID string) (string, string, error) {
			id, err := authVerifier.Verify(r.Context(), r)
			if err != nil {
				return "", "", signedOwnerError(err)
			}
			owner, found, err := accountStore.FindBindingOwner(r.Context(), id.ContributorID)
			if err != nil {
				return "", "", subscriptiondomain.ErrUnavailable
			}
			if !found || owner != accountID {
				return "", "", subscriptiondomain.ErrUnauthorized
			}
			return id.ContributorID, id.KeyID, nil
		},
	}
	premiumHTTP.RegisterRoutes(router)
	coins := newCoins(pool.Underlying(), premiumStore, cfg.CoinsEnabled, directoryadapters.NewRepository(pool.Underlying()).FixDistance)
	coinsHTTP(coins, premiumHTTP, pool.Underlying()).RegisterRoutes(router)
	// Contributor claims, profiles and the consented public list (ADR-023).
	// Admin-only routes are mounted below with the shared admin middleware.
	entitlementStore := entitlementadapters.NewStore(pool.Underlying())
	staffStore := staffadapters.NewStore(pool.Underlying())
	contributorStore := contributoradapters.NewStore(pool.Underlying())
	contributorService := &contributorapp.Service{
		Store:  contributorStore,
		GitHub: contributoradapters.NewGitHubClient(cfg.GitHubRepo, cfg.GitHubToken),
		Grants: entitlementStore, Roles: staffStore, Repo: cfg.GitHubRepo, Clock: time.Now, NewID: newUUID,
		RequireCapability: func(ctx context.Context, tx pgx.Tx, owner string) error {
			if err := premiumStore.RequireCapability(ctx, tx, owner, "contributor.profile"); err != nil {
				if errors.Is(err, subscriptiondomain.ErrDenied) {
					return contributordomain.ErrForbidden
				}
				return contributordomain.ErrUnavailable
			}
			return nil
		},
	}
	contributorhttp.UserHandler{
		Service: contributorService,
		Sessions: func(ctx context.Context, family, access string) (string, error) {
			return accountService.ValidateAccess(ctx, family, access)
		},
		Proofs: contributorhttp.NewProofAllowance(nil),
	}.RegisterRoutes(router)
	contributorhttp.PublicHandler{
		Service: contributorService, CursorSecret: cfg.CursorSecret, AllowedOrigins: cfg.PublicWebOrigins,
	}.RegisterRoutes(router)

	forumStore := forumadapters.NewStore(pool.Underlying())
	notificationsStore := notificationsadapters.NewStore(pool.Underlying())
	forumStore.Replies = forumReplyNotices(notificationsStore)
	forumWriteQuota := func(limit int32, window time.Duration) *identityadapters.Limiter {
		return identityadapters.NewLimiter(pool.Underlying(), identitydomain.QuotaPolicy{
			Version: 1,
			Ops:     map[string]identitydomain.OperationQuota{identitydomain.OperationWrite: {Limit: limit, Window: window}},
		})
	}
	// B-BR-FOR-11 author budgets: comments 20/hour and 100/day, topics
	// 3/hour and 10/day, admitted in the same transaction as the write.
	// B-BR-FOR-17 reactions: 300/hour, so taps stay free but floods stop.
	forumStore.SetQuotas(forumadapters.Quotas{
		CommentHourly:  forumWriteQuota(20, time.Hour),
		CommentDaily:   forumWriteQuota(100, 24*time.Hour),
		TopicHourly:    forumWriteQuota(3, time.Hour),
		TopicDaily:     forumWriteQuota(10, 24*time.Hour),
		ReactionHourly: forumWriteQuota(300, time.Hour),
	})
	forumStore.CaseOpener = func(ctx context.Context, tx pgx.Tx, targetType, targetID, reason, detail string) (string, bool, error) {
		caseID, err := newUUID()
		if err != nil {
			return "", false, err
		}
		caseObj, _, err := moderationdomain.NewCase(moderationdomain.CaseParams{
			ID:            caseID,
			TargetType:    targetType,
			TargetID:      targetID,
			Priority:      moderationdomain.PriorityP2,
			Reason:        reason,
			Detail:        detail,
			OpenedAt:      time.Now(),
			PolicyVersion: moderationdomain.PolicyV1,
		})
		if err != nil {
			return "", false, err
		}
		return moderationStore.OpenCaseTx(ctx, tx, caseObj)
	}
	forumCfg := forumdomain.DefaultConfig()
	forumCfg.ReadsEnabled = cfg.ForumEnabled
	forumCfg.WritesEnabled = cfg.ForumEnabled
	forumCfg.AdminEnabled = cfg.ForumEnabled
	forumService := forumapp.NewService(forumCfg, forumStore, forumadapters.PublicPosts{Store: forumStore}, forumapp.SystemClock{})
	forumHandler := forumhttp.NewHandler(forumService, cfg.CursorSecret)
	forumHandler.RegisterRoutes(router)

	forumDiscussionHandler := &forumhttp.DiscussionHandler{
		Comments:  forumStore,
		Reports:   forumStore,
		Topics:    forumStore,
		Reactions: forumStore,
		Runner:    identityRunner,
		Clock:     time.Now,
		Config:    &forumCfg,
		Sessions: func(ctx context.Context, family, access string) (string, error) {
			return accountService.ValidateAccess(ctx, family, access)
		},
		SignedOwner: func(r *http.Request, owner string) (string, string, error) {
			return premiumHTTP.SignedOwner(r, owner)
		},
		Guard: func(ctx context.Context, tx pgx.Tx, owner, family, access, contributor, key string) error {
			if err := accountStore.RequireQualitySessionTx(ctx, tx, owner, family, access, contributor, accountService.Hasher, time.Now().Unix()); err != nil {
				return err
			}
			return identityadapters.RequireQualitySigningKeyTx(ctx, tx, contributor, key)
		},
	}
	forumDiscussionHandler.RegisterRoutes(router)

	// Google Play UGC policy (B-BR-SAFE-01…09): report and block the author
	// of public forum and station content. Signed like forum social writes;
	// independent of the forum switch because station comments use it too.
	safetyDeps := safetyDeps{
		Pool: pool.Underlying(), Forum: forumStore, Feedback: feedbackStore,
		Moderation: moderationStore, Accounts: accountService, AccountRows: accountStore,
		SignedOwner: func(r *http.Request, owner string) (string, string, error) {
			return premiumHTTP.SignedOwner(r, owner)
		},
	}
	registerCommunitySafety(router, safetyDeps, newSafetyStore(safetyDeps))
	registerDriverProfiles(router, safetyDeps, cfg, monthlyVisits)
	registerAccountExport(router, cfg, pool.Underlying(), accountService)

	// B-BR-FOR-18 live conversations: one LISTEN connection per process feeds
	// the open SSE streams; no websocket, broker or polling (B-BR-FOR-16).
	forumHub := forumstream.NewHub(5000, 1000, 50, 32)
	forumStreamsCtx, stopForumStreams := context.WithCancel(context.Background())
	defer stopForumStreams()
	if forumCfg.ReadsAllowed() {
		listenerConfig := pool.Underlying().Config().ConnConfig
		forumListener := &forumstream.Listener{
			Connect: func(ctx context.Context) (*pgx.Conn, error) {
				return pgx.ConnectConfig(ctx, listenerConfig.Copy())
			},
			Hub:     forumHub,
			Resolve: forumhttp.NewStreamResolver(forumStore),
			Report: func(event string, err error) {
				if err == nil {
					logger.Info(context.Background(), "forum.stream", "forum stream "+event)
					return
				}
				logger.Warn(context.Background(), "forum.stream", "forum stream "+event, slog.String("error", err.Error()))
			},
			MinBackoff: time.Second,
			MaxBackoff: 30 * time.Second,
		}
		go forumListener.Run(forumStreamsCtx)
	}
	(&forumhttp.ConversationStream{
		Hub:          forumHub,
		Posts:        forumadapters.PublicPosts{Store: forumStore},
		Config:       &forumCfg,
		Client:       clientSubject(clientIP),
		Done:         forumStreamsCtx.Done(),
		Heartbeat:    20 * time.Second,
		MaxLifetime:  5 * time.Minute,
		WriteTimeout: 10 * time.Second,
	}).RegisterRoutes(router)

	helpdesk := helpdeskService(cfg, pool.Underlying())

	// Optional administrative surface (ADR-023). No configured key hash, or no
	// network outside development, means no route is mounted and every
	// /v1/admin/* path stays 404.
	if adminNetworksMissing(cfg) {
		logger.Error(context.Background(), "admin.networks-missing", "the panel stays closed until its networks are set", "variable", "ANPFUEL_ADMIN_ALLOWED_CIDRS")
	}
	if adminSurface, ok := newAdminHandler(cfg, pool.Underlying(), trustedProxies); ok {
		screens := backoffice.Suite{Pool: pool.Underlying(), Admin: adminSurface, CursorSecret: cfg.CursorSecret, Companies: cfg.EnterpriseEnabled}
		if cfg.R2 != nil {
			screens.Documents = claimdocuments.Storage{Config: cfg.R2}
		}
		addCoinReviews(&screens, coins, pool.Underlying(), cfg.R2)
		adminSurface.Pending = append(screens.Pending(), defense.pending(pool.Underlying()))
		adminSurface.Failed = adminFailed(logger)
		adminSurface.RegisterRoutes(router)
		screens.RegisterRoutes(router)
		if err := enterprisesuite.RegisterAdmin(router, enterprisesuite.Options{Enabled: cfg.EnterpriseEnabled, Pool: pool.Underlying()}, adminSurface); err != nil {
			return err
		}

		// Contributor admin mutations (approve/reject/link/hide) commit
		// through the shared admin audit/idempotency helper.
		contributorService.Runner = adminadapters.NewStore(pool.Underlying())
		contributorAdmin := contributorhttp.AdminHandler{Service: contributorService, Admin: adminSurface}
		staffService := &staffapp.Service{Store: staffStore, Runner: adminSurface.Service.Store, Clock: time.Now, NewID: newUUID}
		staffAdmin := staffhttp.AdminHandler{Service: staffService, Admin: adminSurface}

		forumAdminService := &forumapp.AdminService{
			Store:    forumStore,
			Comments: forumStore,
			Runner:   adminSurface.Service.Store,
			Config:   forumCfg,
			Clock:    time.Now,
			NewID:    newUUID,
		}
		forumAdmin := forumhttp.NewAdminHandler(forumAdminService, adminSurface)

		router.Group(func(g chi.Router) {
			g.Use(adminSurface.AdminMiddleware()...)
			pautaadmin.Admin{Guard: adminSurface, Enabled: cfg.Pauta.Affiliates}.RegisterRoutes(g)
			g.Get("/v1/admin/crashes", crashes.Groups)
			usagehttp.AdminHandler{Service: &usageapp.Service{Store: usageStore, Now: time.Now}}.RegisterRoutes(g)
			g.Get(usagehttp.OwnerOverviewPath, usagehttp.Overview(usageapp.Dashboard{Store: usageStore, Now: time.Now, Schema: func(ctx context.Context) bool { return schemaChecker.Check(ctx, rawPool) == nil }}))
			contributorAdmin.RegisterRoutes(g)
			staffAdmin.RegisterRoutes(g)
			registerHelpdeskAdmin(g, cfg, pool.Underlying(), adminSurface, helpdesk, notificationsStore)
			defense.registerAdmin(g, cfg.Defense, pool.Underlying(), adminSurface)
			if cfg.ForumEnabled {
				forumAdmin.RegisterRoutes(g)
			}
		})
	}
	// Free document-free quality participation; payment capabilities never enter.
	qualityReportStore := &qualityadapters.ReportStore{ConsumeBudget: func(ctx context.Context, tx pgx.Tx, owner string) error {
		digest := sha256.Sum256([]byte("quality-reports:" + owner))
		retry, err := identityLimiter.CheckTx(ctx, tx, hex.EncodeToString(digest[:]), identitydomain.OperationWrite)
		if errors.Is(err, identitydomain.ErrQuotaExceeded) {
			return &qualitydomain.ReportQuotaError{RetryAfterSeconds: int(math.Ceil(retry.Seconds()))}
		}
		return err
	}, Pool: pool.Underlying(), Now: time.Now, Station: func(ctx context.Context, id string) (bool, error) {
		_, err := stations.Detail(ctx, id)
		if errors.Is(err, directorydomain.ErrUnknownStation) {
			return false, nil
		}
		return err == nil, err
	}}
	qualityhttp.ReportsHandler{
		Service: qualityReportStore, Enabled: func() bool { return cfg.QualityReportsEnabled },
		Sessions: func(ctx context.Context, family, access string) (string, error) {
			owner, err := accountService.ValidateAccess(ctx, family, access)
			if err != nil {
				return "", qualityAuthError(err)
			}
			return owner, nil
		},
		SignedOwner: func(r *http.Request, owner string) (string, string, error) {
			contributor, key, err := premiumHTTP.SignedOwner(r, owner)
			if err != nil {
				return "", "", qualityAuthError(err)
			}
			return contributor, key, nil
		},
		Guard: func(ctx context.Context, tx pgx.Tx, owner, family, access, contributor, key string) error {
			if err := accountStore.RequireQualitySessionTx(ctx, tx, owner, family, access, contributor, accountService.Hasher, time.Now().Unix()); err != nil {
				return qualityAuthError(err)
			}
			if err := identityadapters.RequireQualitySigningKeyTx(ctx, tx, contributor, key); err != nil {
				return qualityAuthError(err)
			}
			return nil
		},
	}.RegisterRoutes(router)

	cloudStore := cloudadapters.NewStore(pool.Underlying())
	cloudStore.Origin = cfg.CanonicalHost
	cloudStore.Station = stations.ActiveReference
	cloudStore.DiscardExports = privacyadapters.DiscardAccountExports
	mapCloudError := func(err error) error {
		if err == nil {
			return nil
		}
		if errors.Is(err, subscriptiondomain.ErrUnauthorized) {
			return clouddomain.ErrUnauthorized
		}
		if errors.Is(err, subscriptiondomain.ErrDenied) {
			return clouddomain.ErrDenied
		}
		return clouddomain.ErrUnavailable
	}
	// Without configured payment ports only admin grants (ENT-10) and time
	// earned with ads or coins (B-BR-COIN-16) unlock; Play and web rows keep
	// unlocking nothing in that state.
	requireCapability := func(ctx context.Context, tx pgx.Tx, owner, capability string) error {
		if !premiumService.Configured() {
			return premiumStore.RequireOwnGrant(ctx, tx, owner, capability)
		}
		return premiumStore.RequireCapability(ctx, tx, owner, capability)
	}
	officialhttp.ComparisonHandler{
		Read: prices, Owner: comparisonOwner(premiumHTTP.Sessions, premiumHTTP.SignedOwner),
		Allowed: comparisonAllowed(pool.Underlying(), requireCapability),
	}.RegisterRoutes(router)
	cloudStore.Paid = func(ctx context.Context, tx pgx.Tx, owner string) error {
		return mapCloudError(requireCapability(ctx, tx, owner, "cloud.sync"))
	}
	cloudStore.MultipleVehicles = func(ctx context.Context, tx pgx.Tx, owner string) error {
		return mapCloudError(requireCapability(ctx, tx, owner, "vehicles.multiple"))
	}
	cloudhttp.Handler{
		Service: cloudStore, CursorSecret: cfg.CursorSecret, Origin: cfg.CanonicalHost,
		Sessions: func(ctx context.Context, family, access string) (string, error) {
			owner, err := premiumHTTP.Sessions(ctx, family, access)
			return owner, mapCloudError(err)
		},
		SignedOwner: func(r *http.Request, owner string) (string, string, error) {
			contributor, key, err := premiumHTTP.SignedOwner(r, owner)
			return contributor, key, mapCloudError(err)
		},
	}.RegisterRoutes(router)
	ledgerStore := ledgeradapters.NewStore(pool.Underlying())
	ledgerStore.DiscardExports = privacyadapters.DiscardAccountExports
	ledgerStore.Paid = func(ctx context.Context, tx pgx.Tx, owner string) error {
		if err := requireCapability(ctx, tx, owner, "professional.write"); err != nil {
			if errors.Is(err, subscriptiondomain.ErrUnauthorized) {
				return errors.New("ledger: authentication required")
			}
			if errors.Is(err, subscriptiondomain.ErrDenied) {
				return errors.New("ledger: capability required")
			}
			return errors.New("ledger: service unavailable")
		}
		return nil
	}
	ledgerhttp.Handler{
		Service: ledgerStore, CursorSecret: cfg.CursorSecret, Origin: cfg.CanonicalHost,
		Sessions: func(ctx context.Context, family, access string) (string, error) {
			owner, err := premiumHTTP.Sessions(ctx, family, access)
			if err != nil {
				if errors.Is(err, subscriptiondomain.ErrUnauthorized) {
					return "", errors.New("ledger: authentication required")
				}
				return "", errors.New("ledger: service unavailable")
			}
			return owner, nil
		},
		SignedOwner: func(r *http.Request, owner string) (string, string, error) {
			contributor, key, err := premiumHTTP.SignedOwner(r, owner)
			if err != nil {
				if errors.Is(err, subscriptiondomain.ErrUnauthorized) {
					return "", "", errors.New("ledger: authentication required")
				}
				return "", "", errors.New("ledger: service unavailable")
			}
			return contributor, key, nil
		},
	}.RegisterRoutes(router)
	alertsStore := alertsadapters.NewStore(pool.Underlying())
	alertsStore.DiscardExports = privacyadapters.DiscardAccountExports
	alertsStore.Paid = func(ctx context.Context, tx pgx.Tx, owner string) error {
		if err := requireCapability(ctx, tx, owner, "professional.write"); err != nil {
			if errors.Is(err, subscriptiondomain.ErrUnauthorized) {
				return errors.New("alerts: authentication required")
			}
			if errors.Is(err, subscriptiondomain.ErrDenied) {
				return errors.New("alerts: capability required")
			}
			return errors.New("alerts: service unavailable")
		}
		return nil
	}
	alertshttp.Handler{
		Service: alertsStore,
		Sessions: func(ctx context.Context, family, access string) (string, error) {
			owner, err := premiumHTTP.Sessions(ctx, family, access)
			if err != nil {
				if errors.Is(err, subscriptiondomain.ErrUnauthorized) {
					return "", errors.New("alerts: authentication required")
				}
				return "", errors.New("alerts: service unavailable")
			}
			return owner, nil
		},
		SignedOwner: func(r *http.Request, owner string) (string, string, error) {
			contributor, key, err := premiumHTTP.SignedOwner(r, owner)
			if err != nil {
				if errors.Is(err, subscriptiondomain.ErrUnauthorized) {
					return "", "", errors.New("alerts: authentication required")
				}
				return "", "", errors.New("alerts: service unavailable")
			}
			return contributor, key, nil
		},
	}.RegisterRoutes(router)
	notificationRoutes(router, notificationsStore, premiumHTTP.Sessions, premiumHTTP.SignedOwner, cfg.CursorSecret, cfg.CanonicalHost)
	metricsReader := metricsLedgerReader{store: ledgerStore}
	metricshttp.Handler{
		Service: metricsadapters.NewStore(metricsReader),
		Sessions: func(ctx context.Context, family, access string) (string, error) {
			owner, err := premiumHTTP.Sessions(ctx, family, access)
			if err != nil {
				return "", errors.New("metrics: invalid input")
			}
			return owner, nil
		},
		SignedOwner: func(r *http.Request, owner string) (string, string, error) {
			contributor, key, err := premiumHTTP.SignedOwner(r, owner)
			if err != nil {
				return "", "", errors.New("metrics: invalid input")
			}
			return contributor, key, nil
		},
	}.RegisterRoutes(router)
	driverStore := driveradapters.NewWithLedger(pool.Underlying(), cloudadapters.RequireDriverOwnedVehicle, ledgeradapters.RequireDriverLedgerCost)
	driverStore.SetPaid(func(ctx context.Context, tx pgx.Tx, owner string) error {
		if err := requireCapability(ctx, tx, owner, "professional.write"); err != nil {
			return driverapp.ErrDenied
		}
		return nil
	})
	driverReports := &driverapp.ReportService{Store: driverStore, Snapshots: driveradapters.NewReportStore(pool.Underlying()), Now: time.Now}
	driverReports.Paid = func(ctx context.Context, owner string) error {
		tx, err := pool.Underlying().Begin(ctx)
		if err != nil {
			return driverapp.ErrUnavailable
		}
		defer tx.Rollback(ctx)
		if err := requireCapability(ctx, tx, owner, "professional.report"); err != nil {
			return driverapp.ErrDenied
		}
		if err := tx.Commit(ctx); err != nil {
			return driverapp.ErrUnavailable
		}
		return nil
	}
	driverhttp.Handler{
		Earnings: driverStore, Commands: driverStore, Reports: driverReports,
		Sessions: func(ctx context.Context, family, access string) (string, error) {
			return premiumHTTP.Sessions(ctx, family, access)
		},
		SignedOwner: func(r *http.Request, owner string) (string, string, error) {
			return premiumHTTP.SignedOwner(r, owner)
		},
		CursorSecret: cfg.CursorSecret, Origin: cfg.CanonicalHost,
		Enabled: func() bool { return cfg.DriverEnabled },
	}.RegisterRoutes(router)
	playPush := subscriptionhttp.ProviderHandler{Store: premiumStore, Environment: cfg.StoreBilling.Environment, PackageName: cfg.StoreBilling.Play.PackageName, Subscription: cfg.StoreBilling.Play.PushSubscription}
	if verifier := playPushVerifier(cfg.StoreBilling); verifier != nil {
		playPush.Verify = verifier.Verify
	}
	playPush.RegisterRoutes(router)
	appStoreNotices := subscriptionhttp.AppStoreHandler{Store: premiumStore, Environment: cfg.StoreBilling.Environment, BundleID: cfg.StoreBilling.AppStore.BundleID}
	if storefront.AppStore != nil {
		appStoreNotices.Client = storefront.AppStore
	}
	appStoreNotices.RegisterRoutes(router)

	// checkAccountGate refuses social writes from contributors bound
	// to a suspended or deleted FREE account (P13-T04D). Unbound
	// contributors keep the anonymous baseline; store failures
	// propagate for a 500 instead of silently allowing writes.
	checkAccountGate := func(ctx context.Context, contributorID string) error {
		blocked, err := accountapp.BindingBlocked(ctx, accountStore, contributorID)
		if err != nil {
			return err
		}
		if blocked {
			return communityapp.ErrAccountBlocked
		}
		return nil
	}
	// Verified location intake (P16-T03B): submit-time PostGIS
	// distance against the precise station point plus teleport
	// review against the contributor's last site. The transient fix
	// never persists: only bands survive the call.
	directoryRepo := directoryadapters.NewRepository(pool.Underlying())
	evidenceStore := evidenceadapters.NewIntakeStore(pool.Underlying(), cfg.EvidenceMaxPendingPhotos)
	communityPorts := communityapp.Ports{
		CheckCaptureStation: func(ctx context.Context, id string) error {
			station, err := directoryRepo.Station(ctx, id)
			if errors.Is(err, directorydomain.ErrUnknownStation) {
				return communityapp.ErrPhotoCaptureIneligible
			}
			if err != nil {
				return err
			}
			if station.Status != "active" {
				return communityapp.ErrPhotoCaptureIneligible
			}
			return nil
		},
		DevelopmentPhotoPreviewUntil: cfg.DevelopmentPhotoPreviewUntil,
		CheckDevelopmentStation: func(ctx context.Context, id string) error {
			if _, err := directoryRepo.Station(ctx, id); err != nil {
				return communityapp.ErrPhotoCaptureIneligible
			}
			return nil
		},
		Clock: time.Now,
		CheckPhotoCapture: func(ctx context.Context, caller communityapp.Caller, dto communityapp.SubmitDTO) error {
			view, err := evidenceStore.ForCommunity(ctx, dto.EvidenceID)
			if err != nil {
				return err
			}
			if !view.Found || !view.Ready || view.OwnerRef != caller.Token || view.PhotoCaptureID != dto.PhotoCaptureID {
				return communityapp.ErrPhotoCaptureIneligible
			}
			_, err = communityapp.ValidatePhotoCaptureUse(ctx, communityStore, caller,
				communityapp.PhotoCaptureUse{CaptureID: dto.PhotoCaptureID, StationID: dto.StationID, CapturedAt: dto.ClaimedCapturedAt, EvidenceSessionID: view.SessionID}, time.Now(), cfg.DevelopmentPhotoPreviewUntil)
			return err
		},
		Locate: func(ctx context.Context, stationID string, lat, lon float64) (float64, communityapp.StationSite, error) {
			st, err := directoryRepo.Station(ctx, stationID)
			if err != nil {
				if errors.Is(err, directorydomain.ErrUnknownStation) {
					return 0, communityapp.SiteUnknown, nil
				}
				return 0, "", err
			}
			if st.CurrentPointWKT == "" || st.CurrentQuality != directorydomain.QualityReviewed {
				return 0, communityapp.SiteUnknown, nil
			}
			distanceM, err := directoryRepo.FixDistance(ctx, stationID, lon, lat)
			if err != nil {
				if errors.Is(err, directorydomain.ErrUnknownStation) {
					return 0, communityapp.SiteUnknown, nil
				}
				return 0, "", err
			}
			return distanceM, communityapp.SitePrecise, nil
		},
		LastSite: func(ctx context.Context, contributorRef string) (string, time.Time, bool, error) {
			return communityStore.LastObservationSite(ctx, contributorRef)
		},
		StationDistance: func(ctx context.Context, a, b string) (float64, error) {
			return directoryRepo.StationPairDistanceM(ctx, a, b)
		},
		Presence: coinsPresence(coins, logger),
		NewID:    newUUID,
		Attribution: func(ctx context.Context, contributorID string) (string, error) {
			return identityRegistrar.AttributionToken(ctx, contributorID)
		},
		CheckAccount: checkAccountGate,
		CheckQuota: func(ctx context.Context, subject, operation string) (time.Duration, error) {
			retryAfter, err := identityLimiter.Check(ctx, subject, operation)
			if err != nil {
				var denied *identityadapters.QuotaError
				if errors.As(err, &denied) {
					return denied.RetryAfter, &communityapp.QuotaDeniedError{RetryAfter: denied.RetryAfter}
				}
				return 0, err
			}
			return retryAfter, nil
		},
		Idempotent: func(ctx context.Context, key communityapp.IdempotencyKey, body []byte, run func(ctx context.Context) (communityapp.Outcome, error)) (communityapp.Outcome, error) {
			out, err := identityRunner.Do(ctx, identitydomain.IdempotencyKey{
				ContributorID: key.ContributorID, Method: key.Method, Route: key.Route, Key: key.Key,
			}, body, func(ctx context.Context, tx pgx.Tx) (int, []byte, error) {
				o, err := run(ctx)
				return o.StatusCode, o.Body, err
			})
			if err != nil {
				if errors.Is(err, identitydomain.ErrIdempotentConflict) {
					return communityapp.Outcome{}, communityapp.ErrConflict
				}
				return communityapp.Outcome{}, err
			}
			return communityapp.Outcome{StatusCode: out.StatusCode, Body: out.Response, Replayed: out.Replayed}, nil
		},
		EnqueueJob: func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
			_, err := platformjobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, time.Time{})
			return err
		},
		Store: communityStore,
	}
	// Support votes and structured reports (P06-T02). Same closure
	// rule: quota, identity and recompute enqueue arrive as narrow
	// functions; every accepted write enqueues consensus recomputation.
	votePorts := communityapp.VotePorts{
		Clock: time.Now,
		NewID: newUUID,
		OpenReportCase: func(ctx context.Context, tx pgx.Tx, observationID, reason, detail string) error {
			id, err := newUUID()
			if err != nil {
				return err
			}
			caseRecord, _, err := moderationdomain.NewCase(moderationdomain.CaseParams{
				ID: id, TargetType: moderationdomain.TargetObservation, TargetID: observationID,
				Priority: moderationdomain.PriorityP2, Reason: reason, Detail: detail, OpenedAt: time.Now(),
			})
			if err != nil {
				return err
			}
			_, _, err = moderationStore.OpenCaseTx(ctx, tx, caseRecord)
			return err
		},
		CheckQuota: func(ctx context.Context, subject, operation string) (time.Duration, error) {
			retryAfter, err := identityLimiter.Check(ctx, subject, operation)
			if err != nil {
				var denied *identityadapters.QuotaError
				if errors.As(err, &denied) {
					return denied.RetryAfter, &communityapp.QuotaDeniedError{RetryAfter: denied.RetryAfter}
				}
				return 0, err
			}
			return retryAfter, nil
		},
		CheckAccount: checkAccountGate,
		EnqueueJob: func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
			_, err := platformjobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, time.Time{})
			return err
		},
		Store: communityStore,
	}
	// Helpfulness votes (CS02): one active vote per account, contribution
	// and decision sequence through the owned atomic store; tallies stay
	// exact and never feed price confidence. Same account gate as votes.
	helpfulnessPorts := communityapp.HelpfulnessPorts{
		Clock:        time.Now,
		NewID:        newUUID,
		CheckAccount: checkAccountGate,
		CheckQuota: func(ctx context.Context, subject, operation string) (time.Duration, error) {
			retryAfter, err := identityLimiter.Check(ctx, subject, operation)
			if err != nil {
				var denied *identityadapters.QuotaError
				if errors.As(err, &denied) {
					return denied.RetryAfter, &communityapp.QuotaDeniedError{RetryAfter: denied.RetryAfter}
				}
				return 0, err
			}
			return retryAfter, nil
		},
		Store:   communityadapters.NewHelpfulnessStore(pool.Underlying()),
		Reviews: moderationStore,
	}
	communityhttp.Handler{
		PhotoCapture: func(ctx context.Context, caller communityapp.Caller, key string, intent communityapp.PhotoCaptureIntent, body []byte) (communityapp.PhotoCapture, bool, error) {
			return communityapp.AuthorizePhotoCapture(ctx, communityPorts, communityStore, caller, key, body, intent)
		},
		Authenticate: func(r *http.Request) (communityapp.Caller, error) {
			id, err := authVerifier.Verify(r.Context(), r)
			if err != nil {
				return communityapp.Caller{}, proofError(err)
			}
			token, err := identityRegistrar.AttributionToken(r.Context(), id.ContributorID)
			if err != nil {
				return communityapp.Caller{}, proofError(err)
			}
			return communityapp.Caller{
				ContributorID: id.ContributorID, Fingerprint: id.Fingerprint,
				KeyID: id.KeyID, Token: token,
			}, nil
		},
		Submit: func(ctx context.Context, caller communityapp.Caller, key string, dto communityapp.SubmitDTO, body []byte) (communityapp.SubmitResult, bool, error) {
			// Wire enums are not ANP source labels: the source-label parser
			// deliberately rejects GASOLINE_REGULAR. Validate the wire value
			// through its fixed unit without changing the submitted amount.
			product := kernel.Product(dto.Product)
			unit, err := product.Unit()
			if err != nil {
				return communityapp.SubmitResult{}, false, communitydomain.ErrUnknownProduct
			}
			if dto.Unit != string(unit) {
				return communityapp.SubmitResult{}, false, communitydomain.ErrUnitMismatch
			}
			if dto.ConditionKind != "" {
				var qualifier *string
				if dto.Qualifier != "" {
					qualifier = &dto.Qualifier
				}
				if _, err := kernel.ParseCondition(dto.ConditionKind, qualifier); err != nil {
					return communityapp.SubmitResult{}, false, communitydomain.ErrUnknownCondition
				}
			}
			res, err := communityapp.Submit(ctx, communityPorts, caller, http.MethodPost, "/v1/observations", key, body, dto)
			if err != nil {
				return communityapp.SubmitResult{}, false, err
			}
			return res, res.Replayed, nil
		},
		Status: func(ctx context.Context, caller communityapp.Caller, id string) (communityapp.StatusResult, error) {
			return communityapp.Status(ctx, communityPorts, caller, id)
		},
		History: func(ctx context.Context, caller communityapp.Caller, limit int, after time.Time, afterID string, hasCursor bool) ([]communityapp.HistoryItem, string, error) {
			return communityapp.History(ctx, communityPorts, caller, limit, after, afterID, hasCursor)
		},
		Confirm: func(ctx context.Context, caller communityapp.Caller, observationID string, dto communityapp.ConfirmDTO, _ []byte) (communityapp.ConfirmResult, error) {
			dto.ObservationID = observationID
			return communityapp.Confirm(ctx, votePorts, caller, dto)
		},
		Dispute: func(ctx context.Context, caller communityapp.Caller, observationID string, dto communityapp.DisputeDTO, _ []byte) (communityapp.DisputeResult, error) {
			dto.TargetObservationID = observationID
			return communityapp.Dispute(ctx, votePorts, caller, dto)
		},
		CastHelpfulness: func(ctx context.Context, caller communityapp.Caller, observationID string, dto communityapp.CastDTO) (communityapp.CastResult, error) {
			dto.ObservationID = observationID
			return communityapp.Cast(ctx, helpfulnessPorts, caller, dto)
		},
		RemoveHelpfulness: func(ctx context.Context, caller communityapp.Caller, observationID string, sequence int64) (communityapp.TallyResult, error) {
			if err := communityapp.Remove(ctx, helpfulnessPorts, caller, observationID, sequence); err != nil {
				return communityapp.TallyResult{}, err
			}
			return communityapp.TallyFor(ctx, helpfulnessPorts, caller, observationID, sequence)
		},
		HelpfulnessTally: func(ctx context.Context, caller communityapp.Caller, observationID string, sequence int64) (communityapp.TallyResult, error) {
			return communityapp.TallyFor(ctx, helpfulnessPorts, caller, observationID, sequence)
		},
		Secrets: cfg.CursorSecret,
	}.RegisterRoutes(router)
	// Owner-only training-consent endpoints (CS09C, B-BR-CS06). Same
	// proof-derived caller shape as community writes: the contributor
	// ID resolves server-side from the verified key, and the revision
	// orders decisions. Terms rotation invalidates old grants until a
	// fresh explicit grant lands; collection stays OFF until CS10/CS11.
	consentStore := privacyadapters.NewConsentStore(pool.Underlying())
	consentPorts := privacyapp.ConsentPorts{
		Clock: time.Now,
		Attribution: func(ctx context.Context, contributorID string) (string, error) {
			return identityRegistrar.AttributionToken(ctx, contributorID)
		},
		Store: consentStore,
		Terms: trainingTerms{digest: cfg.TrainingTermsDigest},
	}
	privacyhttp.Handler{
		Authenticate: func(r *http.Request) (privacyapp.Caller, error) {
			id, err := authVerifier.Verify(r.Context(), r)
			if err != nil {
				return privacyapp.Caller{}, proofError(err)
			}
			return privacyapp.Caller{ContributorID: id.ContributorID, KeyFingerprint: id.Fingerprint}, nil
		},
		GrantConsent: func(ctx context.Context, caller privacyapp.Caller, dto privacyapp.GrantDTO) (privacyapp.ConsentResult, error) {
			return privacyapp.GrantConsent(ctx, consentPorts, caller, dto)
		},
		RevokeConsent: func(ctx context.Context, caller privacyapp.Caller, dto privacyapp.RevokeDTO) (privacyapp.ConsentResult, error) {
			return privacyapp.RevokeConsent(ctx, consentPorts, caller, dto)
		},
		ReadConsent: func(ctx context.Context, caller privacyapp.Caller) (privacyapp.ConsentView, error) {
			return privacyapp.ReadConsent(ctx, consentPorts, caller)
		},
	}.RegisterRoutes(router)
	// Private upload reservation and owner status (P05-T04). The
	// presigned issuance arrives as a narrow port built here from the
	// configured storage identity; unset storage refuses explicitly
	// with 503 instead of misbehaving.
	uploadGateway := evidencehttp.NewUploadGateway(cfg.CursorSecret, "https://"+cfg.CanonicalHost, time.Now)
	uploadGateway.Claim = evidenceStore.ClaimUpload
	uploadGateway.Finish = evidenceStore.FinishUpload
	uploadGateway.Put = func(ctx context.Context, key, mime string, raw []byte) error {
		if cfg.R2 == nil {
			return evidenceapp.ErrStorageUnavailable
		}
		pre, err := evidencestorage.PresignPUT(evidencestorage.PresignInput{
			Endpoint: cfg.R2.Endpoint, Bucket: cfg.R2.Bucket, Key: key, Namespace: "q/",
			ContentType: mime, MaxBytes: int64(len(raw)), TTL: time.Minute, Region: cfg.R2.Region, Now: time.Now(),
		}, evidencestorage.Credentials{AccessKeyID: cfg.R2.AccessKeyID, SecretAccessKey: cfg.R2.SecretAccessKey})
		if err != nil {
			return err
		}
		return evidencestorage.Put(ctx, nil, pre.URL, mime, raw)
	}
	router.Put("/v1/uploads/{upload_id}/bytes", uploadGateway.ServeHTTP)
	evidencePorts := evidenceapp.Ports{
		Clock: time.Now,
		Enforcement: func(ctx context.Context) error {
			if cfg.R2 == nil {
				return evidenceapp.ErrStorageUnavailable
			}
			return evidenceStore.CheckIntake(ctx)
		},
		NewID: newUUID,
		NewKey: func() (string, error) {
			id, err := newUUID()
			if err != nil {
				return "", err
			}
			return "q/" + strings.ReplaceAll(id, "-", ""), nil
		},
		CheckQuota: func(ctx context.Context, subject, operation string) (time.Duration, error) {
			retryAfter, err := identityLimiter.Check(ctx, subject, operation)
			if err != nil {
				var denied *identityadapters.QuotaError
				if errors.As(err, &denied) {
					return denied.RetryAfter, &evidenceapp.QuotaDeniedError{RetryAfter: denied.RetryAfter}
				}
				return 0, err
			}
			return retryAfter, nil
		},
		AuthorizeUpload: func(ctx context.Context, session evidencedomain.Session) (string, map[string]string, time.Time, error) {
			if cfg.R2 == nil {
				return "", nil, time.Time{}, evidenceapp.ErrStorageUnavailable
			}
			return uploadGateway.Authorize(ctx, session)
		},
		Store: evidenceStore,
		ValidatePhotoCapture: func(ctx context.Context, caller evidenceapp.Caller, in evidenceapp.Intent) (time.Time, error) {
			receipt, err := communityapp.ValidatePhotoCaptureUse(ctx, communityStore,
				communityapp.Caller{ContributorID: caller.ContributorID, Token: caller.Token, KeyID: caller.KeyID},
				communityapp.PhotoCaptureUse{CaptureID: in.PhotoCaptureID, StationID: in.StationID, CapturedAt: in.CapturedAt}, time.Now(), cfg.DevelopmentPhotoPreviewUntil)
			if errors.Is(err, communityapp.ErrPhotoCaptureIneligible) {
				return time.Time{}, evidenceapp.ErrPhotoCaptureIneligible
			}
			return receipt.ExpiresAt, err
		},
		BindPhotoCapture: func(ctx context.Context, caller evidenceapp.Caller, in evidenceapp.Intent, session string, now time.Time) error {
			err := communityStore.BindPhotoCapture(ctx, in.PhotoCaptureID, caller.Token, caller.KeyID, session, in.CapturedAt, now)
			if errors.Is(err, communityapp.ErrPhotoCaptureIneligible) {
				return evidenceapp.ErrPhotoCaptureIneligible
			}
			return err
		},
	}
	evidenceComplete := evidenceapp.CompletePorts{
		Store: evidenceStore,
		EnqueueJob: func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
			_, err := platformjobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, time.Time{})
			return err
		},
	}
	evidencehttp.Handler{
		Authenticate: func(r *http.Request) (evidenceapp.Caller, error) {
			id, err := authVerifier.Verify(r.Context(), r)
			if err != nil {
				return evidenceapp.Caller{}, proofError(err)
			}
			token, err := identityRegistrar.AttributionToken(r.Context(), id.ContributorID)
			if err != nil {
				return evidenceapp.Caller{}, proofError(err)
			}
			return evidenceapp.Caller{ContributorID: id.ContributorID, Fingerprint: id.Fingerprint, KeyID: id.KeyID, Token: token}, nil
		},
		Reserve: func(ctx context.Context, caller evidenceapp.Caller, in evidenceapp.Intent, _ []byte) (evidenceapp.Result, error) {
			return evidenceapp.Reserve(ctx, evidencePorts, caller, in)
		},
		Complete: func(ctx context.Context, caller evidenceapp.Caller, id string) (evidenceapp.StatusView, error) {
			return evidenceapp.Complete(ctx, evidenceComplete, caller, id)
		},
		Status: func(ctx context.Context, caller evidenceapp.Caller, id string) (evidenceapp.StatusView, error) {
			return evidenceapp.Status(ctx, evidenceStore, caller, id)
		},
	}.RegisterRoutes(router)
	registerHelpdesk(router, cfg, helpdesk, accountService.ValidateAccess, clientSubject(clientIP))
	mountPrivateStorageRelay(router, cfg)
	if check != nil {
		if err := check(router); err != nil {
			return err
		}
	}
	var trafficHandler http.Handler = router
	if cfg.EnterpriseEnabled {
		trafficHandler = restoreGate.middleware(trafficHandler)
	}
	server, err := httpserver.New(httpserver.Options{
		Addr:               cfg.HTTPAddr,
		ReadTimeout:        httpserver.DefaultReadTimeout,
		ReadHeaderTimeout:  httpserver.DefaultReadHeaderTimeout,
		WriteTimeout:       httpserver.DefaultWriteTimeout,
		IdleTimeout:        httpserver.DefaultIdleTimeout,
		ShutdownTimeout:    cfg.ShutdownTimeout,
		ShutdownDrainDelay: cfg.ShutdownDrainDelay,
		MaxBodyBytes:       cfg.MaxBodyBytes,
		BodyLimit:          requestBodyLimit(cfg),
		RequestTimeout:     httpserver.DefaultRequestTimeout,
		LongLived:          isConversationStream,
		Deadline:           transferDeadline(cfg),
		Logger:             logger,
	}, trafficHandler)
	if err != nil {
		return err
	}
	logger.Info(context.Background(), "api.startup", "api serving")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if cfg.EnterpriseEnabled {
		go restoreGate.run(ctx, func(attempt context.Context) error {
			return enterprisesuite.RecoverTracking(attempt, enterprisesuite.Options{Enabled: true, Pool: pool.Underlying()})
		}, time.Second, func() {
			logger.Warn(ctx, "api.tracking-restore", "waiting for the tracking retention check before opening traffic")
		})
	}
	// Open conversation streams end first, so they never hold the drain.
	go func() {
		<-ctx.Done()
		stopForumStreams()
	}()
	// Private metrics listener (P08-T05): loopback-only by default,
	// disabled when ANPFUEL_METRICS_ADDR is empty. Never published by
	// the staging/production topologies.
	if cfg.MetricsAddr != "" {
		metricsServer := &http.Server{
			Addr:              cfg.MetricsAddr,
			Handler:           metricsReg.Handler(),
			ReadHeaderTimeout: httpserver.DefaultReadHeaderTimeout,
		}
		go func() {
			<-ctx.Done()
			shutdown, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
			defer cancel()
			_ = metricsServer.Shutdown(shutdown)
		}()
		go func() {
			if err := metricsServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error(context.Background(), "metrics.startup", "metrics listener failed", slog.String("error", err.Error()))
			}
		}()
	}
	// The usage counts get their last write after the drain, before the
	// deferred pool close.
	usageCtx, stopUsage := context.WithCancel(context.Background())
	usageDone := make(chan struct{})
	go func() {
		defer close(usageDone)
		usageRecorder.Run(usageCtx, time.Minute)
	}()
	if cfg.PublicCacheMegabytes > 0 {
		var after func() error
		if nearby != nil {
			after = nearby.Ready
		}
		go startup.run(ctx, after)
	}
	go readPressure.Run(ctx, primaryPool)
	answersDone := make(chan struct{})
	go func() {
		defer close(answersDone)
		moduleAnswers.Run(usageCtx, primaryPool, time.Minute, func(ctx context.Context, err error) {
			logger.Warn(ctx, "modules.samples-unavailable", "the answers by module will be stored later", slog.String("error", platformjobs.SafeError(err)))
		})
	}()
	go defense.run(ctx, primaryPool, rawPool)
	err = server.Run(ctx)
	stopUsage()
	<-usageDone
	<-answersDone
	return err
}
