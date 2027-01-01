package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters"
	defensehttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters/local"
	defenseapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/application"
	defensedomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpserver"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/metrics"
)

// activeDefense is the defence of this process (ADR-036). It is nil while the
// configuration keeps it off, and every method accepts that.
type activeDefense struct {
	engine *defensedomain.Engine
	guard  *defensehttp.Guard
	watch  *defenseapp.Watch
	log    *telemetry.Logger
}

// defenseCycle is shorter in the integration tests.
var defenseCycle = defenseapp.CycleEvery

// newActiveDefense never fails the start: a wrong policy leaves the defence
// off and says so in the log (B-BR-DEF-10).
func newActiveDefense(cfg config.Defense, log *telemetry.Logger, client func(*http.Request) (string, error), region func(string) string) *activeDefense {
	if cfg.Problem != "" {
		log.Error(context.Background(), "defense.configuration", "the defence stays off", slog.String("error", cfg.Problem))
	}
	ceiling, _ := defensedomain.ParseMode(cfg.Mode)
	if ceiling == defensedomain.Off {
		return nil
	}
	policy, err := defensedomain.ParsePolicy(cfg.Policy)
	exempt, exemptErr := defensedomain.ParseExemptions(cfg.Exempt)
	if err := errors.Join(err, exemptErr); err != nil {
		log.Error(context.Background(), "defense.configuration", "the defence stays off", slog.String("error", err.Error()))
		return nil
	}
	instance, err := jobs.NewUUIDv4()
	if err != nil {
		log.Error(context.Background(), "defense.configuration", "the defence stays off", slog.String("error", "no random identifier"))
		return nil
	}
	random := func() string {
		id, err := jobs.NewUUIDv4()
		if err != nil {
			panic(err) // no names, no records: the guard turns the defence off
		}
		return id
	}
	engine := defensedomain.NewEngine(policy, random, func() string { return random()[:8] })
	d := &activeDefense{engine: engine, log: log}
	d.watch = &defenseapp.Watch{Engine: engine, Ceiling: ceiling, Instance: instance, Started: time.Now(), Now: time.Now, Every: defenseCycle, Log: defenseLog(log)}
	d.guard = defensehttp.NewGuard(defensehttp.Guard{Engine: engine, Classify: defenseKind, Client: client, Region: region, Exemptions: exempt, Now: time.Now, Failed: d.watch.Failed})
	return d
}

func defenseLog(log *telemetry.Logger) func(context.Context, slog.Level, string, string, ...slog.Attr) {
	return func(ctx context.Context, level slog.Level, event, message string, attrs ...slog.Attr) {
		args := make([]any, 0, len(attrs))
		for _, a := range attrs {
			args = append(args, a)
		}
		switch {
		case level >= slog.LevelError:
			log.Error(ctx, event, message, args...)
		case level >= slog.LevelWarn:
			log.Warn(ctx, event, message, args...)
		default:
			log.Info(ctx, event, message, args...)
		}
	}
}

func (d *activeDefense) middleware(next http.Handler) http.Handler {
	if d == nil {
		return next
	}
	return d.guard.Middleware(next)
}

// accountMade counts the accounts that the entry with a provider makes.
func (d *activeDefense) accountMade(r *http.Request) {
	if d != nil {
		d.guard.AccountMade(r)
	}
}

// measure adds the private metrics. They also tell what happens while the
// database is away.
func (d *activeDefense) measure(reg *metrics.Registry) error {
	if d == nil {
		return nil
	}
	for name, gauge := range map[string]struct {
		help string
		read func() float64
	}{
		"defense_mode":              {"Mode in force: 0 off, 1 observe, 2 suggest, 3 act.", func() float64 { return float64(d.engine.Mode()) }},
		"defense_contained_clients": {"Clients that are slowed down now.", func() float64 { return float64(len(d.engine.Snapshot(time.Now()).Holds)) }},
		"defense_open_incidents":    {"Incidents open in this process.", func() float64 { return float64(d.engine.Snapshot(time.Now()).OpenHere) }},
	} {
		if _, err := reg.GaugeFunc(name, gauge.help, gauge.read); err != nil {
			return err
		}
	}
	return nil
}

// run follows the choice of the owner until ctx ends. primary takes every
// write of both servers; own is the database of this server.
func (d *activeDefense) run(ctx context.Context, primary, own *pgxpool.Pool) {
	if d == nil {
		return
	}
	d.watch.Store = adapters.Store{Pool: primary}
	server := "primary"
	d.watch.Server = func(ctx context.Context) string {
		// The roles can change while the process runs; without an answer the
		// last one stays.
		if standby, err := (adapters.Store{Pool: own}).Standby(ctx); err == nil {
			server = map[bool]string{true: "follower", false: "primary"}[standby]
		}
		return server
	}
	go func() {
		if err := (local.Server{Watch: d.watch, Engine: d.engine, Now: time.Now}).Run(ctx, local.Path()); err != nil {
			d.log.Error(ctx, "defense.command", "the local command does not work", slog.String("error", err.Error()))
		}
	}()
	d.watch.Run(ctx)
}

// registerAdmin mounts the area Defesa of the backoffice, also while the
// defence is off: it then shows why.
func (d *activeDefense) registerAdmin(router chi.Router, cfg config.Defense, pool *pgxpool.Pool, surface *adminhttp.Handler) {
	ceiling, _ := defensedomain.ParseMode(cfg.Mode)
	defensehttp.Admin{Admin: surface, Store: adapters.Store{Pool: pool}, Ceiling: ceiling, Ready: d != nil}.RegisterRoutes(router)
}

func (d *activeDefense) pending(pool *pgxpool.Pool) adminhttp.PendingWork {
	return adminhttp.PendingWork{Area: "defense", Need: admindomain.OwnerOnly, Count: adapters.Store{Pool: pool}.OpenIncidents}
}

// Routes that prove an identity, and the ones that send an e-mail or make an
// account (B-BR-DEF-05). The renewal of a session and the challenge of a signed
// request are not here: every installed app needs them.
var defenseRoutes = map[string]defensehttp.Kind{
	"/v1/accounts/keys/login":             defensehttp.Proof,
	"/v1/accounts/recovery":               defensehttp.Proof,
	"/v1/accounts/providers/login":        defensehttp.Proof,
	"/v1/accounts/email/consume":          defensehttp.Proof,
	"/v1/org-access/session/login":        defensehttp.Proof,
	"/v1/org-access/invitations/preview":  defensehttp.Proof,
	"/v1/org-access/invitations/accept":   defensehttp.Proof,
	"/v1/org-access/invitations/decline":  defensehttp.Proof,
	"/v1/helpdesk/web-sessions":           defensehttp.Proof,
	"/v1/accounts/email/codes":            defensehttp.Code,
	"/v1/accounts/keys/signup":            defensehttp.CodeSignUp,
	"/v1/accounts/keys":                   defensehttp.SignUp,
	"/v1/contributors":                    defensehttp.SignUp,
	"/v1/premium/provider-notifications":  defensehttp.Webhook,
	"/v1/premium/app-store-notifications": defensehttp.Webhook,
	"/v1/admin/session":                   defensehttp.Entry,
	"/v1/admin/team/accept":               defensehttp.Entry,

	// Frequent posts that need no proof and change nothing of value.
	"/v1/reports/verify":            defensehttp.Record,
	"/v1/usage/web":                 defensehttp.Watched,
	"/v1/identity/challenges":       defensehttp.Watched,
	"/v1/accounts/sessions/refresh": defensehttp.Watched,
}

// defenseKind says what a request is for. A new anonymous read counts as one
// without an entry here; TestDefenseKnowsEveryRoute lists the rest.
func defenseKind(method, path string) defensehttp.Kind {
	switch {
	case strings.HasPrefix(path, "/health/"), method == http.MethodOptions:
		return defensehttp.Ignored
	case path == "/v1/premium/ad-rewards/verify", method == http.MethodPost && strings.HasSuffix(path, "/webhook"):
		return defensehttp.Webhook
	case method == http.MethodPost && defenseRoutes[path] != defensehttp.Ignored:
		return defenseRoutes[path]
	case !strings.HasPrefix(path, "/v1/"), strings.HasPrefix(path, "/v1/admin/"), strings.HasPrefix(path, "/v1/orgs/"), strings.HasPrefix(path, "/v1/org-access/"),
		// The commercial and Fiscal integrations have separate keys and quotas.
		strings.HasPrefix(path, "/v1/data/"), strings.HasPrefix(path, "/v1/developer/"), httpserver.IsFiscalMachinePath(path):
		return defensehttp.Watched
	case method != http.MethodGet && method != http.MethodHead:
		return defensehttp.Write
	}
	switch {
	// Reads of an owner or by a signed address, and the live stream, which has
	// limits of its own.
	case path == "/v1/contributors/me/observations", path == "/v1/privacy/training-consent", strings.HasPrefix(path, "/v1/uploads/"),
		strings.HasPrefix(path, "/v1/helpdesk/"), strings.HasPrefix(path, "/v1/observations/") && !strings.HasSuffix(path, "/helpfulness"),
		strings.HasSuffix(path, "/stream"):
		return defensehttp.Watched
	case path == "/v1/stations/nearby", path == "/v1/community/drivers/ranking", path == "/v1/community/drivers/monthly":
		return defensehttp.Read // lists
	case strings.HasPrefix(path, "/v1/stations/"), strings.HasPrefix(path, "/v1/charging/places/"), strings.HasPrefix(path, "/v1/community/drivers/"):
		return defensehttp.Record
	}
	return defensehttp.Read
}
