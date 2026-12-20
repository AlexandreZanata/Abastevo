package adapters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/pautabilling"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautabilling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/jackc/pgx/v5"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

const tolerance = 5 * time.Minute

var errReview = errors.New("pauta: operator review required")

// The Stripe SDK bounds signature age. Also reject future and ambiguous dates.
func fresh(header string) bool {
	var found bool
	now := time.Now().Unix()
	for field := range strings.SplitSeq(header, ",") {
		if value, ok := strings.CutPrefix(field, "t="); ok {
			n, err := strconv.ParseInt(value, 10, 64)
			if found || err != nil || n < now-int64(tolerance/time.Second) || n > now+int64(tolerance/time.Second) {
				return false
			}
			found = true
		}
	}
	return found
}

func (s *Service) Webhook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	signatures := r.Header.Values("Stripe-Signature")
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" || len(signatures) != 1 || len(signatures[0]) > 4096 || !fresh(signatures[0]) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	body, err := httpapi.ReadBody(r, 1<<20)
	if errors.Is(err, httpapi.ErrBodyTooLarge) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	event, err := webhook.ConstructEventWithOptions(body, signatures[0], s.cfg.WebhookSecret, webhook.ConstructEventOptions{Tolerance: tolerance})
	if err != nil || event.APIVersion != stripe.APIVersion || event.Account != "" || !ref(event.ID, "evt_") ||
		event.Livemode != s.cfg.Live || event.Created <= 0 || event.Created > time.Now().Add(tolerance).Unix() || event.Data == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	fact, err := s.observe(event)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if fact != nil {
		sum := sha256.Sum256(body)
		err = s.record(r.Context(), event.ID, sum[:], fact)
		if errors.Is(err, ErrConflict) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

// Reference hashes separate live and sandbox rows. Use only high-entropy Stripe
// identifiers. In particular no public email hash is a billing identity.
func (s *Service) digest(ref string) []byte {
	return referenceDigest(s.cfg.Live, ref)
}

func referenceDigest(live bool, ref string) []byte {
	h := sha256.Sum256([]byte("pauta:" + strconv.FormatBool(live) + ":" + ref))
	return h[:]
}

// An observation returns the subscription to reconcile if already known.
// No access state is derived directly from HTTP or browser messages.
type observation func(context.Context, *db.Queries) ([]byte, error)

func (s *Service) record(ctx context.Context, id string, hash []byte, fact observation) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := db.New(tx)
	if err = q.LockPautaWebhook(ctx); err != nil {
		return err
	}
	key := s.digest(id)
	inserted, err := q.RecordPautaEvent(ctx, db.RecordPautaEventParams{EventDigest: key, PayloadDigest: hash})
	if err != nil {
		return err
	}
	if inserted == 0 {
		existing, err := q.ReadPautaEvent(ctx, key)
		if err != nil {
			return err
		}
		if !bytes.Equal(existing, hash) {
			return ErrConflict
		}
		cases, err := q.ReviewLinks(ctx, db.ReviewLinksParams{OnlyOpen: true, EventLookup: key})
		if err != nil {
			return err
		}
		if len(cases) > 0 {
			return ErrConflict
		}
		return nil
	}
	sub, err := fact(ctx, q)
	if errors.Is(err, errReview) {
		// Keep the durable case even though the non-2xx response should alert
		// the operator and trigger Stripe retries while recovery is pending.
		if err = tx.Commit(ctx); err != nil {
			return err
		}
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if len(sub) != 0 {
		rows, err := q.ReconcileInvoices(ctx, sub)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err = s.credit(ctx, tx, row); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

func (s *Service) credit(ctx context.Context, tx pgx.Tx, r db.ReconcileInvoicesRow) error {
	q := db.New(tx)
	inserted, err := q.CreditTerm(ctx, db.CreditTermParams{CheckoutID: r.ID, InvoiceDigest: r.InvoiceDigest, IntentDigest: r.IntentDigest})
	if err != nil {
		return err
	}
	if inserted == 1 && s.affiliate != nil {
		if err = s.affiliate.Settle(ctx, tx, r.AccountID.String(), r.ID.String(), r.Invoice, domain.Price); err != nil {
			return err
		}
	}
	adjusted, err := q.AdjustTerm(ctx, db.AdjustTermParams{InvoiceDigest: r.InvoiceDigest, Refunded: r.Adjustment})
	if err != nil {
		return err
	}
	// Commission reversals are monotone. A dispute win restores customer
	// coverage, and staff review commission reinstatement separately.
	if adjusted == 1 && r.Adjustment > 0 && s.affiliate != nil {
		return s.affiliate.Reverse(ctx, tx, r.Invoice, r.Adjustment)
	}
	return nil
}

func byIntent(ctx context.Context, q *db.Queries, intent []byte) ([]byte, error) {
	sub, err := q.SubscriptionByIntent(ctx, intent)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return sub, err
}
