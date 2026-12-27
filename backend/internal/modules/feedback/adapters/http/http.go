// Package http exposes station/fuel feedback through real request
// binding (P14-T03). Writes derive the author server-side from a live
// account session; reads stay public and anonymous. Every response is
// no-store; error envelopes carry stable machine codes and static
// messages, never account identifiers, addresses or precise locations.
// Comment text travels verbatim (JSON-escaped by the encoder, never
// rendered as HTML anywhere in this path).
package http

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// Service is the feedback use-case port behind the handlers.
type Service interface {
	Rate(ctx context.Context, accountID, stationID, product string, stars int) (application.RateResult, error)
	DeleteRating(ctx context.Context, accountID, stationID, product string) error
	RatingStats(ctx context.Context, stationID, product string) (domain.RatingStats, error)
	SubmitComment(ctx context.Context, accountID, stationID, product, text string) (domain.StoredComment, error)
	Reply(ctx context.Context, accountID, stationID, product, parentID, text string) (domain.StoredComment, error)
	EditComment(ctx context.Context, accountID, commentID, text string, expectedRevision int) (domain.StoredComment, error)
	DeleteComment(ctx context.Context, accountID, commentID string) error
	ViewComment(ctx context.Context, id string) (domain.CommentView, error)
	ListComments(ctx context.Context, stationID, product, cursor string, limit int) (application.CommentPage, error)
	ListReplies(ctx context.Context, parentID, cursor string, limit int) (application.CommentPage, error)
	Vote(ctx context.Context, accountID, commentID, choice string) (application.VoteResult, error)
	RemoveVote(ctx context.Context, accountID, commentID string) error
	Tally(ctx context.Context, commentID string) (domain.VoteTally, error)
	ReportComment(ctx context.Context, accountID, commentID, reason string) error
}

// Handler serves the feedback routes with an injected service and a
// session validator. The validator resolves a live account session to
// its account ID; the composition root maps session failures onto
// feedback-domain errors so this package never imports other modules.
// Secrets signs the page cursors.
type Handler struct {
	Offline  application.OfflineWriter
	Service  Service
	Sessions func(ctx context.Context, familyID, accessToken string) (string, error)
	Secrets  []byte
}

// RegisterRoutes mounts the additive feedback paths.
func (h Handler) RegisterRoutes(r chi.Router) {
	r.Get("/v1/feedback/capabilities", func(w http.ResponseWriter, r *http.Request) {
		write(w, r, http.StatusOK, map[string]bool{"idempotent_writes": h.Offline != nil})
	})
	r.Post("/v1/feedback/ratings", h.rateRating)
	r.Post("/v1/feedback/ratings/remove", h.deleteRating)
	r.Get("/v1/feedback/ratings/stats", h.ratingStats)
	r.Post("/v1/feedback/comments", h.submitComment)
	r.Post("/v1/feedback/comments/{id}/replies", h.reply)
	r.Post("/v1/feedback/comments/{id}/edit", h.editComment)
	r.Post("/v1/feedback/comments/{id}/remove", h.deleteComment)
	r.Get("/v1/feedback/comments", h.listComments)
	r.Get("/v1/feedback/comments/{id}/replies", h.listReplies)
	r.Post("/v1/feedback/comments/{id}/votes", h.vote)
	r.Post("/v1/feedback/comments/{id}/votes/remove", h.removeVote)
	r.Get("/v1/feedback/comments/{id}/tally", h.tally)
	r.Post("/v1/feedback/comments/{id}/report", h.report)
}

func read(r *http.Request, dst any) error {
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" {
		return errors.New("JSON required")
	}
	raw, err := httpapi.ReadBody(r, 8<<10)
	if err != nil {
		return err
	}
	return httpapi.DecodeJSON(raw, dst)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var denied *domain.QuotaDeniedError
	if errors.As(err, &denied) {
		// SEC01-D: report quota carries its exact window delay.
		w.Header().Set("Retry-After", strconv.FormatInt(denied.RetryAfterSeconds, 10))
		httpapi.WriteError(w, r, http.StatusTooManyRequests, "feedback.quota-exceeded", "report quota exhausted, retry later", nil)
		return
	}
	status, code, msg := http.StatusInternalServerError, "feedback.unavailable", "feedback service unavailable"
	switch domain.VerdictCode(err) {
	case "quota-exceeded":
		// SEC01-D: comment budget frees on delete/user action;
		// 60s is a polite retry hint, not a slot guarantee.
		w.Header().Set("Retry-After", "60")
		status, code, msg = http.StatusTooManyRequests, "feedback.quota-exceeded", "comment budget exhausted, delete or retry later"
	case "text-empty", "text-too-long", "text-invalid-encoding", "target-invalid", "parent-invalid":
		status, code, msg = http.StatusBadRequest, "feedback."+domain.VerdictCode(err), "invalid feedback input"
	case "rating-out-of-range":
		status, code, msg = http.StatusBadRequest, "feedback.rating-out-of-range", "invalid feedback input"
	case "author-forbidden":
		status, code, msg = http.StatusForbidden, "feedback.author-forbidden", "account cannot write feedback"
	case "session-invalid":
		status, code, msg = http.StatusUnauthorized, "feedback.session-invalid", "valid account session required"
	case "comment-not-found", "not-author":
		// Missing and foreign share one 404: no ownership oracle.
		status, code, msg = http.StatusNotFound, "feedback.comment-not-found", "comment not found"
	case "rating-not-found":
		status, code, msg = http.StatusNotFound, "feedback.rating-not-found", "rating not found"
	case "stale-revision":
		status, code, msg = http.StatusConflict, "feedback.stale-revision", "comment changed, reload and retry"
	case "self-vote":
		status, code, msg = http.StatusForbidden, "feedback.self-vote", "authors cannot vote on their comments"
	case "vote-choice-invalid":
		status, code, msg = http.StatusBadRequest, "feedback.vote-choice-invalid", "vote must be VALID or INVALID"
	case "report-invalid":
		status, code, msg = http.StatusBadRequest, "feedback.report-invalid", "report reason required"
	case "ok", "invalid-value":
		// No verdict names the error: a dependency failed, so the same
		// request may succeed later.
		w.Header().Set("Retry-After", "5")
		status, code, msg = http.StatusServiceUnavailable, "feedback.unavailable", "feedback service unavailable"
	}
	httpapi.WriteError(w, r, status, code, msg, nil)
}

func bad(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, r, 400, "feedback.bad-body", "malformed feedback request", nil)
}

func write(w http.ResponseWriter, r *http.Request, status int, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		httpapi.WriteError(w, r, 500, "feedback.unavailable", "feedback service unavailable", nil)
		return
	}
	httpapi.WriteJSON(w, r, status, "no-store", raw)
}

type commentJSON struct {
	ID        string  `json:"id"`
	Alias     string  `json:"public_alias"`
	StationID string  `json:"station_id"`
	Product   string  `json:"product"`
	ParentID  *string `json:"parent_id"`
	Depth     int     `json:"depth"`
	Text      string  `json:"text"`
	Revision  int     `json:"revision"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
	// Business attribution is server-verified at publication
	// (P31-T04); absent means a personal community voice.
	BusinessStationID string `json:"business_station_id,omitempty"`
	BusinessGrantID   string `json:"business_grant_id,omitempty"`
}

func commentJSONOf(v domain.CommentView) commentJSON {
	var parent *string
	if v.ParentID != "" {
		parent = &v.ParentID
	}
	return commentJSON{
		ID:                v.ID,
		Alias:             v.Alias,
		StationID:         v.StationID,
		Product:           v.Product,
		ParentID:          parent,
		Depth:             v.Depth,
		Text:              v.Text,
		Revision:          v.Revision,
		CreatedAt:         time.Unix(v.CreatedAt, 0).UTC().Format(time.RFC3339),
		UpdatedAt:         time.Unix(v.UpdatedAt, 0).UTC().Format(time.RFC3339),
		BusinessStationID: v.BusinessStationID,
		BusinessGrantID:   v.BusinessGrantID,
	}
}

type sessionDTO struct {
	FamilyID    string `json:"family_id"`
	AccessToken string `json:"access_token"`
}

func (h Handler) sessionAccount(w http.ResponseWriter, r *http.Request, dto sessionDTO) (string, bool) {
	if dto.FamilyID == "" || dto.AccessToken == "" {
		bad(w, r)
		return "", false
	}
	accountID, err := h.Sessions(r.Context(), dto.FamilyID, dto.AccessToken)
	if err != nil {
		fail(w, r, err)
		return "", false
	}
	return accountID, true
}

type ratingJSON struct {
	StationID string `json:"station_id"`
	Product   string `json:"product"`
	Stars     int    `json:"stars"`
	Revision  int    `json:"revision"`
	Created   bool   `json:"created"`
}

type ratingStatsJSON struct {
	StationID string `json:"station_id"`
	Product   string `json:"product"`
	Count     int64  `json:"count"`
	Sum       int64  `json:"sum"`
	MeanMilli *int64 `json:"mean_milli"`
}

func ratingStatsJSONOf(stats domain.RatingStats) ratingStatsJSON {
	out := ratingStatsJSON{
		StationID: stats.StationID,
		Product:   stats.Product,
		Count:     stats.Count,
		Sum:       stats.Sum,
	}
	if mean, ok := stats.MeanMilli(); ok {
		out.MeanMilli = &mean
	}
	return out
}

// rateRating records one current 1–5 personal-experience rating per
// account/target (P22-T02, B-BR-F02). Equal stars converge
// idempotently; changed stars bump the revision. Writes derive the
// author server-side from a live session; every response is no-store.
func (h Handler) rateRating(w http.ResponseWriter, r *http.Request) {
	var raw struct {
		FamilyID  string `json:"family_id"`
		AccessTok string `json:"access_token"`
		StationID string `json:"station_id"`
		Product   string `json:"product"`
		Stars     int    `json:"stars"`
	}
	if err := read(r, &raw); err != nil || raw.StationID == "" || raw.Product == "" {
		bad(w, r)
		return
	}
	accountID, ok := h.sessionAccount(w, r, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok})
	if !ok {
		return
	}
	res, err := h.Service.Rate(r.Context(), accountID, raw.StationID, raw.Product, raw.Stars)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusCreated, map[string]any{
		"rating": ratingJSON{
			StationID: res.Rating.StationID,
			Product:   res.Rating.Product,
			Stars:     res.Rating.Stars,
			Revision:  res.Rating.Revision,
			Created:   res.Created,
		},
		"stats": ratingStatsJSONOf(res.Stats),
	})
}

func (h Handler) deleteRating(w http.ResponseWriter, r *http.Request) {
	var raw struct {
		FamilyID  string `json:"family_id"`
		AccessTok string `json:"access_token"`
		StationID string `json:"station_id"`
		Product   string `json:"product"`
	}
	if err := read(r, &raw); err != nil || raw.StationID == "" || raw.Product == "" {
		bad(w, r)
		return
	}
	accountID, ok := h.sessionAccount(w, r, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok})
	if !ok {
		return
	}
	if err := h.Service.DeleteRating(r.Context(), accountID, raw.StationID, raw.Product); err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

// ratingStats is a public anonymous read: exact count/sum plus a
// truncated integer mean, or null mean when no rating exists — never
// an invented score. Community stars stay separate from price
// confidence (B-BR-C04).
func (h Handler) ratingStats(w http.ResponseWriter, r *http.Request) {
	stationID := r.URL.Query().Get("station_id")
	product := r.URL.Query().Get("product")
	if stationID == "" || product == "" {
		bad(w, r)
		return
	}
	stats, err := h.Service.RatingStats(r.Context(), stationID, product)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]any{"stats": ratingStatsJSONOf(stats)})
}

func (h Handler) submitComment(w http.ResponseWriter, r *http.Request) {
	var raw struct {
		Offline   json.RawMessage `json:"offline"`
		FamilyID  string          `json:"family_id"`
		AccessTok string          `json:"access_token"`
		StationID string          `json:"station_id"`
		Product   string          `json:"product"`
		Text      string          `json:"text"`
	}
	if err := read(r, &raw); err != nil || raw.StationID == "" || raw.Product == "" {
		bad(w, r)
		return
	}
	accountID, ok := h.sessionAccount(w, r, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok})
	if !ok {
		return
	}
	if h.offline(w, r, accountID, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok}, raw.Offline, nil, application.OfflineCommand{Kind: application.OfflineComment, Target: raw.StationID, Product: raw.Product, Value: raw.Text}) {
		return
	}
	rec, err := h.Service.SubmitComment(r.Context(), accountID, raw.StationID, raw.Product, raw.Text)
	if err != nil {
		fail(w, r, err)
		return
	}
	view, err := h.Service.ViewComment(r.Context(), rec.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusCreated, map[string]any{"comment": commentJSONOf(view)})
}

func (h Handler) reply(w http.ResponseWriter, r *http.Request) {
	var raw struct {
		FamilyID  string `json:"family_id"`
		AccessTok string `json:"access_token"`
		Text      string `json:"text"`
	}
	if err := read(r, &raw); err != nil {
		bad(w, r)
		return
	}
	parentID := chi.URLParam(r, "id")
	if parentID == "" {
		bad(w, r)
		return
	}
	accountID, ok := h.sessionAccount(w, r, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok})
	if !ok {
		return
	}
	parent, err := h.Service.ViewComment(r.Context(), parentID)
	if err != nil {
		fail(w, r, err)
		return
	}
	rec, err := h.Service.Reply(r.Context(), accountID, parent.StationID, parent.Product, parentID, raw.Text)
	if err != nil {
		fail(w, r, err)
		return
	}
	view, err := h.Service.ViewComment(r.Context(), rec.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusCreated, map[string]any{"comment": commentJSONOf(view)})
}

func (h Handler) editComment(w http.ResponseWriter, r *http.Request) {
	var raw struct {
		FamilyID         string `json:"family_id"`
		AccessTok        string `json:"access_token"`
		Text             string `json:"text"`
		ExpectedRevision int    `json:"expected_revision"`
	}
	if err := read(r, &raw); err != nil {
		bad(w, r)
		return
	}
	id := chi.URLParam(r, "id")
	if id == "" {
		bad(w, r)
		return
	}
	accountID, ok := h.sessionAccount(w, r, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok})
	if !ok {
		return
	}
	rec, err := h.Service.EditComment(r.Context(), accountID, id, raw.Text, raw.ExpectedRevision)
	if err != nil {
		fail(w, r, err)
		return
	}
	view, err := h.Service.ViewComment(r.Context(), rec.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]any{"comment": commentJSONOf(view)})
}

func (h Handler) deleteComment(w http.ResponseWriter, r *http.Request) {
	var raw struct {
		FamilyID  string `json:"family_id"`
		AccessTok string `json:"access_token"`
	}
	if err := read(r, &raw); err != nil {
		bad(w, r)
		return
	}
	id := chi.URLParam(r, "id")
	if id == "" {
		bad(w, r)
		return
	}
	accountID, ok := h.sessionAccount(w, r, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok})
	if !ok {
		return
	}
	if err := h.Service.DeleteComment(r.Context(), accountID, id); err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

type tallyJSON struct {
	CommentID     string `json:"comment_id"`
	Revision      int    `json:"revision"`
	Valid         int64  `json:"valid"`
	Invalid       int64  `json:"invalid"`
	Total         int64  `json:"total"`
	PercentageBps *int64 `json:"percentage_bps"`
}

func tallyJSONOf(tally domain.VoteTally) (tallyJSON, error) {
	ag, err := tally.Agreement()
	if err != nil {
		return tallyJSON{}, err
	}
	out := tallyJSON{
		CommentID: tally.CommentID,
		Revision:  tally.Revision,
		Valid:     tally.Valid,
		Invalid:   tally.Invalid,
		Total:     tally.Valid + tally.Invalid,
	}
	if ag.HasVotes {
		out.PercentageBps = &ag.BasisPoints
	}
	return out, nil
}

func (h Handler) vote(w http.ResponseWriter, r *http.Request) {
	var raw struct {
		Offline          json.RawMessage `json:"offline"`
		ExpectedRevision json.RawMessage `json:"expected_revision"`
		FamilyID         string          `json:"family_id"`
		AccessTok        string          `json:"access_token"`
		Choice           string          `json:"choice"`
	}
	if err := read(r, &raw); err != nil {
		bad(w, r)
		return
	}
	id := chi.URLParam(r, "id")
	if id == "" {
		bad(w, r)
		return
	}
	accountID, ok := h.sessionAccount(w, r, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok})
	if !ok {
		return
	}
	if h.offline(w, r, accountID, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok}, raw.Offline, raw.ExpectedRevision, application.OfflineCommand{Kind: application.OfflineVote, Target: id, Value: raw.Choice}) {
		return
	}
	res, err := h.Service.Vote(r.Context(), accountID, id, raw.Choice)
	if err != nil {
		fail(w, r, err)
		return
	}
	tally, err := tallyJSONOf(res.Tally)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]any{"tally": tally})
}

func (h Handler) removeVote(w http.ResponseWriter, r *http.Request) {
	var raw struct {
		FamilyID  string `json:"family_id"`
		AccessTok string `json:"access_token"`
	}
	if err := read(r, &raw); err != nil {
		bad(w, r)
		return
	}
	id := chi.URLParam(r, "id")
	if id == "" {
		bad(w, r)
		return
	}
	accountID, ok := h.sessionAccount(w, r, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok})
	if !ok {
		return
	}
	if err := h.Service.RemoveVote(r.Context(), accountID, id); err != nil {
		fail(w, r, err)
		return
	}
	tally, err := h.Service.Tally(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	view, err := tallyJSONOf(tally)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]any{"tally": view})
}

func (h Handler) tally(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		bad(w, r)
		return
	}
	tally, err := h.Service.Tally(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	view, err := tallyJSONOf(tally)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]any{"tally": view})
}

func (h Handler) report(w http.ResponseWriter, r *http.Request) {
	var raw struct {
		Offline          json.RawMessage `json:"offline"`
		ExpectedRevision json.RawMessage `json:"expected_revision"`
		FamilyID         string          `json:"family_id"`
		AccessTok        string          `json:"access_token"`
		Reason           string          `json:"reason"`
	}
	if err := read(r, &raw); err != nil {
		bad(w, r)
		return
	}
	id := chi.URLParam(r, "id")
	if id == "" {
		bad(w, r)
		return
	}
	accountID, ok := h.sessionAccount(w, r, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok})
	if !ok {
		return
	}
	if h.offline(w, r, accountID, sessionDTO{FamilyID: raw.FamilyID, AccessToken: raw.AccessTok}, raw.Offline, raw.ExpectedRevision, application.OfflineCommand{Kind: application.OfflineReport, Target: id, Value: raw.Reason}) {
		return
	}
	if err := h.Service.ReportComment(r.Context(), accountID, id, raw.Reason); err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusAccepted, map[string]string{"status": "reported"})
}

// commentsFilter and repliesFilter bind a cursor to the list that issued it.
func commentsFilter(stationID, product string) string {
	return httpapi.FilterHash("feedback-comments-v1", strings.TrimSpace(stationID), strings.TrimSpace(product))
}

func repliesFilter(parentID string) string {
	return httpapi.FilterHash("feedback-replies-v1", strings.TrimSpace(parentID))
}

func pageQuery(r *http.Request) (cursor string, limit int, ok bool) {
	cursor = r.URL.Query().Get("cursor")
	limit = 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			return "", 0, false
		}
		limit = n
	}
	return cursor, limit, true
}

// position opens the cursor of one list. A changed or expired cursor, or one of
// another list, is malformed input.
func (h Handler) position(cursor, filter string) (string, error) {
	key, err := httpapi.ParseCursor(h.Secrets, cursor, filter, time.Now())
	if err != nil {
		return "", domain.ErrTargetInvalid
	}
	return key, nil
}

func (h Handler) writePage(w http.ResponseWriter, r *http.Request, page application.CommentPage, filter string) {
	items := make([]commentJSON, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, commentJSONOf(item))
	}
	var cursor *string
	if page.NextCursor != "" {
		sealed := httpapi.Seal(h.Secrets, filter, page.NextCursor, time.Now())
		cursor = &sealed
	}
	write(w, r, http.StatusOK, map[string]any{"comments": items, "next_cursor": cursor})
}

func (h Handler) listComments(w http.ResponseWriter, r *http.Request) {
	stationID := r.URL.Query().Get("station_id")
	product := r.URL.Query().Get("product")
	cursor, limit, ok := pageQuery(r)
	if !ok || stationID == "" || product == "" {
		bad(w, r)
		return
	}
	filter := commentsFilter(stationID, product)
	after, err := h.position(cursor, filter)
	if err != nil {
		fail(w, r, err)
		return
	}
	page, err := h.Service.ListComments(r.Context(), stationID, product, after, limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	h.writePage(w, r, page, filter)
}

func (h Handler) listReplies(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cursor, limit, ok := pageQuery(r)
	if !ok || id == "" {
		bad(w, r)
		return
	}
	filter := repliesFilter(id)
	after, err := h.position(cursor, filter)
	if err != nil {
		fail(w, r, err)
		return
	}
	page, err := h.Service.ListReplies(r.Context(), id, after, limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	h.writePage(w, r, page, filter)
}
