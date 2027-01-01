package backoffice

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	views "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/backoffice"
	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	coinsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	coinsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	evidencepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// CoinPhotos reads the verified photo of one receipt; evidencepg.ErrPhotoGone
// means that it does not exist any more.
type CoinPhotos interface {
	CapturePhoto(ctx context.Context, captureID string) ([]byte, error)
}

// CoinReviewDue is the time left at which a photo that nobody compared becomes
// urgent (B-BR-BO-50, -51): a quarter of the 22 hours, rounded up.
const CoinReviewDue = 6 * time.Hour

// dueCoinReviews counts the photos that expire within CoinReviewDue.
func dueCoinReviews(q *views.Queries) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		return q.CountDueCoinReviews(ctx, pgtype.Timestamptz{Time: time.Now().Add(CoinReviewDue), Valid: true})
	}
}

// unpaidWithoutDecision asks the release itself what happens when the photo
// expires and nobody decided (B-BR-COIN-11).
func unpaidWithoutDecision(flags []string, receivedAt, deadline time.Time) bool {
	facts := coinsdomain.PendingFacts{Review: coinsdomain.ReviewWaiting, ReceivedAt: receivedAt, ReviewDeadline: deadline, ReleaseAt: deadline, PricesLeft: 1}
	for _, flag := range flags {
		facts.Flags = append(facts.Flags, coinsdomain.Flag(flag))
	}
	return coinsdomain.Release(facts, deadline).Close
}

type coinReviewItem struct {
	ID         string      `json:"id"`
	Station    stationView `json:"station"`
	Coins      int32       `json:"coins"`
	Flags      []string    `json:"flags"`
	Presence   string      `json:"presence"`
	ReceivedAt time.Time   `json:"received_at"`
	PhotoUntil time.Time   `json:"photo_until"`
	Unpaid     bool        `json:"unpaid_without_decision"`
}

type coinReviewView struct {
	ID      string       `json:"id"`
	Station *stationView `json:"station"` // nil after the visit forgot it
	State   string       `json:"state"`
	Review  string       `json:"review_state"`
	Coins   int32        `json:"coins"`
	// Reason tells why a closed visit earned zero.
	Reason         *string         `json:"reason"`
	Flags          []string        `json:"flags"`
	Presence       string          `json:"presence"`
	ExternalCamera bool            `json:"external_camera"`
	ReceivedAt     time.Time       `json:"received_at"`
	DecidedAt      *time.Time      `json:"decided_at"`
	PhotoUntil     time.Time       `json:"photo_until"`
	PhotoAvailable bool            `json:"photo_available"`
	Prices         []coinPriceView `json:"prices"`
	Driver         coinDriverView  `json:"driver"`
	Allowed        []string        `json:"allowed"`
}

type coinPriceView struct {
	Product   string `json:"fuel_product"`
	Unit      string `json:"unit"`
	Condition string `json:"condition"`
	Qualifier string `json:"qualifier"`
	Amount    int64  `json:"amount_milli_brl"`
	Counts    bool   `json:"counts"`  // still validated and visible
	Unusual   bool   `json:"unusual"` // far from the regional mean
}

type coinDriverView struct {
	// AccountID is nil without the permission to manage the account.
	AccountID *string   `json:"account_id"`
	Alias     string    `json:"public_alias"`
	JoinedAt  time.Time `json:"joined_at"`
	Approved  int32     `json:"approved_visits"`
	Rejected  int32     `json:"rejected_visits"`
	Fraud     int32     `json:"fraud_visits"`
}

type coinSuspensionView struct {
	Active bool       `json:"active"`
	Reason string     `json:"reason"`
	From   time.Time  `json:"from"`
	Until  *time.Time `json:"until"`
}

func (s Suite) registerCoins(r chi.Router) {
	r.Get("/v1/admin/coins/overview", s.coinOverview)
	r.Get("/v1/admin/coins/reviews", s.listCoinReviews)
	r.Get("/v1/admin/coins/reviews/{id}", s.readCoinReview)
	r.Post("/v1/admin/coins/reviews/{id}/photo", s.openCoinPhoto)
	r.Post("/v1/admin/coins/reviews/{id}/decide", s.decideCoinReview)
	r.Get("/v1/admin/coins/accounts/{id}", s.readCoinAccount)
	r.Post("/v1/admin/coins/accounts/{id}/suspension", s.changeCoinSuspension)
}

// coinOverview counts and names nobody. The switch is information only: it
// belongs to the settings of the server (B-BR-COIN-19).
func (s Suite) coinOverview(w http.ResponseWriter, r *http.Request) {
	q := views.New(s.Pool)
	waiting, err := q.CountWaitingCoinReviews(r.Context())
	due, dueErr := dueCoinReviews(q)(r.Context())
	times, timesErr := q.CoinReviewTimes(r.Context())
	totals, totalsErr := q.CoinTotals(r.Context())
	if err := errors.Join(err, dueErr, timesErr, totalsErr); err != nil {
		failed(w, r, err)
		return
	}
	adminhttp.WriteJSON(w, http.StatusOK, map[string]any{"enabled": s.Coins.Enabled, "waiting_reviews": waiting, "due_reviews": due,
		"first_photo_until": timeOrNil(times.FirstPhotoUntil), "oldest_received_at": timeOrNil(times.OldestReceivedAt),
		"pending_coins": totals.Pending, "credited_coins": totals.Credited, "exchanged_coins": totals.Exchanged})
}

// listCoinReviews shows the first photos to expire first (B-BR-COIN-11).
func (s Suite) listCoinReviews(w http.ResponseWriter, r *http.Request) {
	limit, err := httpapi.ParseLimit(r.URL.Query().Get("limit"))
	filter := httpapi.FilterHash("admin-coin-reviews-v1")
	at, id, ok := s.position(r.URL.Query().Get("cursor"), filter, time.Unix(0, 0))
	if err != nil || !ok {
		invalid(w, r)
		return
	}
	rows, err := views.New(s.Pool).CoinReviews(r.Context(), views.CoinReviewsParams{
		AfterAt: pgtype.Timestamptz{Time: at, Valid: true}, AfterID: id, PageLimit: int32(limit + 1)})
	if err != nil {
		failed(w, r, err)
		return
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = s.nextPosition(filter, rows[limit-1].ReviewDeadline, rows[limit-1].ID)
	}
	items := make([]coinReviewItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, coinReviewItem{ID: idText(row.ID), Station: coinStation(row.StationID, row.DisplayName, row.Uf), Coins: row.Coins,
			Flags: row.Flags, Presence: row.Presence, ReceivedAt: row.ReceivedAt.Time.UTC(), PhotoUntil: row.ReviewDeadline.Time.UTC(),
			Unpaid: unpaidWithoutDecision(row.Flags, row.ReceivedAt.Time, row.ReviewDeadline.Time)})
	}
	adminhttp.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

func (s Suite) readCoinReview(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	session, ok := adminhttp.SessionFromContext(r.Context())
	if !ok || !admindomain.ValidUUID(id) {
		invalid(w, r)
		return
	}
	review, err := s.coinReview(r.Context(), session, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		adminhttp.WriteError(w, r, http.StatusNotFound, "admin.not-found")
	case err != nil:
		failed(w, r, err)
	default:
		adminhttp.WriteJSON(w, http.StatusOK, review)
	}
}

func (s Suite) coinReview(ctx context.Context, session adminapp.Session, id string) (coinReviewView, error) {
	q := views.New(s.Pool)
	row, err := q.CoinReview(ctx, uid(id))
	if err != nil {
		return coinReviewView{}, err
	}
	own, err := s.linkedAccount(ctx, q, session)
	if err != nil {
		return coinReviewView{}, err
	}
	open := time.Now().Before(row.ReviewDeadline.Time)
	out := coinReviewView{ID: id, State: row.State, Review: row.ReviewState, Coins: row.Coins, Flags: row.Flags, Presence: row.Presence,
		ExternalCamera: row.ExternalCamera, ReceivedAt: row.ReceivedAt.Time.UTC(), DecidedAt: timeOrNil(row.DecidedAt),
		PhotoUntil: row.ReviewDeadline.Time.UTC(), PhotoAvailable: open && row.PhotoStored && row.State == string(coinsdomain.Pending),
		Prices: []coinPriceView{}, Allowed: []string{},
		Driver: coinDriverView{Alias: row.PublicAlias, JoinedAt: row.JoinedAt.Time.UTC(), Approved: row.ApprovedVisits, Rejected: row.RejectedVisits, Fraud: row.FraudVisits}}
	if row.Reason != "" {
		out.Reason = &row.Reason
	}
	account := idText(row.AccountID)
	if session.Allows(admindomain.CoinsManage) {
		out.Driver.AccountID = &account
	}
	if row.StationID.Valid {
		station := coinStation(row.StationID, row.DisplayName, row.Uf)
		out.Station = &station
		prices, err := q.CoinReviewPrices(ctx, row.CaptureID)
		if err != nil {
			return coinReviewView{}, err
		}
		for _, p := range prices {
			out.Prices = append(out.Prices, coinPriceView{p.FuelProduct, p.Unit, p.ConditionKind, p.QualifierKey, p.AmountMilliBrl, p.Counts, p.Unusual})
		}
	}
	if account != own && row.State == string(coinsdomain.Pending) {
		if open && row.PhotoStored && row.ReviewState == string(coinsdomain.ReviewWaiting) {
			out.Allowed = append(out.Allowed, decisionName(coinsapp.Approve))
		}
		out.Allowed = append(out.Allowed, decisionName(coinsapp.Reject), decisionName(coinsapp.Fraud))
	}
	return out, nil
}

// openCoinPhoto sends one photo. The bytes are read and checked first, the
// opening is audited, and only then the answer starts (B-BR-COIN-11).
func (s Suite) openCoinPhoto(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Reason string `json:"reason"`
	}
	m, ok := s.Admin.Command(w, r, "admin.coin-review.photo", "coin_visit", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	if !admindomain.ValidUUID(m.TargetID) {
		invalid(w, r)
		return
	}
	capture, err := views.New(s.Pool).CoinReviewCapture(r.Context(), uid(m.TargetID))
	if errors.Is(err, pgx.ErrNoRows) {
		adminhttp.WriteError(w, r, http.StatusNotFound, "admin.not-found")
		return
	}
	if err != nil {
		failed(w, r, err)
		return
	}
	if s.CoinPhotos == nil {
		failed(w, r, causeStorage)
		return
	}
	body, err := s.CoinPhotos.CapturePhoto(r.Context(), idText(capture))
	switch {
	case errors.Is(err, evidencepg.ErrPhotoGone):
		adminhttp.WriteError(w, r, http.StatusNotFound, "admin.not-found")
		return
	case err != nil:
		noteFailure(r.Context(), photoCause(err))
		adminhttp.WriteError(w, r, http.StatusServiceUnavailable, "coins.photo-unavailable")
		return
	}
	result, err := s.Admin.Service.Store.Mutate(r.Context(), m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		// The storage took time: the visit may be closed or the photo expired.
		if _, err := views.New(tx).CoinReviewCapture(ctx, uid(m.TargetID)); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		return adminapp.MutationResult{Status: http.StatusOK, Body: json.RawMessage(`{}`)}, []adminapp.AuditEvent{{
			Action: m.Action, TargetType: m.TargetType, TargetID: m.TargetID, Reason: m.Reason,
		}}, nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		adminhttp.WriteError(w, r, http.StatusNotFound, "admin.not-found")
		return
	}
	if err != nil || result.Status != http.StatusOK {
		s.Admin.FinishMutation(w, r, result, err, false)
		return
	}
	if result.Replayed {
		// A repeated key wrote no audit record, so it shows nothing.
		s.Admin.FinishMutation(w, r, result, admindomain.ErrConflict, false)
		return
	}
	writePrivateFile(w, "image/jpeg", "foto.jpg", body)
}

func (s Suite) decideCoinReview(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Decision string `json:"decision"`
		// SuspensionDays belongs to fraud: whole days, or 0 for no end.
		SuspensionDays *int   `json:"suspension_days"`
		Reason         string `json:"reason"`
	}
	m, ok := s.Admin.Command(w, r, "admin.coin-review.decide", "coin_visit", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	i := slices.IndexFunc(coinDecisions, func(a coinsapp.Action) bool { return decisionName(a) == dto.Decision })
	if i < 0 || (coinDecisions[i] == coinsapp.Fraud) != (dto.SuspensionDays != nil) {
		invalid(w, r)
		return
	}
	decision := coinsapp.Decision{VisitID: m.TargetID, Action: coinDecisions[i]}
	if dto.SuspensionDays != nil {
		decision.SuspendDays = *dto.SuspensionDays
	}
	session, _ := adminhttp.SessionFromContext(r.Context())
	decision.Reviewer = actor(session)
	result, err := s.Admin.Service.Store.Mutate(r.Context(), m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		own, err := s.linkedAccount(ctx, views.New(tx), session)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		decision.ReviewerAccountID = own
		done, err := s.Coins.Decide(ctx, tx, decision)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		// The audit outlives the visit. It names neither the station nor the
		// account, so the visit can still forget them (B-BR-COIN-20).
		now := map[string]any{"decision": dto.Decision, "closed_visits": done.ClosedVisits, "reversed_coins": done.ReversedCoins,
			"suspended": done.Suspended, "suspended_until": done.SuspendedUntil}
		answer := map[string]any{"id": m.TargetID}
		for key, value := range now {
			answer[key] = value
		}
		return s.changed(m, answer, map[string]any{"state": coinsdomain.Pending}, now)
	})
	s.finishCoins(w, r, result, err)
}

func (s Suite) readCoinAccount(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !admindomain.ValidUUID(id) {
		invalid(w, r)
		return
	}
	row, err := views.New(s.Pool).CoinAccount(r.Context(), uid(id))
	if errors.Is(err, pgx.ErrNoRows) {
		adminhttp.WriteError(w, r, http.StatusNotFound, "admin.not-found")
		return
	}
	if err != nil {
		failed(w, r, err)
		return
	}
	adminhttp.WriteJSON(w, http.StatusOK, map[string]any{
		"account_id": idText(row.AccountID), "public_alias": row.PublicAlias, "account_status": row.Status,
		"joined_at": row.JoinedAt.Time.UTC(), "left_at": timeOrNil(row.LeftAt), "terms_version": row.TermsVersion,
		"balance": row.Balance, "pending_coins": row.PendingCoins,
		"visits":     map[string]int32{"pending": row.Pending, "credited": row.Credited, "approved": row.Approved, "rejected": row.Rejected, "fraud": row.Fraud},
		"suspension": coinSuspension(row, time.Now()),
	})
}

func (s Suite) changeCoinSuspension(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Action string `json:"action"`
		// Days belongs to suspend: whole days, or 0 for no end.
		Days   *int   `json:"days"`
		Reason string `json:"reason"`
	}
	m, ok := s.Admin.Command(w, r, "admin.coin-account.suspension", "account", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	if !slices.Contains([]string{"suspend", "lift"}, dto.Action) || (dto.Action == "suspend") != (dto.Days != nil) || !admindomain.ValidUUID(m.TargetID) {
		invalid(w, r)
		return
	}
	change := coinsapp.SuspensionChange{AccountID: m.TargetID, Lift: dto.Action == "lift"}
	if dto.Days != nil {
		change.Days = *dto.Days
	}
	session, _ := adminhttp.SessionFromContext(r.Context())
	result, err := s.Admin.Service.Store.Mutate(r.Context(), m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		q := views.New(tx)
		own, err := s.linkedAccount(ctx, q, session)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		change.ReviewerAccountID = own
		if _, err := q.LockCoinAccount(ctx, uid(m.TargetID)); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		was, err := q.CoinAccount(ctx, uid(m.TargetID))
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		if err := s.Coins.SetSuspension(ctx, tx, change); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		now, err := q.CoinAccount(ctx, uid(m.TargetID))
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		before, after := coinSuspension(was, time.Now()), coinSuspension(now, time.Now())
		return s.changed(m, map[string]any{"account_id": m.TargetID, "suspension": after},
			map[string]any{"suspension": before}, map[string]any{"suspension": after})
	})
	s.finishCoins(w, r, result, err)
}

func (s Suite) finishCoins(w http.ResponseWriter, r *http.Request, result adminapp.MutationResult, err error) {
	for _, refusal := range []struct {
		err    error
		code   string
		status int
	}{
		{pgx.ErrNoRows, "admin.not-found", http.StatusNotFound},
		{coinsdomain.ErrNotFound, "admin.not-found", http.StatusNotFound},
		{coinsdomain.ErrInvalid, "admin.invalid", http.StatusBadRequest},
		{coinsdomain.ErrOwnVisit, "coins.own-visit", http.StatusForbidden},
		{coinsdomain.ErrVisitClosed, "coins.closed", http.StatusConflict},
		{coinsdomain.ErrReviewNotReady, "coins.review-not-ready", http.StatusConflict},
	} {
		if errors.Is(err, refusal.err) {
			adminhttp.WriteError(w, r, refusal.status, refusal.code)
			return
		}
	}
	s.Admin.FinishMutation(w, r, result, err, false)
}

var coinDecisions = []coinsapp.Action{coinsapp.Approve, coinsapp.Reject, coinsapp.Fraud}

func decisionName(a coinsapp.Action) string { return strings.ToLower(string(a)) }

func coinStation(id pgtype.UUID, name, uf string) stationView {
	return stationView{idText(id), kernel.PublicStationName(name, ""), uf}
}

func coinSuspension(row views.CoinAccountRow, now time.Time) *coinSuspensionView {
	if !row.SuspendedAt.Valid {
		return nil
	}
	held := coinsdomain.Suspension{From: row.SuspendedAt.Time, Until: row.SuspendedUntil.Time}
	return &coinSuspensionView{Active: held.InForce(now), Reason: row.SuspensionReason, From: held.From.UTC(), Until: timeOrNil(row.SuspendedUntil)}
}

// writePrivateFile sends one private file that the browser may only show.
func writePrivateFile(w http.ResponseWriter, contentType, name string, body []byte) {
	head := w.Header()
	head.Set("Content-Type", contentType)
	head.Set("Content-Length", strconv.Itoa(len(body)))
	head.Set("Content-Disposition", `inline; filename="`+name+`"`)
	head.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	head.Set("Cross-Origin-Resource-Policy", "same-origin")
	head.Set("X-Content-Type-Options", "nosniff")
	head.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
