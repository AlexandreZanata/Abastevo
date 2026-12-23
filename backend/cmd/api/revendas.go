package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	proposals "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendas/adapters"
	web "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendas/adapters/http"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendasbilling/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func registerRevendas(r chi.Router, pool *pgxpool.Pool, c config.RevendasConfig, accounts *account.Service) error {
	store := proposals.Store{Pool: pool, Live: c.Mode == "live"}
	handler := web.Handler{Store: store, Sales: c.Sales, Validate: sessionOwner(accounts.ValidateAccess), Logout: func(ctx context.Context, family string) error {
		return accounts.Store.RevokeFamily(ctx, family, time.Now().Unix())
	}}
	var hook http.HandlerFunc = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }
	if c.Mode != "" {
		b, err := billing.New(pool, billing.Config{
			Live: store.Live, Sales: c.Sales, PriceID: c.PriceID, PaymentLinkID: c.PaymentLinkID, PaymentLinkURL: c.PaymentLinkURL,
			PortalURL: c.PortalURL, WebhookSecret: c.WebhookSecret,
		})
		if err != nil {
			return errors.New("invalid Revendas subscription configuration")
		}
		hook = b.Webhook
		handler.Billing = b
		handler.Store.Billing = b
		exit := accounts.RequestBillingExit
		if exit == nil {
			return errors.New("account billing exit unavailable")
		}
		accounts.RequestBillingExit = func(ctx context.Context, id string) error {
			if err := b.Close(ctx, id); err != nil {
				if errors.Is(err, billing.ErrConflict) {
					return accountdomain.ErrRevendasRenewal
				}
				return err
			}
			return exit(ctx, id)
		}
	}
	handler.RegisterRoutes(r)
	r.Post("/v1/revendas/webhook", hook)
	return nil
}
