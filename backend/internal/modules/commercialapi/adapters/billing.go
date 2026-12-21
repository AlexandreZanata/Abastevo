package adapters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

const (
	checkoutPrefix = "abvapi_"
	stripeTol      = 5 * time.Minute
)

type BillingOffer struct {
	PlanCode       string
	PriceCentavos  int64
	PriceID        string
	PaymentLinkID  string
	PaymentLinkURL string
}

type BillingConfig struct {
	Live          bool
	Sales         bool
	WebhookSecret string
	PortalURL     string
	Offers        map[string]BillingOffer
}

// BillingService manages zero-API-key-in-pod Stripe Payment Links and signed
// webhook reconciliation across Starter, Business and Scale (modeled on revendasbilling).
type BillingService struct {
	pool      *pgxpool.Pool
	cfg       BillingConfig
	authCache *AuthCache
	now       func() time.Time
}

func validStripeRef(id, prefix string) bool {
	if !strings.HasPrefix(id, prefix) || len(id) <= len(prefix) || len(id) > 255 {
		return false
	}
	for _, r := range id[len(prefix):] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_') {
			return false
		}
	}
	return true
}

func validStripeHosted(raw, host, path string, live bool) bool {
	u, err := url.Parse(raw)
	return err == nil && raw == "https://"+host+u.Path && validStripeRef(u.Path, path) &&
		strings.HasPrefix(u.Path, path+"test_") != live
}

func NewBillingService(pool *pgxpool.Pool, cfg BillingConfig, cache *AuthCache) (*BillingService, error) {
	if pool == nil || !strings.HasPrefix(cfg.WebhookSecret, "whsec_") || len(cfg.WebhookSecret) < 20 ||
		!validStripeHosted(cfg.PortalURL, "billing.stripe.com", "/p/login/", cfg.Live) {
		return nil, ErrUnavailable
	}
	for _, code := range []string{domain.PlanStarter, domain.PlanBusiness, domain.PlanScale} {
		offer, ok := cfg.Offers[code]
		plan, err := domain.LookupPlan(code)
		if !ok || err != nil || offer.PriceCentavos != plan.PriceCentavos ||
			!validStripeRef(offer.PriceID, "price_") || !validStripeRef(offer.PaymentLinkID, "plink_") ||
			!validStripeHosted(offer.PaymentLinkURL, "buy.stripe.com", "/", cfg.Live) {
			return nil, ErrUnavailable
		}
	}
	return &BillingService{pool: pool, cfg: cfg, authCache: cache, now: time.Now}, nil
}

func (b *BillingService) SalesEnabled() bool { return b != nil && b.cfg.Sales }

func (b *BillingService) offerByPrice(priceID string) (BillingOffer, bool) {
	for _, o := range b.cfg.Offers {
		if o.PriceID == priceID {
			return o, true
		}
	}
	return BillingOffer{}, false
}

func hashID(kind, id string) []byte {
	sum := sha256.Sum256([]byte("abastevo.commercial-api.stripe." + kind + ":" + id))
	return sum[:]
}

func (b *BillingService) StatusByWorkspace(ctx context.Context, workspaceID string) (domain.AccessStatus, error) {
	wsID, err := parseUUID(workspaceID)
	if err != nil {
		return domain.AccessStatus{}, err
	}
	var cID pgtype.UUID
	var subDigest, custDigest []byte
	var planCode, priceID string
	err = b.pool.QueryRow(ctx, `
		SELECT id, plan_code, price_id, subscription_digest, customer_digest
		FROM commercial_api_checkouts
		WHERE workspace_id = $1 AND live = $2 AND NOT archived
	`, wsID, b.cfg.Live).Scan(&cID, &planCode, &priceID, &subDigest, &custDigest)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AccessStatus{PlanCode: domain.PlanDeveloper, State: "none"}, nil
	}
	if err != nil {
		return domain.AccessStatus{}, ErrUnavailable
	}
	if len(subDigest) == 0 {
		return domain.AccessStatus{PlanCode: domain.PlanDeveloper, State: "pending"}, nil
	}
	var state string
	var cancelling bool
	err = b.pool.QueryRow(ctx, `
		SELECT state, cancelling
		FROM commercial_api_contracts
		WHERE subscription_digest = $1 AND customer_digest = $2 AND price_id = $3
	`, subDigest, custDigest, priceID).Scan(&state, &cancelling)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AccessStatus{PlanCode: domain.PlanDeveloper, State: "processing", CanManage: true}, nil
	}
	if err != nil {
		return domain.AccessStatus{}, ErrUnavailable
	}
	var start, end pgtype.Timestamptz
	var amount, refunded int64
	err = b.pool.QueryRow(ctx, `
		SELECT i.starts_at, i.ends_at, t.amount, t.refunded
		FROM commercial_api_paid_terms t
		JOIN commercial_api_invoices i ON i.invoice_digest = t.invoice_digest
		WHERE t.checkout_id = $1
		ORDER BY i.ends_at DESC
		LIMIT 1
	`, cID).Scan(&start, &end, &amount, &refunded)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return domain.AccessStatus{}, ErrUnavailable
	}
	return domain.SubscriptionAccess(state, planCode, true, cancelling, start.Time.UTC(), end.Time.UTC(), refunded, amount, b.now().UTC()), nil
}

// Checkout reserves one scoped Stripe Payment Link URL for the workspace.
func (b *BillingService) Checkout(ctx context.Context, workspaceID, accountID, planCode string) (string, error) {
	if !b.cfg.Sales {
		return "", ErrUnavailable
	}
	offer, ok := b.cfg.Offers[planCode]
	if !ok {
		return "", ErrBillingConflict
	}
	wsID, err := parseUUID(workspaceID)
	if err != nil {
		return "", err
	}
	accID, err := parseUUID(accountID)
	if err != nil {
		return "", err
	}
	tx, err := b.pool.Begin(ctx)
	if err != nil {
		return "", ErrUnavailable
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Serialize checkout reservation per workspace.
	if _, err := tx.Exec(ctx, `SELECT id FROM commercial_api_workspaces WHERE id = $1 AND account_id = $2 FOR UPDATE`, wsID, accID); err != nil {
		return "", ErrUnavailable
	}
	var cID pgtype.UUID
	var existingPlan, existingPrice, existingLink string
	var subDigest, custDigest []byte
	err = tx.QueryRow(ctx, `
		SELECT id, plan_code, price_id, payment_link, subscription_digest, customer_digest
		FROM commercial_api_checkouts
		WHERE workspace_id = $1 AND live = $2 AND NOT archived
	`, wsID, b.cfg.Live).Scan(&cID, &existingPlan, &existingPrice, &existingLink, &subDigest, &custDigest)
	if err == nil {
		if len(subDigest) == 0 && existingPlan == planCode && existingPrice == offer.PriceID && existingLink == offer.PaymentLinkID {
			return offer.PaymentLinkURL + "?client_reference_id=" + checkoutPrefix + cID.String(), nil
		}
		if len(subDigest) > 0 {
			st, sErr := b.statusFromTx(ctx, tx, cID, existingPlan, existingPrice, subDigest, custDigest)
			if sErr != nil {
				return "", sErr
			}
			if st.Active || st.State != "cancelled" {
				return "", ErrBillingConflict
			}
			if _, err := tx.Exec(ctx, `UPDATE commercial_api_checkouts SET archived = true WHERE id = $1`, cID); err != nil {
				return "", ErrUnavailable
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE commercial_api_checkouts SET archived = true WHERE id = $1`, cID); err != nil {
				return "", ErrUnavailable
			}
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", ErrUnavailable
	}

	var newID pgtype.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO commercial_api_checkouts (workspace_id, account_id, live, plan_code, price_id, payment_link)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id
	`, wsID, accID, b.cfg.Live, planCode, offer.PriceID, offer.PaymentLinkID).Scan(&newID); err != nil {
		return "", ErrUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return "", ErrUnavailable
	}
	return offer.PaymentLinkURL + "?client_reference_id=" + checkoutPrefix + newID.String(), nil
}

func (b *BillingService) Portal(ctx context.Context, workspaceID string) (string, error) {
	st, err := b.StatusByWorkspace(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	if !st.CanManage {
		return "", ErrBillingConflict
	}
	return b.cfg.PortalURL, nil
}

func stripeTimestampFresh(header string, now int64) bool {
	var found bool
	for field := range strings.SplitSeq(header, ",") {
		if value, ok := strings.CutPrefix(field, "t="); ok {
			n, err := strconv.ParseInt(value, 10, 64)
			if found || err != nil || n < now-int64(stripeTol/time.Second) || n > now+int64(stripeTol/time.Second) {
				return false
			}
			found = true
		}
	}
	return found
}

// Webhook verifies Stripe signatures and reconciles scoped commercial_api events idempotently.
func (b *BillingService) Webhook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	sigs := r.Header.Values("Stripe-Signature")
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" || len(sigs) != 1 || len(sigs[0]) > 4096 || !stripeTimestampFresh(sigs[0], b.now().Unix()) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	raw, err := httpapi.ReadBody(r, 1<<20)
	if errors.Is(err, httpapi.ErrBodyTooLarge) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	event, err := webhook.ConstructEventWithOptions(raw, sigs[0], b.cfg.WebhookSecret, webhook.ConstructEventOptions{
		Tolerance: stripeTol,
	})
	if err != nil || event.APIVersion != stripe.APIVersion || !validStripeRef(event.ID, "evt_") || event.Data == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if event.Livemode != b.cfg.Live {
		w.WriteHeader(http.StatusOK)
		return
	}
	if err := b.ingestEvent(r.Context(), event, raw); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (b *BillingService) ingestEvent(ctx context.Context, event stripe.Event, raw []byte) error {
	evDigest := hashID("event", event.ID)
	payloadHash := sha256.Sum256(raw)

	tx, err := b.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var storedPayload []byte
	err = tx.QueryRow(ctx, `SELECT payload_digest FROM commercial_api_stripe_events WHERE event_digest = $1`, evDigest).Scan(&storedPayload)
	if err == nil {
		if !bytes.Equal(storedPayload, payloadHash[:]) {
			return nil
		}
		return tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_stripe_events (event_digest, payload_digest) VALUES ($1, $2)
	`, evDigest, payloadHash[:]); err != nil {
		return err
	}

	switch event.Type {
	case "checkout.session.completed":
		if err := b.handleCheckoutCompleted(ctx, tx, event, evDigest); err != nil {
			return err
		}
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted":
		if err := b.handleSubscription(ctx, tx, event); err != nil {
			return err
		}
	case "invoice.paid":
		if err := b.handleInvoicePaid(ctx, tx, event); err != nil {
			return err
		}
	case "invoice_payment.paid":
		if err := b.handleInvoicePaymentPaid(ctx, tx, event); err != nil {
			return err
		}
	case "charge.refunded":
		if err := b.handleRefund(ctx, tx, event); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func isCommercialScope(meta map[string]string) bool {
	return meta["app"] == "abastevo" && meta["abastevo_billing_scope"] == domain.BillingScope
}

func (b *BillingService) handleCheckoutCompleted(ctx context.Context, tx pgx.Tx, event stripe.Event, evDigest []byte) error {
	var sess stripe.CheckoutSession
	if err := jsonUnmarshal(event.Data.Raw, &sess); err != nil {
		return nil
	}
	if !isCommercialScope(sess.Metadata) {
		return nil
	}
	if sess.Customer == nil || sess.Subscription == nil || sess.Invoice == nil {
		return nil
	}
	sessDig := hashID("session", sess.ID)
	subDig := hashID("sub", sess.Subscription.ID)
	custDig := hashID("customer", sess.Customer.ID)
	invDig := hashID("invoice", sess.Invoice.ID)

	rawRef, ok := strings.CutPrefix(sess.ClientReferenceID, checkoutPrefix)
	if !ok {
		_, err := tx.Exec(ctx, `
			INSERT INTO commercial_api_link_exceptions (live, reason, session_digest, subscription_digest, customer_digest, invoice_digest, event_digest, occurred_at)
			VALUES ($1, 'MISSING_REFERENCE', $2, $3, $4, $5, $6, $7)
			ON CONFLICT DO NOTHING
		`, b.cfg.Live, sessDig, subDig, custDig, invDig, evDigest, time.Unix(event.Created, 0).UTC())
		return err
	}
	cID, err := parseUUID(rawRef)
	if err != nil {
		_, err := tx.Exec(ctx, `
			INSERT INTO commercial_api_link_exceptions (live, reason, session_digest, subscription_digest, customer_digest, invoice_digest, event_digest, occurred_at)
			VALUES ($1, 'UNBOUND_REFERENCE', $2, $3, $4, $5, $6, $7)
			ON CONFLICT DO NOTHING
		`, b.cfg.Live, sessDig, subDig, custDig, invDig, evDigest, time.Unix(event.Created, 0).UTC())
		return err
	}
	var wsID pgtype.UUID
	tag, err := tx.Exec(ctx, `
		UPDATE commercial_api_checkouts
		SET session_digest = $2, customer_digest = $3, subscription_digest = $4, initial_invoice_digest = $5
		WHERE id = $1 AND live = $6 AND session_digest IS NULL AND NOT archived
	`, cID, sessDig, custDig, subDig, invDig, b.cfg.Live)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		_, err := tx.Exec(ctx, `
			INSERT INTO commercial_api_link_exceptions (live, reason, session_digest, subscription_digest, customer_digest, invoice_digest, event_digest, occurred_at)
			VALUES ($1, 'DUPLICATE_PURCHASE', $2, $3, $4, $5, $6, $7)
			ON CONFLICT DO NOTHING
		`, b.cfg.Live, sessDig, subDig, custDig, invDig, evDigest, time.Unix(event.Created, 0).UTC())
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT workspace_id FROM commercial_api_checkouts WHERE id = $1`, cID).Scan(&wsID); err == nil {
		b.authCache.InvalidateWorkspace(wsID.String())
	}
	return nil
}

func (b *BillingService) handleSubscription(ctx context.Context, tx pgx.Tx, event stripe.Event) error {
	var sub stripe.Subscription
	if err := jsonUnmarshal(event.Data.Raw, &sub); err != nil {
		return nil
	}
	if !isCommercialScope(sub.Metadata) || sub.Customer == nil || sub.Items == nil || len(sub.Items.Data) != 1 || sub.Items.Data[0].Price == nil {
		return nil
	}
	priceID := sub.Items.Data[0].Price.ID
	offer, ok := b.offerByPrice(priceID)
	if !ok {
		return nil
	}
	state := "processing"
	prec := 1
	switch sub.Status {
	case stripe.SubscriptionStatusActive, stripe.SubscriptionStatusTrialing:
		state = "active"
		prec = 2
	case stripe.SubscriptionStatusPastDue, stripe.SubscriptionStatusUnpaid:
		state = "past_due"
		prec = 3
	case stripe.SubscriptionStatusCanceled:
		state = "cancelled"
		prec = 4
	}
	subDig := hashID("sub", sub.ID)
	custDig := hashID("customer", sub.Customer.ID)
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_contracts (subscription_digest, customer_digest, price_id, plan_code, state, cancelling, observed, precedence)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (subscription_digest) DO UPDATE
		SET price_id = EXCLUDED.price_id,
		    plan_code = EXCLUDED.plan_code,
		    state = EXCLUDED.state,
		    cancelling = EXCLUDED.cancelling,
		    observed = EXCLUDED.observed,
		    precedence = EXCLUDED.precedence
		WHERE (EXCLUDED.observed, EXCLUDED.precedence) >= (commercial_api_contracts.observed, commercial_api_contracts.precedence)
	`, subDig, custDig, priceID, offer.PlanCode, state, sub.CancelAtPeriodEnd, event.Created, prec); err != nil {
		return err
	}
	var wsID pgtype.UUID
	if err := tx.QueryRow(ctx, `SELECT workspace_id FROM commercial_api_checkouts WHERE subscription_digest = $1`, subDig).Scan(&wsID); err == nil {
		b.authCache.InvalidateWorkspace(wsID.String())
	}
	return nil
}

func (b *BillingService) handleInvoicePaid(ctx context.Context, tx pgx.Tx, event stripe.Event) error {
	var inv stripe.Invoice
	if err := jsonUnmarshal(event.Data.Raw, &inv); err != nil {
		return nil
	}
	if inv.Customer == nil || inv.Lines == nil || len(inv.Lines.Data) == 0 {
		return nil
	}
	line := inv.Lines.Data[0]
	if line.Pricing == nil || line.Pricing.PriceDetails == nil || line.Pricing.PriceDetails.Price == nil {
		return nil
	}
	offer, ok := b.offerByPrice(line.Pricing.PriceDetails.Price.ID)
	if !ok || line.Period == nil {
		return nil
	}
	subID := ""
	if inv.Parent != nil && inv.Parent.SubscriptionDetails != nil && inv.Parent.SubscriptionDetails.Subscription != nil {
		subID = inv.Parent.SubscriptionDetails.Subscription.ID
	}
	if subID == "" {
		return nil
	}
	invDig := hashID("invoice", inv.ID)
	subDig := hashID("sub", subID)
	custDig := hashID("customer", inv.Customer.ID)
	starts := time.Unix(line.Period.Start, 0).UTC()
	ends := time.Unix(line.Period.End, 0).UTC()
	paidAt := time.Unix(event.Created, 0).UTC()
	if !ends.After(starts) || ends.Sub(starts) > 32*24*time.Hour {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_invoices (invoice_digest, subscription_digest, customer_digest, price_id, initial, starts_at, ends_at, paid_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (invoice_digest) DO NOTHING
	`, invDig, subDig, custDig, offer.PriceID, inv.BillingReason == stripe.InvoiceBillingReasonSubscriptionCreate, starts, ends, paidAt); err != nil {
		return err
	}
	var cID, wsID pgtype.UUID
	err := tx.QueryRow(ctx, `
		SELECT id, workspace_id FROM commercial_api_checkouts
		WHERE subscription_digest = $1 AND customer_digest = $2 AND price_id = $3 AND NOT archived
	`, subDig, custDig, offer.PriceID).Scan(&cID, &wsID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Synthetic intent digest bound to the invoice when payment_intent is omitted in webhook payload.
	intentDig := hashID("invoice-intent", inv.ID)
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_intents (intent_digest, invoice_digest)
		VALUES ($1, $2) ON CONFLICT DO NOTHING
	`, intentDig, invDig); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_paid_terms (invoice_digest, checkout_id, intent_digest, plan_code, amount)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (invoice_digest) DO NOTHING
	`, invDig, cID, intentDig, offer.PlanCode, offer.PriceCentavos); err != nil {
		return err
	}
	b.authCache.InvalidateWorkspace(wsID.String())
	return nil
}

func (b *BillingService) handleRefund(ctx context.Context, tx pgx.Tx, event stripe.Event) error {
	var ch stripe.Charge
	if err := jsonUnmarshal(event.Data.Raw, &ch); err != nil {
		return nil
	}
	if ch.PaymentIntent == nil {
		return nil
	}
	intentDig := hashID("intent", ch.PaymentIntent.ID)
	if _, err := tx.Exec(ctx, `
		UPDATE commercial_api_paid_terms
		SET refunded = LEAST(amount, GREATEST(refunded, $2))
		WHERE intent_digest = $1
	`, intentDig, ch.AmountRefunded); err != nil {
		return err
	}
	var wsID pgtype.UUID
	if err := tx.QueryRow(ctx, `
		SELECT c.workspace_id
		FROM commercial_api_paid_terms t
		JOIN commercial_api_checkouts c ON c.id = t.checkout_id
		WHERE t.intent_digest = $1
	`, intentDig).Scan(&wsID); err == nil {
		b.authCache.InvalidateWorkspace(wsID.String())
	}
	return nil
}

func (b *BillingService) handleInvoicePaymentPaid(ctx context.Context, tx pgx.Tx, event stripe.Event) error {
	var ip struct {
		Invoice string `json:"invoice"`
		Payment struct {
			PaymentIntent string `json:"payment_intent"`
		} `json:"payment"`
	}
	if err := jsonUnmarshal(event.Data.Raw, &ip); err != nil || ip.Invoice == "" || ip.Payment.PaymentIntent == "" {
		return nil
	}
	invDig := hashID("invoice", ip.Invoice)
	realIntent := hashID("intent", ip.Payment.PaymentIntent)
	syntheticIntent := hashID("invoice-intent", ip.Invoice)
	// Upgrade the synthetic invoice-derived intent digest to the real PaymentIntent
	// digest once invoice_payment.paid arrives; never overwrite an already-bound real intent.
	if _, err := tx.Exec(ctx, `
		UPDATE commercial_api_intents
		SET intent_digest = $2
		WHERE invoice_digest = $1 AND intent_digest = $3
	`, invDig, realIntent, syntheticIntent); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_intents (intent_digest, invoice_digest)
		VALUES ($1, $2) ON CONFLICT DO NOTHING
	`, realIntent, invDig); err != nil {
		return err
	}
	return nil
}

func (b *BillingService) statusFromTx(ctx context.Context, tx pgx.Tx, cID pgtype.UUID, planCode, priceID string, subDigest, custDigest []byte) (domain.AccessStatus, error) {
	var state string
	var cancelling bool
	err := tx.QueryRow(ctx, `
		SELECT state, cancelling
		FROM commercial_api_contracts
		WHERE subscription_digest = $1 AND customer_digest = $2 AND price_id = $3
	`, subDigest, custDigest, priceID).Scan(&state, &cancelling)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AccessStatus{PlanCode: domain.PlanDeveloper, State: "processing", CanManage: true}, nil
	}
	if err != nil {
		return domain.AccessStatus{}, ErrUnavailable
	}
	var start, end pgtype.Timestamptz
	var amount, refunded int64
	err = tx.QueryRow(ctx, `
		SELECT i.starts_at, i.ends_at, t.amount, t.refunded
		FROM commercial_api_paid_terms t
		JOIN commercial_api_invoices i ON i.invoice_digest = t.invoice_digest
		WHERE t.checkout_id = $1
		ORDER BY i.ends_at DESC
		LIMIT 1
	`, cID).Scan(&start, &end, &amount, &refunded)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return domain.AccessStatus{}, ErrUnavailable
	}
	return domain.SubscriptionAccess(state, planCode, true, cancelling, start.Time.UTC(), end.Time.UTC(), refunded, amount, b.now().UTC()), nil
}
