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
	chargingdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/domain"
	communitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
	driverpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/adapters"
	forumpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/adapters"
	forumdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
	moderationpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/adapters"
	moderationapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/application"
	moderationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	qualitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/moderationsuite"
)

var caseTypes = []string{
	moderationdomain.TargetObservation, moderationdomain.TargetContribution, moderationdomain.TargetDispute,
	moderationdomain.TargetContributor, moderationdomain.TargetEvidence, moderationdomain.TargetComment,
	moderationdomain.TargetStationClaim, moderationdomain.TargetQualityReport, moderationdomain.TargetForumPost,
	moderationdomain.TargetForumComment, moderationdomain.TargetCommunityAccount, moderationdomain.TargetDriverPhoto,
	moderationdomain.TargetChargingObservation,
}

type caseView struct {
	ID         string    `json:"id"`
	TargetType string    `json:"target_type"`
	TargetID   string    `json:"target_id"`
	Status     string    `json:"status"`
	Priority   string    `json:"priority"`
	Reason     string    `json:"reason"`
	Detail     string    `json:"detail"`
	OpenedAt   time.Time `json:"opened_at"`
}

type stationView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	UF   string `json:"uf"`
}

type contentView struct {
	State     string          `json:"state"`
	Author    string          `json:"author"`
	Title     string          `json:"title"`
	Body      string          `json:"body"`
	CreatedAt *time.Time      `json:"created_at"`
	Station   *stationView    `json:"station"`
	Facts     json.RawMessage `json:"facts"`
}

type decisionView struct {
	Action     string    `json:"action"`
	Reason     string    `json:"reason"`
	Actor      string    `json:"actor"`
	OccurredAt time.Time `json:"occurred_at"`
}

// caseDetail leaves out the fixed text of a forum case, which is a note for
// operators: what people wrote comes with the reported content.
func caseDetail(detail string) string {
	if detail == forumpg.ReportCaseDetail {
		return ""
	}
	return detail
}

func (s Suite) registerModeration(r chi.Router) {
	r.Get("/v1/admin/moderation/cases", s.listCases)
	r.Get("/v1/admin/moderation/cases/{id}", s.readCase)
	r.Post("/v1/admin/moderation/cases/{id}/decide", s.decideCase)
	r.Post("/v1/admin/moderation/cases/{id}/block", s.blockCase)
}

func (s Suite) listCases(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("target_type")
	limit, err := httpapi.ParseLimit(r.URL.Query().Get("limit"))
	if err != nil || (target != "" && !slices.Contains(caseTypes, target)) {
		invalid(w, r)
		return
	}
	filter := httpapi.FilterHash("admin-moderation-v1", target)
	// Every real row sorts after rank -1.
	params := views.ListCasesParams{
		TargetType: pgtype.Text{String: target, Valid: target != ""}, AfterRank: -1, PageLimit: int32(limit + 1),
		AfterAt: pgtype.Timestamptz{Time: time.Unix(0, 0), Valid: true}, AfterID: zeroUUID(),
	}
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		position, err := httpapi.Open(s.CursorSecret, cursor, filter, time.Now())
		parts := strings.Split(position, ",")
		if err != nil || len(parts) != 3 {
			invalid(w, r)
			return
		}
		rank, rankErr := strconv.ParseInt(parts[0], 10, 32)
		at, atErr := time.Parse(time.RFC3339Nano, parts[1])
		if rankErr != nil || atErr != nil || !admindomain.ValidUUID(parts[2]) {
			invalid(w, r)
			return
		}
		params.AfterRank, params.AfterAt.Time, params.AfterID = int32(rank), at, uid(parts[2])
	}
	q := views.New(s.Pool)
	rows, err := q.ListCases(r.Context(), params)
	if err != nil {
		unavailable(w, r)
		return
	}
	counts, err := q.CountOpenCases(r.Context())
	if err != nil {
		unavailable(w, r)
		return
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		next = httpapi.Seal(s.CursorSecret, filter, strings.Join([]string{
			strconv.Itoa(int(last.Rank)), last.OpenedAt.Time.UTC().Format(time.RFC3339Nano), idText(last.ID),
		}, ","), time.Now())
	}
	items := make([]caseView, 0, len(rows))
	for _, row := range rows {
		items = append(items, caseView{idText(row.ID), row.TargetType, row.TargetID, row.Status, row.Priority, row.Reason, caseDetail(row.Detail), row.OpenedAt.Time.UTC()})
	}
	if counts == nil {
		counts = []views.CountOpenCasesRow{}
	}
	adminhttp.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "counts": counts, "next_cursor": next})
}

func (s Suite) readCase(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !admindomain.ValidUUID(id) {
		invalid(w, r)
		return
	}
	session, ok := adminhttp.SessionFromContext(r.Context())
	if !ok {
		adminhttp.WriteError(w, r, http.StatusUnauthorized, "admin.denied")
		return
	}
	found, err := moderationpg.NewStore(s.Pool).Get(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		adminhttp.WriteError(w, r, http.StatusNotFound, "admin.not-found")
		return
	}
	if err != nil {
		unavailable(w, r)
		return
	}
	content, err := s.content(r.Context(), found.TargetType, found.TargetID)
	if err != nil {
		unavailable(w, r)
		return
	}
	rows, err := views.New(s.Pool).CaseHistory(r.Context(), uid(id))
	if err != nil {
		unavailable(w, r)
		return
	}
	history := make([]decisionView, 0, len(rows))
	for _, row := range rows {
		// A person is shown by name; the operator command names itself.
		who := row.ActorID
		if row.MemberName != "" {
			who = row.MemberName
		}
		history = append(history, decisionView{row.Action, row.Reason, who, row.OccurredAt.Time.UTC()})
	}
	adminhttp.WriteJSON(w, http.StatusOK, map[string]any{
		"case":    caseView{found.ID, found.TargetType, found.TargetID, found.Status, found.Priority, found.Reason, caseDetail(found.Detail), found.OpenedAt.UTC()},
		"content": content, "history": history, "allowed": allowedActions(session, found),
	})
}

// allowedActions tells the screen which buttons would be accepted now.
func allowedActions(session adminapp.Session, c moderationdomain.Case) []string {
	out := []string{}
	for _, action := range []string{moderationdomain.ActionReview, moderationdomain.ActionInvalidate, moderationdomain.ActionBlock, moderationdomain.ActionResolve, moderationdomain.ActionDismiss} {
		need := admindomain.ModerationDecide
		if action == moderationdomain.ActionBlock {
			need = admindomain.ModerationBlock
		}
		if _, err := moderationdomain.NextStatus(action, c.Status); err == nil && moderationdomain.AllowedForTarget(action, c.TargetType) && session.Allows(need) {
			out = append(out, action)
		}
	}
	return out
}

// content reads what was reported. It answers null when nothing is left.
func (s Suite) content(ctx context.Context, targetType, targetID string) (*contentView, error) {
	q := views.New(s.Pool)
	row, err := q.ReportedContent(ctx, views.ReportedContentParams{TargetType: targetType, TargetUuid: uid(targetID), TargetRef: targetID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &contentView{State: row.State, Author: row.Author, Title: row.Title, Body: row.Body, CreatedAt: timeOrNil(row.CreatedAt), Facts: row.Facts}
	if row.StationID.Valid {
		station, err := q.StationLabel(ctx, row.StationID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if err == nil {
			out.Station = &stationView{ID: idText(station.ID), Name: station.DisplayName, UF: station.Uf}
		}
	}
	return out, nil
}

func (s Suite) decideCase(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	m, ok := s.Admin.Command(w, r, "admin.moderation.decide", "moderation_case", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	if !slices.Contains([]string{moderationdomain.ActionReview, moderationdomain.ActionInvalidate, moderationdomain.ActionResolve, moderationdomain.ActionDismiss}, dto.Action) {
		invalid(w, r)
		return
	}
	s.act(w, r, m, dto.Action)
}

func (s Suite) blockCase(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Reason string `json:"reason"`
	}
	m, ok := s.Admin.Command(w, r, "admin.moderation.block", "moderation_case", &dto, func() string { return dto.Reason })
	if ok {
		s.act(w, r, m, moderationdomain.ActionBlock)
	}
}

// act runs the operator decision inside the audited mutation, so the case, its
// effects, its jobs and the audit commit together (B-BR-BO-21).
func (s Suite) act(w http.ResponseWriter, r *http.Request, m adminapp.Mutation, action string) {
	session, _ := adminhttp.SessionFromContext(r.Context())
	if !admindomain.ValidUUID(m.TargetID) {
		invalid(w, r)
		return
	}
	store := moderationpg.NewStore(s.Pool)
	result, err := s.Admin.Service.Store.Mutate(r.Context(), m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		bound := moderationpg.InTx{Store: store, Tx: tx}
		before, err := bound.Get(ctx, m.TargetID)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		done, err := moderationapp.Act(ctx, moderationsuite.Ports(s.Pool, bound), moderationapp.Caller{OperatorID: actor(session)},
			moderationapp.ActDTO{CaseID: m.TargetID, Action: action, Reason: m.Reason})
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		body, err := json.Marshal(map[string]any{"id": done.CaseID, "status": done.ToStatus})
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		was, _ := json.Marshal(map[string]any{"status": before.Status, "target_type": before.TargetType, "target_id": before.TargetID})
		now, _ := json.Marshal(map[string]any{"status": done.ToStatus, "action": action, "action_id": done.ActionID})
		return adminapp.MutationResult{Status: http.StatusOK, Body: body}, []adminapp.AuditEvent{{
			Action: m.Action, TargetType: m.TargetType, TargetID: m.TargetID, Reason: m.Reason, Before: was, After: now,
		}}, nil
	})
	if code, status := moderationRefusal(err); code != "" {
		adminhttp.WriteError(w, r, status, code)
		return
	}
	s.Admin.FinishMutation(w, r, result, err, false)
}

func moderationRefusal(err error) (string, int) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "admin.not-found", http.StatusNotFound
	case errors.Is(err, moderationdomain.ErrTerminalCase), errors.Is(err, moderationdomain.ErrBadTransition):
		return "moderation.closed", http.StatusConflict
	case errors.Is(err, moderationdomain.ErrActionForbidden):
		return "moderation.action-refused", http.StatusConflict
	case errors.Is(err, driverpg.ErrPhotoGone), errors.Is(err, communitydomain.ErrBadTransition), errors.Is(err, qualitydomain.ErrReportConflict),
		errors.Is(err, forumdomain.ErrPostNotFound), errors.Is(err, forumdomain.ErrCommentNotFound), errors.Is(err, chargingdomain.ErrGone):
		// The reported item does not accept this now; closing the case still works.
		return "moderation.target-state", http.StatusConflict
	case errors.Is(err, moderationdomain.ErrBadReason):
		return "admin.invalid", http.StatusBadRequest
	}
	return "", 0
}
