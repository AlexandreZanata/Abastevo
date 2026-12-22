package main

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"time"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters"
	apihttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	identityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/http"
	roadcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func registerCommercialAPI(r chi.Router, pool *pgxpool.Pool, cfg config.Config, accounts *account.Service, trustedProxies []netip.Prefix, roads *roadcost.Service) error {
	c := cfg.CommercialAPI
	if !c.Enabled {
		return nil
	}
	verifier, err := domain.NewKeyVerifier(c.VerifierSecret, c.VerifierSecretNext)
	if err != nil {
		return errors.New("invalid commercial API verifier secret configuration")
	}
	authCache := adapters.NewAuthCache(2048, time.Duration(c.AuthCacheTTLSeconds)*time.Second, time.Now)
	respCache := adapters.NewResponseCache(c.CacheEntries, 32<<20, time.Duration(c.CacheTTLSeconds)*time.Second, time.Now)
	limiter := adapters.NewTokenBucket(8192, time.Now)

	var billing *adapters.BillingService
	if c.BillingMode != "" {
		offers := map[string]adapters.BillingOffer{
			domain.PlanStarter: {
				PlanCode: domain.PlanStarter, PriceCentavos: 9990,
				PriceID: c.Starter.PriceID, PaymentLinkID: c.Starter.PaymentLinkID, PaymentLinkURL: c.Starter.PaymentLinkURL,
			},
			domain.PlanBusiness: {
				PlanCode: domain.PlanBusiness, PriceCentavos: 29990,
				PriceID: c.Business.PriceID, PaymentLinkID: c.Business.PaymentLinkID, PaymentLinkURL: c.Business.PaymentLinkURL,
			},
			domain.PlanScale: {
				PlanCode: domain.PlanScale, PriceCentavos: 99990,
				PriceID: c.Scale.PriceID, PaymentLinkID: c.Scale.PaymentLinkID, PaymentLinkURL: c.Scale.PaymentLinkURL,
			},
		}
		billing, err = adapters.NewBillingService(pool, adapters.BillingConfig{
			Live:          c.BillingMode == "live",
			Sales:         c.Sales,
			WebhookSecret: c.StripeWebhookSecret,
			PortalURL:     c.StripePortalURL,
			Offers:        offers,
		}, authCache)
		if err != nil {
			return errors.New("invalid commercial API billing configuration")
		}
	}

	store := &adapters.Store{
		Pool:      pool,
		Verifier:  verifier,
		Billing:   billing,
		AuthCache: authCache,
		Now:       time.Now,
	}
	reader := &adapters.DataReader{
		Pool:  pool,
		Cache: respCache,
		Now:   time.Now,
	}
	if roads != nil {
		roads = roads.WithOwnSlots()
	}
	resolver := identityhttp.Resolver{TrustedProxies: trustedProxies}
	apihttp.DataHandler{
		Store:          store,
		Reader:         reader,
		Limiter:        limiter,
		SandboxLimiter: adapters.NewTokenBucket(8192, time.Now),
		CursorSecret:   cfg.CursorSecret,
		SandboxPerMin:  c.SandboxRatePerMin,
		Roads:          roads,
		ClientIP: func(req *http.Request) netip.Addr {
			if raw, err := resolver.ClientIP(req); err == nil {
				if addr, err := netip.ParseAddr(raw); err == nil {
					return addr.Unmap()
				}
			}
			return netip.Addr{}
		},
		Now: time.Now,
	}.RegisterRoutes(r)

	apihttp.DeveloperHandler{
		Store:             store,
		Billing:           billing,
		PortalOrigin:      c.PortalOrigin,
		FreeSignupEnabled: c.FreeSignupEnabled,
		Limiter:           adapters.NewTokenBucket(8192, time.Now),
		Validate:          sessionOwner(accounts.ValidateAccess),
		Logout: func(ctx context.Context, family string) error {
			return accounts.Store.RevokeFamily(ctx, family, time.Now().Unix())
		},
	}.RegisterRoutes(r)
	return nil
}
