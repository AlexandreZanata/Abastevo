// Package billing binds the Fiscal workspace to a dedicated test-mode
// Payment Link. The Stripe inbox is append only and order independent.
package billing

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	hook "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/stripehook"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/settlement"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// prices are fixed in centavos. A closed sales mode must not change how
// already signed evidence is read.
var prices = map[string]int64{"STARTER": 29990, "BUSINESS": 59990, "SCALE": 159990}

type Service struct {
	pool   *pgxpool.Pool
	sales  bool
	portal string
	links  map[string][]hostedLink
	offers map[string]hook.Offer
}

var _ app.Billing = (*Service)(nil)

// Register exposes the signed provider endpoint even during a sales stop.
// The platform configuration refuses live mode and incomplete test catalogs.
func Register(pool *pgxpool.Pool, c config.FiscalConfig) (app.Billing, http.Handler, error) {
	if c.Mode == "" && !c.Sales {
		return nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }), nil
	}
	if pool == nil || c.Mode != "test" || len(c.Offers) != 3 || (c.Sales && c.LinkPolicy != config.FiscalSingleUse) {
		return nil, nil, app.ErrUnavailable
	}
	s := &Service{pool: pool, portal: c.Portal, sales: c.Sales, offers: map[string]hook.Offer{}, links: map[string][]hostedLink{}}
	for code, price := range prices {
		o, ok := c.Offers[code]
		if !ok {
			return nil, nil, app.ErrUnavailable
		}
		offer := hook.Offer{PriceID: o.PriceID, LinkID: o.PaymentLinkID, Amount: price}
		slots := []hostedLink{{id: o.PaymentLinkID, url: o.PaymentLinkURL}}
		if len(c.ExtraLinks[code]) > 15 {
			return nil, nil, app.ErrUnavailable
		}
		for _, extra := range c.ExtraLinks[code] {
			if extra.PriceID != o.PriceID {
				return nil, nil, app.ErrUnavailable
			}
			offer.ExtraLinkIDs = append(offer.ExtraLinkIDs, extra.PaymentLinkID)
			slots = append(slots, hostedLink{id: extra.PaymentLinkID, url: extra.PaymentLinkURL})
		}
		s.offers[code] = offer
		s.links[code] = slots
	}
	return s, hook.Handler{RequireSingleUse: true, Secret: c.Secret, Offers: s.offers, Sink: s.record}, nil
}

// Observer reads the term from signed test evidence for the operator process.
// It holds no offer, link or secret, so it can neither sell nor receive.
func Observer(pool *pgxpool.Pool) app.Billing { return &Service{pool: pool} }

func digest(v string) string {
	if v == "" {
		return ""
	}
	hash := sha256.Sum256([]byte("fiscal:test:" + v))
	return hex.EncodeToString(hash[:])
}
func (s *Service) record(ctx context.Context, e hook.Observation) error {
	if e.EventID == "" || len(e.PayloadHash) != sha256.Size {
		return hook.ErrConflict
	}
	params := db.AddStripeFactParams{EventDigest: digest(e.EventID), PayloadHash: e.PayloadHash, EventType: e.Type,
		LinkDigest: digest(e.PaymentLink), ReferenceDigest: digest(e.ClientReference), SessionDigest: digest(e.Session), SubscriptionDigest: digest(e.Subscription),
		CustomerDigest: digest(e.Customer), InvoiceDigest: digest(e.Invoice), IntentDigest: digest(e.PaymentIntent), ChargeDigest: digest(e.Charge),
		DisputeDigest: digest(e.Dispute), Plan: e.Plan, Status: e.Status, CreatedUnix: e.CreatedUnix, StartUnix: e.StartUnix, EndUnix: e.EndUnix, PaidUnix: e.PaidUnix,
		Amount: e.Amount, Refunded: e.Refunded, Valid: e.Valid, Initial: e.Initial, Cancelling: e.Cancelling, Disputed: e.Disputed}
	q := db.New(s.pool)
	n, err := q.AddStripeFact(ctx, params)
	if err != nil || n == 1 {
		return err
	}
	// Immutable insert-once row, including on a concurrent retry.
	stored, err := q.StripeEvidence(ctx, params.EventDigest)
	if err != nil {
		return err
	}
	if !bytes.Equal(stored, e.PayloadHash) {
		return hook.ErrConflict
	}
	return nil
}

func facts(records []db.StripeHistoryRow) []settlement.Fact {
	out := make([]settlement.Fact, 0, len(records))
	for _, r := range records {
		out = append(out, settlement.Fact{EventID: r.EventDigest, Type: r.EventType, ClientReference: r.ReferenceDigest, Session: r.SessionDigest,
			Subscription: r.SubscriptionDigest, Customer: r.CustomerDigest, Invoice: r.InvoiceDigest, PaymentIntent: r.IntentDigest, Charge: r.ChargeDigest,
			Dispute: r.DisputeDigest, Plan: r.Plan, Status: r.Status, CreatedUnix: r.CreatedUnix, StartUnix: r.StartUnix, EndUnix: r.EndUnix, PaidUnix: r.PaidUnix,
			Amount: r.Amount, Refunded: r.Refunded, Valid: r.Valid, Initial: r.Initial, Cancelling: r.Cancelling, Disputed: r.Disputed})
	}
	return out
}
func (s *Service) StatusTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope) (app.Status, error) {
	state, _, err := s.access(ctx, tx, scope)
	return state, err
}

// Only a private overview can carry an operation hint. The common status
// path for metering and ledger writes never resolves it. Neither path
// constructs the provider URL.
func (s *Service) OverviewTx(ctx context.Context, tx pgx.Tx, p app.Principal) (app.Status, error) {
	state, pending, err := s.access(ctx, tx, p.Scope)
	if err != nil {
		return app.Status{}, err
	}
	if !state.Sales && state.Portal == "" && pending == nil {
		return state, nil
	}
	if err := checkoutOwner(ctx, tx, p); errors.Is(err, permissions.ErrPermissionDenied) {
		state.Portal, state.Sales = "", false
		return state, nil
	} else if err != nil {
		return app.Status{}, err
	}
	if pending != nil {
		if _, err := s.replayLink(state, pending, p.Member, pending.OperationID, state.Plan); err == nil {
			state.ResumeOperationID = pending.OperationID
		}
	}
	return state, nil
}

// The caller has already checked the principal under the organization
// lock. Require the current direct, organization-wide owner assignment
// before showing controls or disclosing even a previously issued URL.
func checkoutOwner(ctx context.Context, tx pgx.Tx, p app.Principal) error {
	_, err := db.New(tx).FiscalOwnerMandate(ctx, db.FiscalOwnerMandateParams{OrgID: p.Scope.OrgID().String(), OwnerID: p.Member})
	if errors.Is(err, pgx.ErrNoRows) {
		return permissions.ErrPermissionDenied
	}
	return err
}

// CheckoutAttempts reads one sentinel beyond this limit. Do not sell
// the next slot when our bounded query could no longer verify it.
const maxCheckouts = 32

func (s *Service) acceptsNewCheckout(used int) bool {
	return s.sales && used < maxCheckouts
}

func (s *Service) access(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope) (app.Status, *db.CheckoutAttemptsRow, error) {
	if err := database.ValidateOrgTx(ctx, tx, scope); err != nil {
		return app.Status{}, nil, err
	}
	q := db.New(tx)
	rows, err := q.CheckoutAttempts(ctx, scope.OrgID().String())
	if err != nil {
		return app.Status{}, nil, err
	}
	now, err := q.FiscalClock(ctx)
	if err != nil {
		return app.Status{}, nil, err
	}
	review := app.Status{State: "REVIEW", Portal: s.portal}
	if len(rows) > maxCheckouts {
		return review, nil, nil
	}
	sales := s.acceptsNewCheckout(len(rows))
	out := app.Status{State: "UNPAID", Sales: sales}
	var pending *db.CheckoutAttemptsRow
	for i := range rows {
		r := &rows[i]
		a, err := settle(ctx, q, now, *r)
		if err != nil {
			return app.Status{}, nil, err
		}
		switch a.state {
		case settlement.Unpaid:
			if pending != nil {
				return review, nil, nil
			}
			pending = r
		case settlement.Abandoned:
			// The company may start again. The row still counts towards
			// maxCheckouts and still holds its single-use link.
		case settlement.Ended:
			if out.State == settlement.Unpaid {
				out = app.Status{State: a.state, Plan: r.Plan, Portal: s.portal, Sales: sales}
			}
		case settlement.Active, settlement.Grace:
			if out.CanWrite {
				return review, nil, nil
			}
			out = app.Status{State: a.state, Plan: r.Plan, Portal: s.portal, CanWrite: true, TermStart: a.start, TermEnd: a.end, AccessEnd: a.end}
			if a.state == settlement.Grace {
				out.AccessEnd += settlement.RenewalGraceSeconds
			}
		default:
			return review, nil, nil
		}
	}
	if pending != nil {
		if out.CanWrite {
			return review, nil, nil
		}
		out.Plan = pending.Plan
		out.Sales = false
	}
	return out, pending, nil
}

func (s *Service) CheckoutTx(ctx context.Context, tx pgx.Tx, p app.Principal, id, plan string, replay bool) (string, error) {
	if !s.sales || len(s.links[plan]) == 0 {
		return "", app.ErrUnavailable
	}
	state, pending, err := s.access(ctx, tx, p.Scope)
	if err != nil {
		return "", err
	}
	if state.State != "UNPAID" && state.State != "ENDED" {
		return "", app.ErrConflict
	}
	if err := checkoutOwner(ctx, tx, p); err != nil {
		return "", err
	}
	if replay {
		slot, err := s.replayLink(state, pending, p.Member, id, plan)
		if err != nil {
			return "", err
		}
		return slot.checkout(pending.Nonce), nil
	}
	if !state.Sales || pending != nil {
		return "", app.ErrConflict
	}
	nonce := make([]byte, 32)
	rand.Read(nonce)
	r := db.AddCheckoutParams{OrgID: p.Scope.OrgID().String(), OperationID: id, Member: p.Member, Plan: plan, ReferenceDigest: digest(reference(nonce)), Nonce: nonce}
	q := db.New(tx)
	for _, link := range s.links[plan] {
		r.LinkDigest, r.LinkUrlDigest = digest(link.id), digest(link.url)
		n, err := q.AddCheckout(ctx, r)
		if err != nil {
			return "", err
		}
		if n == 1 {
			return link.checkout(nonce), nil
		}
	}
	// The outer audit transaction rolls back on exhaustion. Disclose
	// neither the holder nor the reason a slot was unavailable.
	return "", app.ErrUnavailable
}

// Use the same eligibility checks for showing and following the hint.
// access has already reconciled expiry and the signed event history.
func (s *Service) replayLink(state app.Status, pending *db.CheckoutAttemptsRow, member, id, plan string) (hostedLink, error) {
	if !s.sales {
		return hostedLink{}, app.ErrUnavailable
	}
	if (state.State != settlement.Unpaid && state.State != settlement.Ended) || state.Sales || state.CanWrite ||
		state.Plan != plan || pending == nil || pending.OperationID != id || pending.Member != member ||
		pending.Plan != plan || !audit.ValidID(id) || !audit.ValidID(member) {
		return hostedLink{}, app.ErrConflict
	}
	for _, link := range s.links[plan] {
		if link.matches(*pending) {
			return link, nil
		}
	}
	return hostedLink{}, app.ErrUnavailable
}

type hostedLink struct{ id, url string }

func (hostedLink) String() string     { return "[private fiscal link]" }
func (h hostedLink) GoString() string { return h.String() }

func (h hostedLink) matches(r db.CheckoutAttemptsRow) bool {
	return len(r.Nonce) == 32 && h.id != "" && h.url != "" && digest(h.id) == r.LinkDigest &&
		digest(h.url) == r.LinkUrlDigest && digest(reference(r.Nonce)) == r.ReferenceDigest
}

func (h hostedLink) checkout(nonce []byte) string {
	return h.url + "?client_reference_id=" + reference(nonce)
}

// The signed link is authoritative for routing. A reference alone is
// browser input. Any inconsistency must stop settlement and checkout replay.
func boundHistory(r db.CheckoutAttemptsRow, history []db.StripeHistoryRow) bool {
	for _, e := range history {
		if e.EventType == "checkout.session.completed" &&
			(e.LinkDigest != r.LinkDigest || e.ReferenceDigest != r.ReferenceDigest) {
			return false
		}
	}
	return true
}

func reference(nonce []byte) string { return "fiscal_" + hex.EncodeToString(nonce) }
