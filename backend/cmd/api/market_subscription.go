package main

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"time"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/adapters"
	web "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/clientbudget"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func withMarketQuery(r *http.Request, canonicalJSON []byte) *http.Request {
	return web.WithQuery(r, canonicalJSON)
}

func registerMarketPro(r chi.Router, pool *pgxpool.Pool, c config.MarketProConfig, accounts *account.Service, key []byte, trusted []netip.Prefix) (func(http.Handler) http.Handler, error) {
	requests, err := clientbudget.New(pool, key, trusted, "market-insight.v1", 120, time.Minute)
	if err != nil {
		return nil, err
	}
	payments, err := clientbudget.New(pool, key, trusted, "market-portal.v1", 60, time.Hour)
	if err != nil {
		return nil, err
	}
	service := billing.New(pool, billing.Config{Live: c.Mode == "live", Sales: c.Sales, PriceID: c.PriceID, PortalConfigID: c.PortalConfigID, SecretKey: c.SecretKey, WebhookSecret: c.WebhookSecret})
	h := web.Handler{Sales: c.Sales, AnalysisBudget: requests.Spend, PaymentBudget: payments.Spend, Service: service, Validate: sessionOwner(accounts.ValidateAccess), Logout: func(ctx context.Context, family string) error {
		return accounts.Store.RevokeFamily(ctx, family, time.Now().Unix())
	}}
	h.RegisterRoutes(r)
	exit := accounts.RequestBillingExit
	if exit == nil {
		return nil, errors.New("account billing exit unavailable")
	}
	accounts.RequestBillingExit = func(ctx context.Context, id string) error {
		if err := service.Close(ctx, id); err != nil {
			if errors.Is(err, domain.ErrConflict) {
				return accountdomain.ErrMarketRenewal
			}
			return err
		}
		return exit(ctx, id)
	}
	return h.Guard, nil
}
