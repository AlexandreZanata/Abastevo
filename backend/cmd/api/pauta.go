package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	editorial "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/adapters"
	web "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/application"
	affiliates "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/adapters"
	referral "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/adapters/http"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautabilling/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func registerPauta(r chi.Router, pool *pgxpool.Pool, c config.PautaConfig, accounts *account.Service) error {
	const origin = "https://abastevo.com.br"
	partner := affiliates.Store{Enabled: c.Affiliates, CookieKey: c.CookieKey}
	referral.Referral{Store: partner, Origin: origin}.RegisterRoutes(r)
	store := editorial.Store{Pool: pool, Live: c.Mode == "live"}
	service := &app.Service{Store: store, Now: time.Now, Sales: c.Sales, Affiliates: c.Affiliates}
	handler := web.Handler{Service: service, Origin: origin, Validate: sessionOwner(accounts.ValidateAccess), Logout: func(ctx context.Context, family string) error {
		return accounts.Store.RevokeFamily(ctx, family, time.Now().Unix())
	}}
	handler.RegisterRoutes(r)
	var hook http.HandlerFunc = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }
	if c.Mode != "" {
		b, err := billing.New(pool, billing.Config{
			Live: store.Live, Sales: c.Sales, PriceID: c.PriceID, PaymentLinkID: c.PaymentLinkID, PaymentLinkURL: c.PaymentLinkURL,
			PortalURL: c.PortalURL, WebhookSecret: c.WebhookSecret,
		}, partner)
		if err != nil {
			return errors.New("invalid Pauta subscription configuration")
		}
		hook = b.Webhook
		service.Billing = b
		exit := accounts.RequestBillingExit
		if exit == nil {
			return errors.New("account billing exit unavailable")
		}
		accounts.RequestBillingExit = func(ctx context.Context, id string) error {
			if err := b.Close(ctx, id); err != nil {
				if errors.Is(err, billing.ErrConflict) {
					return accountdomain.ErrPautaRenewal
				}
				return err
			}
			return exit(ctx, id)
		}
	}
	r.Post("/v1/pauta/webhook", hook)
	return nil
}
