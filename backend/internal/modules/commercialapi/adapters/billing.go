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
	// A payment is recognised by its price and link, so each one names one plan.
	seen := map[string]bool{}
	for _, code := range []string{domain.PlanStarter, domain.PlanBusiness, domain.PlanScale} {
		offer, ok := cfg.Offers[code]
		plan, err := domain.LookupPlan(code)
		if !ok || err != nil || offer.PriceCentavos != plan.PriceCentavos ||
			!validStripeRef(offer.PriceID, "price_") || !validStripeRef(offer.PaymentLinkID, "plink_") ||
			!validStripeHosted(offer.PaymentLinkURL, "buy.stripe.com", "/", cfg.Live) {
			return nil, ErrUnavailable
		}
		for _, ref := range []string{offer.PriceID, offer.PaymentLinkID, offer.PaymentLinkURL} {
			if seen[ref] {
				return nil, ErrUnavailable
			}
			seen[ref] = true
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

// rowQuerier is the pool or the caller's open transaction. A caller that holds
// a transaction passes it: taking a second pooled connection while holding one
// can stall the process once every connection is held the same way.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// StatusByWorkspace returns the settled paid access of a workspace.
func (b *BillingService) StatusByWorkspace(ctx context.Context, workspaceID string) (domain.AccessStatus, error) {
	return b.statusByWorkspace(ctx, b.pool, workspaceID)
}

func (b *BillingService) statusByWorkspace(ctx context.Context, db rowQuerier, workspaceID string) (domain.AccessStatus, error) {
	wsID, err := parseUUID(workspaceID)
	if err != nil {
		return domain.AccessStatus{}, err
	}
	var cID pgtype.UUID
	var subDigest, custDigest []byte
	var planCode, priceID string
	err = db.QueryRow(ctx, `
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
	return b.contractStatus(ctx, db, cID, planCode, priceID, subDigest, custDigest)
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
			st, sErr := b.contractStatus(ctx, tx, cID, existingPlan, existingPrice, subDigest, custDigest)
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
	if err != nil || event.APIVersion != stripe.APIVersion || event.Account != "" || !validStripeRef(event.ID, "evt_") ||
		event.Livemode != b.cfg.Live || event.Created <= 0 || event.Created > b.now().Add(stripeTol).Unix() || event.Data == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if err := b.ingestEvent(r.Context(), event, raw); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// errBillingReview marks an in-scope payment whose terms are not the ones on
// sale. Nothing is granted or recorded, so Stripe keeps retrying and shows the
// failure to the operator.
var errBillingReview = errors.New("commercialapi: stripe payment needs review")

// ingestEvent records one signed fact and then settles the subscription it
// belongs to. Stripe does not order deliveries, so every handler only stores
// what it saw and settle derives the paid terms from all of it.
func (b *BillingService) ingestEvent(ctx context.Context, event stripe.Event, raw []byte) error {
	evDigest := hashID("event", event.ID)
	payloadHash := sha256.Sum256(raw)

	tx, err := b.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Two facts of one subscription must not settle without seeing each other.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(782063247533)`); err != nil {
		return err
	}
	inserted, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_stripe_events (event_digest, payload_digest) VALUES ($1, $2)
		ON CONFLICT (event_digest) DO NOTHING
	`, evDigest, payloadHash[:])
	if err != nil {
		return err
	}
	if inserted.RowsAffected() == 0 {
		return nil
	}

	var sub []byte
	switch event.Type {
	case "checkout.session.completed":
		sub, err = b.handleCheckoutCompleted(ctx, tx, event, evDigest)
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted":
		sub, err = b.handleSubscription(ctx, tx, event)
	case "invoice.paid":
		sub, err = b.handleInvoicePaid(ctx, tx, event)
	case "invoice_payment.paid":
		sub, err = b.handleInvoicePaymentPaid(ctx, tx, event)
	case "charge.refunded":
		sub, err = b.handleRefund(ctx, tx, event)
	case "charge.dispute.created", "charge.dispute.closed":
		sub, err = b.handleDispute(ctx, tx, event)
	}
	if err != nil {
		return err
	}
	workspace, err := b.settle(ctx, tx, sub)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if workspace != "" {
		b.authCache.InvalidateWorkspace(workspace)
	}
	return nil
}

// settle credits every paid invoice of a bound subscription once and applies
// the latest refund or dispute state, whatever order the facts arrived in. It
// returns the workspace whose access may have changed.
func (b *BillingService) settle(ctx context.Context, tx pgx.Tx, sub []byte) (string, error) {
	if len(sub) == 0 {
		return "", nil
	}
	var checkout, workspace pgtype.UUID
	err := tx.QueryRow(ctx, `
		SELECT id, workspace_id FROM commercial_api_checkouts WHERE subscription_digest = $1 FOR UPDATE
	`, sub).Scan(&checkout, &workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	rows, err := tx.Query(ctx, `
		SELECT i.invoice_digest, i.price_id, p.intent_digest,
		       COALESCE(r.refunded, 0), COALESCE(r.disputed, false)
		FROM commercial_api_checkouts c
		JOIN commercial_api_invoices i ON i.subscription_digest = c.subscription_digest
		 AND i.customer_digest = c.customer_digest AND i.price_id = c.price_id
		 AND (NOT i.initial OR i.invoice_digest = c.initial_invoice_digest)
		LEFT JOIN commercial_api_intents p ON p.invoice_digest = i.invoice_digest
		LEFT JOIN commercial_api_reversals r ON r.intent_digest = p.intent_digest
		WHERE c.id = $1
		ORDER BY i.starts_at
	`, checkout)
	if err != nil {
		return "", err
	}
	type fact struct {
		Invoice  []byte
		Price    string
		Intent   []byte
		Refunded int64
		Disputed bool
	}
	facts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[fact])
	if err != nil {
		return "", err
	}
	for _, f := range facts {
		offer, ok := b.offerByPrice(f.Price)
		if !ok {
			return "", errBillingReview
		}
		if f.Intent == nil {
			// The payment intent travels in its own event. Until it arrives the
			// invoice stands in for it; handleInvoicePaymentPaid swaps it.
			f.Intent = syntheticIntent(f.Invoice)
			if _, err := tx.Exec(ctx, `
				INSERT INTO commercial_api_intents (intent_digest, invoice_digest) VALUES ($1, $2)
			`, f.Intent, f.Invoice); err != nil {
				return "", err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO commercial_api_paid_terms (invoice_digest, checkout_id, intent_digest, plan_code, amount)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (invoice_digest) DO NOTHING
		`, f.Invoice, checkout, f.Intent, offer.PlanCode, offer.PriceCentavos); err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE commercial_api_paid_terms
			SET refunded = CASE WHEN $2 THEN amount ELSE LEAST(amount, $3) END
			WHERE invoice_digest = $1
		`, f.Invoice, f.Disputed, f.Refunded); err != nil {
			return "", err
		}
	}
	return workspace.String(), nil
}

func syntheticIntent(invoice []byte) []byte {
	sum := sha256.Sum256(append([]byte("abastevo.commercial-api.invoice-intent:"), invoice...))
	return sum[:]
}

// subscriptionByIntent resolves a payment fact to its subscription, or nothing
// while the invoice is still unknown.
func subscriptionByIntent(ctx context.Context, tx pgx.Tx, intent []byte) ([]byte, error) {
	var sub []byte
	err := tx.QueryRow(ctx, `
		SELECT i.subscription_digest FROM commercial_api_invoices i
		JOIN commercial_api_intents p ON p.invoice_digest = i.invoice_digest
		WHERE p.intent_digest = $1
	`, intent).Scan(&sub)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return sub, err
}

func isCommercialScope(meta map[string]string) bool {
	return meta["app"] == "abastevo" && meta["abastevo_billing_scope"] == domain.BillingScope
}

func (b *BillingService) handleCheckoutCompleted(ctx context.Context, tx pgx.Tx, event stripe.Event, evDigest []byte) ([]byte, error) {
	var sess stripe.CheckoutSession
	if err := jsonUnmarshal(event.Data.Raw, &sess); err != nil {
		return nil, nil
	}
	if !isCommercialScope(sess.Metadata) || sess.Customer == nil || sess.Subscription == nil || sess.Invoice == nil {
		return nil, nil
	}
	sessDig := hashID("session", sess.ID)
	subDig := hashID("sub", sess.Subscription.ID)
	custDig := hashID("customer", sess.Customer.ID)
	invDig := hashID("invoice", sess.Invoice.ID)
	// An exception keeps the purchase visible in the operator health report.
	exception := func(reason string) ([]byte, error) {
		_, err := tx.Exec(ctx, `
			INSERT INTO commercial_api_link_exceptions (live, reason, session_digest, subscription_digest, customer_digest, invoice_digest, event_digest, occurred_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT DO NOTHING
		`, b.cfg.Live, reason, sessDig, subDig, custDig, invDig, evDigest, time.Unix(event.Created, 0).UTC())
		return nil, err
	}
	rawRef, ok := strings.CutPrefix(sess.ClientReferenceID, checkoutPrefix)
	if !ok {
		return exception("MISSING_REFERENCE")
	}
	cID, err := parseUUID(rawRef)
	if err != nil {
		return exception("UNBOUND_REFERENCE")
	}
	// The owner comes first, as in every deletion: a deletion under way is
	// waited for, and a later one waits and then sees this renewal (UC-API-08).
	owner, err := tx.Exec(ctx, `
		SELECT 1 FROM accounts
		WHERE id = (SELECT account_id FROM commercial_api_checkouts WHERE id = $1 AND live = $2)
		  AND status <> 'deleted'
		FOR SHARE
	`, cID, b.cfg.Live)
	if err != nil {
		return nil, err
	}
	var bound []byte
	var archived bool
	var planCode, paymentLink string
	err = tx.QueryRow(ctx, `
		SELECT session_digest, archived, plan_code, payment_link
		FROM commercial_api_checkouts WHERE id = $1 AND live = $2 FOR UPDATE
	`, cID, b.cfg.Live).Scan(&bound, &archived, &planCode, &paymentLink)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return exception("UNBOUND_REFERENCE")
	case err != nil:
		return nil, err
	case bytes.Equal(bound, sessDig):
		return subDig, nil
	case bound != nil:
		return exception("DUPLICATE_PURCHASE")
	case archived:
		// The buyer paid an older link after choosing another plan. The
		// payment never changes the current choice on its own.
		return exception("UNBOUND_REFERENCE")
	case owner.RowsAffected() != 1:
		// The owner deleted the account after opening the link.
		return exception("UNBOUND_REFERENCE")
	case sess.Status != stripe.CheckoutSessionStatusComplete || sess.PaymentStatus != stripe.CheckoutSessionPaymentStatusPaid ||
		sess.Mode != stripe.CheckoutSessionModeSubscription || sess.Currency != stripe.CurrencyBRL ||
		sess.AmountTotal != b.cfg.Offers[planCode].PriceCentavos || sess.PaymentLink == nil || sess.PaymentLink.ID != paymentLink:
		return nil, errBillingReview
	}
	if _, err := tx.Exec(ctx, `
		UPDATE commercial_api_checkouts
		SET session_digest = $2, customer_digest = $3, subscription_digest = $4, initial_invoice_digest = $5
		WHERE id = $1
	`, cID, sessDig, custDig, subDig, invDig); err != nil {
		return nil, err
	}
	return subDig, nil
}

func (b *BillingService) handleSubscription(ctx context.Context, tx pgx.Tx, event stripe.Event) ([]byte, error) {
	var sub stripe.Subscription
	if err := jsonUnmarshal(event.Data.Raw, &sub); err != nil {
		return nil, nil
	}
	if !isCommercialScope(sub.Metadata) || sub.Customer == nil || sub.Items == nil || len(sub.Items.Data) != 1 || sub.Items.Data[0].Price == nil {
		return nil, nil
	}
	priceID := sub.Items.Data[0].Price.ID
	offer, ok := b.offerByPrice(priceID)
	if !ok {
		return nil, nil
	}
	state := "processing"
	prec := 0
	switch sub.Status {
	case stripe.SubscriptionStatusActive, stripe.SubscriptionStatusTrialing:
		state = "active"
		prec = 10
	case stripe.SubscriptionStatusPastDue, stripe.SubscriptionStatusUnpaid, stripe.SubscriptionStatusPaused:
		state = "past_due"
		prec = 20
	case stripe.SubscriptionStatusCanceled, stripe.SubscriptionStatusIncompleteExpired:
		state = "cancelled"
		prec = 30
	}
	cancelling := sub.CancelAtPeriodEnd || sub.CancelAt != 0
	if cancelling {
		prec++
	}
	subDig := hashID("sub", sub.ID)
	custDig := hashID("customer", sub.Customer.ID)
	// Precedence orders the facts of one second. A cancelled subscription is
	// over: Stripe sells the next one under another ID.
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_contracts AS c (subscription_digest, customer_digest, price_id, plan_code, state, cancelling, observed, precedence)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (subscription_digest) DO UPDATE
		SET price_id = EXCLUDED.price_id,
		    plan_code = EXCLUDED.plan_code,
		    state = EXCLUDED.state,
		    cancelling = EXCLUDED.cancelling,
		    observed = EXCLUDED.observed,
		    precedence = EXCLUDED.precedence
		WHERE c.customer_digest = EXCLUDED.customer_digest AND c.state <> 'cancelled'
		  AND (c.observed, c.precedence) < (EXCLUDED.observed, EXCLUDED.precedence)
	`, subDig, custDig, priceID, offer.PlanCode, state, cancelling, event.Created, prec); err != nil {
		return nil, err
	}
	return subDig, nil
}

func (b *BillingService) handleInvoicePaid(ctx context.Context, tx pgx.Tx, event stripe.Event) ([]byte, error) {
	var inv stripe.Invoice
	if err := jsonUnmarshal(event.Data.Raw, &inv); err != nil {
		return nil, nil
	}
	if inv.Parent == nil || inv.Parent.SubscriptionDetails == nil || !isCommercialScope(inv.Parent.SubscriptionDetails.Metadata) {
		return nil, nil
	}
	if inv.BillingReason != stripe.InvoiceBillingReasonSubscriptionCreate && inv.BillingReason != stripe.InvoiceBillingReasonSubscriptionCycle {
		return nil, nil
	}
	sub := inv.Parent.SubscriptionDetails.Subscription
	if inv.Customer == nil || sub == nil || sub.ID == "" || inv.Lines == nil || len(inv.Lines.Data) != 1 {
		return nil, errBillingReview
	}
	line := inv.Lines.Data[0]
	if line.Pricing == nil || line.Pricing.PriceDetails == nil || line.Pricing.PriceDetails.Price == nil || line.Period == nil {
		return nil, errBillingReview
	}
	offer, ok := b.offerByPrice(line.Pricing.PriceDetails.Price.ID)
	// Only the full listed price buys a term: a free, discounted or partly
	// paid invoice is not one of the plans on sale.
	if !ok || inv.Currency != stripe.CurrencyBRL || inv.AmountPaid != offer.PriceCentavos || inv.AmountRemaining != 0 {
		return nil, errBillingReview
	}
	starts := time.Unix(line.Period.Start, 0).UTC()
	ends := time.Unix(line.Period.End, 0).UTC()
	if !ends.After(starts) || ends.Sub(starts) > 32*24*time.Hour {
		return nil, errBillingReview
	}
	subDig := hashID("sub", sub.ID)
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_invoices (invoice_digest, subscription_digest, customer_digest, price_id, initial, starts_at, ends_at, paid_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (invoice_digest) DO NOTHING
	`, hashID("invoice", inv.ID), subDig, hashID("customer", inv.Customer.ID), offer.PriceID,
		inv.BillingReason == stripe.InvoiceBillingReasonSubscriptionCreate, starts, ends, time.Unix(event.Created, 0).UTC()); err != nil {
		return nil, err
	}
	return subDig, nil
}

// planPrice reports whether a charge has the exact price of a plan. The Stripe
// account is shared, so charges of other products are not staged.
func (b *BillingService) planPrice(currency stripe.Currency, amount int64) bool {
	if currency != stripe.CurrencyBRL {
		return false
	}
	for _, offer := range b.cfg.Offers {
		if offer.PriceCentavos == amount {
			return true
		}
	}
	return false
}

// handleRefund stages the reversal by payment intent. It may arrive before the
// invoice it belongs to; settle applies it once both are known.
func (b *BillingService) handleRefund(ctx context.Context, tx pgx.Tx, event stripe.Event) ([]byte, error) {
	var ch stripe.Charge
	if err := jsonUnmarshal(event.Data.Raw, &ch); err != nil {
		return nil, nil
	}
	if ch.PaymentIntent == nil || !b.planPrice(ch.Currency, ch.Amount) || ch.AmountRefunded <= 0 || ch.AmountRefunded > ch.Amount {
		return nil, nil
	}
	intent := hashID("intent", ch.PaymentIntent.ID)
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_reversals AS r (intent_digest, refunded) VALUES ($1, $2)
		ON CONFLICT (intent_digest) DO UPDATE SET refunded = GREATEST(r.refunded, EXCLUDED.refunded)
	`, intent, ch.AmountRefunded); err != nil {
		return nil, err
	}
	return subscriptionByIntent(ctx, tx, intent)
}

// handleDispute suspends the paid term while a dispute is open or lost and
// restores it only when the dispute closes in the merchant's favour.
// The newest fact decides, so an opening after a close suspends the term again;
// within one second the close is the later one.
func (b *BillingService) handleDispute(ctx context.Context, tx pgx.Tx, event stripe.Event) ([]byte, error) {
	var d stripe.Dispute
	if err := jsonUnmarshal(event.Data.Raw, &d); err != nil {
		return nil, nil
	}
	if d.PaymentIntent == nil || d.PaymentIntent.ID == "" || d.Currency != stripe.CurrencyBRL {
		return nil, nil
	}
	closed := event.Type == "charge.dispute.closed"
	won := closed && (d.Status == stripe.DisputeStatusWon || d.Status == stripe.DisputeStatusWarningClosed)
	intent := hashID("intent", d.PaymentIntent.ID)
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_reversals AS r (intent_digest, disputed, dispute_observed, dispute_closed)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (intent_digest) DO UPDATE SET
		    disputed = CASE WHEN (r.dispute_observed, r.dispute_closed) < (EXCLUDED.dispute_observed, EXCLUDED.dispute_closed)
		        THEN EXCLUDED.disputed ELSE r.disputed END,
		    dispute_closed = CASE WHEN (r.dispute_observed, r.dispute_closed) < (EXCLUDED.dispute_observed, EXCLUDED.dispute_closed)
		        THEN EXCLUDED.dispute_closed ELSE r.dispute_closed END,
		    dispute_observed = GREATEST(r.dispute_observed, EXCLUDED.dispute_observed)
	`, intent, !won, event.Created, closed); err != nil {
		return nil, err
	}
	return subscriptionByIntent(ctx, tx, intent)
}

// handleInvoicePaymentPaid binds the real payment intent to its invoice,
// replacing the stand-in when the invoice was settled first.
func (b *BillingService) handleInvoicePaymentPaid(ctx context.Context, tx pgx.Tx, event stripe.Event) ([]byte, error) {
	var ip struct {
		Invoice string `json:"invoice"`
		Payment struct {
			PaymentIntent string `json:"payment_intent"`
		} `json:"payment"`
	}
	if err := jsonUnmarshal(event.Data.Raw, &ip); err != nil || ip.Invoice == "" || ip.Payment.PaymentIntent == "" {
		return nil, nil
	}
	invoice := hashID("invoice", ip.Invoice)
	intent := hashID("intent", ip.Payment.PaymentIntent)
	if _, err := tx.Exec(ctx, `
		INSERT INTO commercial_api_intents AS p (intent_digest, invoice_digest) VALUES ($1, $2)
		ON CONFLICT (invoice_digest) DO UPDATE SET intent_digest = EXCLUDED.intent_digest
		WHERE p.intent_digest = $3
	`, intent, invoice, syntheticIntent(invoice)); err != nil {
		return nil, err
	}
	return subscriptionByIntent(ctx, tx, intent)
}

func (b *BillingService) contractStatus(ctx context.Context, db rowQuerier, cID pgtype.UUID, planCode, priceID string, subDigest, custDigest []byte) (domain.AccessStatus, error) {
	var state string
	var cancelling bool
	err := db.QueryRow(ctx, `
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
	// A renewal can be paid before its period starts; the term in force is the
	// last one that has started.
	now := b.now().UTC()
	var start, end pgtype.Timestamptz
	var amount, refunded int64
	err = db.QueryRow(ctx, `
		SELECT i.starts_at, i.ends_at, t.amount, t.refunded
		FROM commercial_api_paid_terms t
		JOIN commercial_api_invoices i ON i.invoice_digest = t.invoice_digest
		WHERE t.checkout_id = $1 AND i.starts_at <= $2
		ORDER BY i.starts_at DESC
		LIMIT 1
	`, cID, now).Scan(&start, &end, &amount, &refunded)
	if errors.Is(err, pgx.ErrNoRows) {
		// The contract is known but no paid term has started yet.
		if state == "active" {
			state = "processing"
		}
		return domain.AccessStatus{PlanCode: domain.PlanDeveloper, State: state, CanManage: true, Cancelling: cancelling}, nil
	}
	if err != nil {
		return domain.AccessStatus{}, ErrUnavailable
	}
	return domain.SubscriptionAccess(state, planCode, true, cancelling, start.Time.UTC(), end.Time.UTC(), refunded, amount, now), nil
}
