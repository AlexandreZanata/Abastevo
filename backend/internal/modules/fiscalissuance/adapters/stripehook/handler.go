package stripehook

import (
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

const (
	tolerance    = 5 * time.Minute
	bodyDeadline = 2 * time.Second
)

var (
	// ErrConflict asks Stripe to retry a disputed or quarantined delivery.
	ErrConflict = errors.New("fiscal billing: conflicting observation")
	idSuffix    = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	reference   = regexp.MustCompile(`^fiscal_[0-9a-f]{64}$`)
)

type Offer struct {
	PriceID      string
	LinkID       string   `json:"-"`
	ExtraLinkIDs []string `json:"-"`
	Amount       int64
}

func (Offer) String() string     { return "[private fiscal billing offer]" }
func (o Offer) GoString() string { return o.String() }

type Observation struct {
	Type                                                               string
	EventID, ClientReference, Session, Subscription, Customer, Invoice string `json:"-"`
	PaymentLink, PaymentIntent, Charge, Dispute                        string `json:"-"`
	Plan, Status                                                       string
	CreatedUnix, StartUnix, EndUnix, PaidUnix, Amount, Refunded        int64
	Valid, Initial, Cancelling, Disputed                               bool
	PayloadHash                                                        []byte `json:"-"`
}

func (Observation) String() string     { return "[private fiscal billing observation]" }
func (v Observation) GoString() string { return v.String() }

// Handler uses the existing Stripe Go binding. Configure an independent
// restricted webhook secret and an immutable offer map before serving.
type Handler struct {
	RequireSingleUse bool
	Secret           string `json:"-"`
	Offers           map[string]Offer
	Sink             func(context.Context, Observation) error `json:"-"`
}

func (Handler) String() string     { return "[private fiscal webhook]" }
func (h Handler) GoString() string { return h.String() }

func ref(id, prefix string) bool {
	return len(id) <= 255 && strings.HasPrefix(id, prefix) && idSuffix.MatchString(id[len(prefix):])
}

func (h Handler) configured() bool {
	if h.Sink == nil || !ref(h.Secret, "whsec_") || len(h.Secret) < 20 || len(h.Offers) == 0 {
		return false
	}
	seen := map[string]bool{}
	for plan, o := range h.Offers {
		amount := map[string]int64{"STARTER": 29990, "BUSINESS": 59990, "SCALE": 159990}[plan]
		if amount == 0 || o.Amount != amount || !ref(o.PriceID, "price_") || !ref(o.LinkID, "plink_") ||
			seen[o.PriceID] || seen[o.LinkID] || len(o.ExtraLinkIDs) > 15 {
			return false
		}
		seen[o.PriceID], seen[o.LinkID] = true, true
		for _, id := range o.ExtraLinkIDs {
			if !ref(id, "plink_") || seen[id] {
				return false
			}
			seen[id] = true
		}
	}
	return true
}

// The SDK validates signature age. Additionally reject ambiguous timestamps
// and future signatures, allowing multiple v1 signatures during rotation.
func fresh(header string, now time.Time) bool {
	var found bool
	for part := range strings.SplitSeq(header, ",") {
		if value, ok := strings.CutPrefix(part, "t="); ok {
			ts, err := strconv.ParseInt(value, 10, 64)
			if found || err != nil || ts < now.Add(-tolerance).Unix() || ts > now.Add(tolerance).Unix() {
				return false
			}
			found = true
		}
	}
	return found
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !h.configured() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	signatures := r.Header.Values("Stripe-Signature")
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	now := time.Now()
	if err != nil || typ != "application/json" || len(signatures) != 1 || len(signatures[0]) > 4096 || !fresh(signatures[0], now) || r.Header.Get("Content-Encoding") != "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	// The signature needs the whole body, so an unproven sender can only be
	// bounded in time. Clear the deadline afterwards: it must not cancel the
	// transaction of a delivery that arrived complete.
	control := http.NewResponseController(w)
	_ = control.SetReadDeadline(now.Add(bodyDeadline))
	body, err := httpapi.ReadBody(r, 1<<20)
	_ = control.SetReadDeadline(time.Time{})
	if errors.Is(err, httpapi.ErrBodyTooLarge) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	event, err := webhook.ConstructEventWithOptions(body, signatures[0], h.Secret, webhook.ConstructEventOptions{Tolerance: tolerance})
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	envelope, ok := sandboxEvent(event, body, now)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	fact, keep := h.observe(event)
	if keep {
		// Authenticate the original bytes above. Only the delivery counter
		// may change on a retry. Preserve exact numbers, including large
		// integers, by reordering raw JSON objects without float conversion.
		delete(envelope, "pending_webhooks")
		stable, err := json.Marshal(envelope, json.Deterministic(true), jsontext.ReorderRawObjects(true))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		digest := sha256.Sum256(stable)
		fact.PayloadHash = digest[:]
		err = h.Sink(r.Context(), fact)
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

func sandboxEvent(e stripe.Event, body []byte, now time.Time) (map[string]jsontext.Value, bool) {
	if e.APIVersion != stripe.APIVersion || e.Object != "event" || e.Account != "" || e.Context != "" || e.Livemode || !ref(e.ID, "evt_") || e.Created <= 0 || e.Created > now.Add(tolerance).Unix() || e.Data == nil || e.Data.Object["livemode"] != false {
		return nil, false
	}
	// Explicit false is required. The SDK uses bool zero values for missing
	// mode. JSON v2 additionally rejects duplicate names throughout the body.
	var envelope map[string]jsontext.Value
	if json.Unmarshal(body, &envelope) != nil || string(envelope["livemode"]) != "false" {
		return nil, false
	}
	return envelope, true
}
