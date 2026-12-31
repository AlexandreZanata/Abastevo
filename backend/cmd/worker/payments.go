package main

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	orgbilling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/adapters"
	orgcapability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	payadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/adapters"
	payjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/adapters/jobs"
	paymentsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/application"
	paydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
)

const (
	// payWorkerConsentVersion mirrors the Pix Automático consent text.
	payWorkerConsentVersion = "consent-v1"
	// payWorkerMandateMonths is the default mandate window.
	payWorkerMandateMonths = 12
	// payWorkerLease bounds one provider write attempt.
	payWorkerLease = time.Minute
)

func payWorkerStripeEnv(mode string) paydomain.Environment {
	if mode == "live" {
		return paydomain.EnvironmentProduction
	}
	return paydomain.EnvironmentTest
}

func payWorkerAsaasEnv(mode string) paydomain.Environment {
	if mode == "production" {
		return paydomain.EnvironmentProduction
	}
	return paydomain.EnvironmentTest
}

// composePaymentInbox builds the PAY-19 worker runtime: the same durable
// store and provider-gated verifiers as the API, drained through one serial
// payment-inbox slot isolated from safety and map workloads. Unconfigured
// providers stay nil so pending events are preserved, never dropped.
func composePaymentInbox(cfg config.Config, pool *pgxpool.Pool, clock func() time.Time) payjobs.Handler {
	if clock == nil {
		clock = time.Now
	}
	store := payadapters.NewStore(pool)
	payments := cfg.Payments
	catalog := payments.PersonalCatalog()
	preflight := payments.Preflight()
	router := &payjobs.Router{Store: store}
	mux := payadapters.SettlementMux{}
	dispute := &paymentsapp.DisputeService{Store: store, Clock: clock}
	settlement := &paymentsapp.SettlementService{Store: store, Catalog: catalog}
	router.Settlement = settlement

	var companyBilling *orgbilling.BillingIntake
	var companyRefund orgbilling.CompanyRefund
	if cfg.EnterpriseEnabled && cfg.EnterpriseBillingEnabled {
		capabilities, err := orgcapability.NewCatalog(enterprisesuite.CapabilityCodes())
		if err == nil {
			companyBilling = &orgbilling.BillingIntake{
				Pool: pool, Ledger: orgbilling.SubscriptionLedger{Capabilities: capabilities}, Now: clock,
			}
		}
	}

	if companyBilling != nil {
		dispute.Company = companyBilling
		companyRefund.Intake, companyRefund.Inbox = *companyBilling, store
		router.Refund = &companyRefund
	}
	if preflight.Stripe.MaintenanceReady {
		env := payWorkerStripeEnv(payments.Stripe.Mode)
		stripe := payadapters.NewStripeProvider(payments.Stripe.SecretKey, env, nil)
		stripe.Merchant = payments.Stripe.MerchantID
		mux.Stripe = stripe
		dispute.Stripe = stripe
		if companyBilling != nil {
			companyRefund.Stripe = stripe
			router.Settlement = orgbilling.StripeSettlement{
				Resources: stripe, Personal: settlement, Inbox: store, Merchant: stripe.Merchant, Environment: env,
				Record: companyBilling,
			}
		}
		router.Lifecycle = &paymentsapp.LifecycleService{Store: store, Verifier: stripe}
		router.Channels = append(router.Channels, payjobs.Channel{
			Provider: paydomain.ProviderStripe, Environment: env,
			Merchant: payments.Stripe.MerchantID,
		})
	}
	if preflight.PixManual.MaintenanceReady {
		env := payWorkerAsaasEnv(payments.Asaas.Mode)
		asaas := payadapters.NewAsaasProvider(payments.Asaas.APIKey, env, nil)
		mux.Asaas = asaas
		dispute.Asaas = asaas
		if companyBilling != nil {
			companyRefund.Asaas = asaas
			router.Settlement = orgbilling.AsaasSettlement{
				Resources: asaas, Bindings: companyBilling, Record: companyBilling, Personal: router.Settlement, Inbox: store,
				Merchant: payments.Asaas.MerchantID, Environment: env, AutomaticAllowed: preflight.PixAutomatic.MaintenanceReady,
			}
		}
		router.Cycles = &paymentsapp.PixAutoCycleService{
			Store: store, Provider: asaas, Settlements: settlement, Clock: clock,
			Config: paymentsapp.PixAutoConfig{
				Environment: env, MerchantID: payments.Asaas.MerchantID,
				CatalogVersion: catalog.Version, ConsentVersion: payWorkerConsentVersion,
				MandateMonths: payWorkerMandateMonths, LeaseTTL: payWorkerLease,
			},
		}
		router.Channels = append(router.Channels, payjobs.Channel{
			Provider: paydomain.ProviderAsaas, Environment: env,
			Merchant: payments.Asaas.MerchantID,
		})
	}
	// The mux is complete only after both provider gates: bind it last so
	// no configured provider is dropped from settlement verification.
	settlement.Verifier = mux
	// Dispute stays composed even with zero configured channels: its fan-out
	// fails closed per provider and the drain over no channels is a no-op.
	router.Dispute = dispute
	return payjobs.Handler{Router: router}
}

// composeBillingExits builds the job that ends the renewals that somebody asked to
// end (B-BR-PAY-19). It has the providers of the inbox and never sells anything.
func composeBillingExits(cfg config.Config, pool *pgxpool.Pool, clock func() time.Time) payjobs.BillingExitHandler {
	payments, preflight := cfg.Payments, cfg.Payments.Preflight()
	exits := &paymentsapp.BillingExitService{Store: payadapters.NewStore(pool), Clock: clock, WorkerID: "worker-payments", LeaseTTL: payWorkerLease}
	handler := payjobs.BillingExitHandler{Exits: exits}
	if preflight.Stripe.MaintenanceReady {
		env := payWorkerStripeEnv(payments.Stripe.Mode)
		stripe := payadapters.NewStripeProvider(payments.Stripe.SecretKey, env, nil)
		stripe.Merchant = payments.Stripe.MerchantID
		exits.Stripe = stripe
		handler.Channels = append(handler.Channels, payjobs.Channel{
			Provider: paydomain.ProviderStripe, Environment: env, Merchant: payments.Stripe.MerchantID,
		})
	}
	if preflight.PixManual.MaintenanceReady {
		env := payWorkerAsaasEnv(payments.Asaas.Mode)
		exits.PixAuto = &paymentsapp.PixAutoService{
			Provider: payadapters.NewAsaasProvider(payments.Asaas.APIKey, env, nil),
			Config:   paymentsapp.PixAutoConfig{Environment: env, MerchantID: payments.Asaas.MerchantID},
		}
		handler.Channels = append(handler.Channels, payjobs.Channel{
			Provider: paydomain.ProviderAsaas, Environment: env, Merchant: payments.Asaas.MerchantID,
		})
	}
	return handler
}
