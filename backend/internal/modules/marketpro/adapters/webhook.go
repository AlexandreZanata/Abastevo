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

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/marketpro"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

const tolerance = 5 * time.Minute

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
	if s.cfg.WebhookSecret == "" {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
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
	digest, err := receiptDigest(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	fact, err := s.observe(event)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if fact != nil {
		err = s.record(r.Context(), event.ID, digest, body, fact)
		if errors.Is(err, domain.ErrConflict) {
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
	h := sha256.Sum256([]byte(scope + ":" + strconv.FormatBool(s.cfg.Live) + ":" + ref))
	return h[:]
}

type observation func(context.Context, *db.Queries) error

func (s *Service) record(ctx context.Context, id string, hash, signedBody []byte, fact observation) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := db.New(tx)
	key := s.digest(id)
	n, err := q.RecordEvent(ctx, db.RecordEventParams{EventDigest: key, PayloadDigest: hash})
	if err != nil {
		return err
	}
	if n == 0 {
		previous, err := q.ReadEvent(ctx, key)
		if err != nil {
			return err
		}
		if !bytes.Equal(previous, hash) {
			// Older receipts retain only a raw digest. Accept an exact replay but
			// never grant access again or infer equality from the event ID alone.
			legacy := sha256.Sum256(signedBody)
			if !bytes.Equal(previous, legacy[:]) {
				return domain.ErrConflict
			}
		}
		return nil
	}
	if err = fact(ctx, q); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func ref(id, prefix string) bool {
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
