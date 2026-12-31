package main

import (
	"context"
	"net/netip"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	defensehttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters/http"
	entitlementadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/adapters"
	identityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// adminNetworksMissing reports a panel that has a key and stays closed: outside
// development the networks that may reach it have to be stated (B-BR-ADM-08).
func adminNetworksMissing(cfg config.Config) bool {
	return len(cfg.AdminKeyHashes) > 0 && cfg.Env != config.EnvDevelopment && len(cfg.AdminAllowedCIDRs) == 0
}

// newAdminHandler composes the administrative surface only when at least one
// key hash is configured and its networks are known. The trusted-proxy resolver
// is reused through a narrow closure so the admin module never imports identity
// adapters.
func newAdminHandler(cfg config.Config, pool *pgxpool.Pool, trusted []netip.Prefix) (*adminhttp.Handler, bool) {
	if len(cfg.AdminKeyHashes) == 0 || adminNetworksMissing(cfg) {
		return nil, false
	}
	keys := make([]admindomain.ConfiguredKey, 0, len(cfg.AdminKeyHashes))
	for _, hash := range cfg.AdminKeyHashes {
		keys = append(keys, admindomain.ConfiguredKey{Hash: hash, Fingerprint: admindomain.Fingerprint(hash)})
	}
	resolver := identityhttp.Resolver{TrustedProxies: trusted}
	adminStore := adapters.NewStore(pool)
	service := &adminapp.Service{
		Store: adminStore, Team: adminStore, Grants: entitlementadapters.NewStore(pool),
		Keys: keys, Clock: time.Now, NewID: newUUID,
	}
	// Without its key the second factor does not exist (B-BR-BO-60). The key
	// length was checked when the configuration loaded.
	if sealer, err := admindomain.NewSecretSealer(cfg.AdminTOTPKey); err == nil {
		adminStore.Sealer, service.Factors = sealer, adminStore
	}
	handler := &adminhttp.Handler{
		Service:      service,
		Origin:       cfg.AdminOrigin,
		AllowedCIDRs: cfg.AdminAllowedCIDRs,
		ClientIP:     resolver.ClientIP,
		CursorSecret: cfg.CursorSecret,
		CodeAsked:    defensehttp.CodeAsked,
	}
	return handler, true
}

// adminFailed records why the panel could not answer: a class, never the text
// of the error.
func adminFailed(logger *telemetry.Logger) func(context.Context, adminhttp.Failure) {
	return func(ctx context.Context, f adminhttp.Failure) {
		logger.Warn(ctx, "admin.failed", "the panel could not answer", "method", f.Method, "route", f.Route, "cause", f.Cause)
	}
}

func registerAdminRoutes(r chi.Router, cfg config.Config, pool *pgxpool.Pool, trusted []netip.Prefix) bool {
	handler, ok := newAdminHandler(cfg, pool, trusted)
	if !ok {
		return false
	}
	handler.RegisterRoutes(r)
	return true
}
