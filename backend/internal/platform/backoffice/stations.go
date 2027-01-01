package backoffice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	views "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/backoffice"
	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	stationpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/adapters"
	stationapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
	stationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// DocumentBytes reads one private document by its storage key.
type DocumentBytes interface {
	Get(ctx context.Context, key string) ([]byte, error)
}

type claimView struct {
	ID             string      `json:"id"`
	Station        stationView `json:"station"`
	CNPJ           string      `json:"cnpj"`
	Role           string      `json:"role"`
	State          string      `json:"state"`
	Documents      int         `json:"documents"`
	DocumentsUntil *time.Time  `json:"documents_until"`
	Competing      bool        `json:"competing"`
	CreatedAt      time.Time   `json:"created_at"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

type documentView struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	State     string    `json:"state"`
	Bytes     int64     `json:"bytes"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type requesterView struct {
	AccountID string    `json:"account_id"`
	Alias     string    `json:"alias"`
	Status    string    `json:"status"`
	Since     time.Time `json:"since"`
}

type competingView struct {
	ID        string    `json:"id"`
	Role      string    `json:"role"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
}

type representationView struct {
	ID        string      `json:"id"`
	ClaimID   string      `json:"claim_id"`
	Station   stationView `json:"station"`
	CNPJ      string      `json:"cnpj"`
	Role      string      `json:"role"`
	Status    string      `json:"status"`
	Alias     string      `json:"alias"`
	Reason    string      `json:"reason"`
	ValidFrom time.Time   `json:"valid_from"`
	ValidTo   *time.Time  `json:"valid_to"`
	ChangedAt *time.Time  `json:"changed_at"`
}

func (s Suite) registerStations(r chi.Router) {
	r.Get("/v1/admin/station-claims", s.listClaims)
	r.Get("/v1/admin/station-claims/{id}", s.readClaim)
	r.Post("/v1/admin/station-claims/{id}/documents/{proof_id}", s.openDocument)
	r.Post("/v1/admin/station-claims/{id}/decide", s.decideClaim)
	r.Get("/v1/admin/station-representations", s.listRepresentations)
	r.Post("/v1/admin/station-representations/{id}/state", s.changeRepresentation)
}

// position is one keyset place: a moment and an id.
func (s Suite) position(cursor, filter string, start time.Time) (time.Time, pgtype.UUID, bool) {
	if cursor == "" {
		return start, zeroUUID(), true
	}
	raw, err := httpapi.Open(s.CursorSecret, cursor, filter, time.Now())
	at, id, found := strings.Cut(raw, ",")
	moment, atErr := time.Parse(time.RFC3339Nano, at)
	return moment, uid(id), err == nil && found && atErr == nil && admindomain.ValidUUID(id)
}

func (s Suite) nextPosition(filter string, at pgtype.Timestamptz, id pgtype.UUID) string {
	return httpapi.Seal(s.CursorSecret, filter, at.Time.UTC().Format(time.RFC3339Nano)+","+idText(id), time.Now())
}

// listClaims shows the requests ready to decide, every open one or the closed
// ones, newest first (B-BR-BO-30).
func (s Suite) listClaims(w http.ResponseWriter, r *http.Request) {
	view := r.URL.Query().Get("view")
	if view == "" {
		view = "ready"
	}
	limit, err := httpapi.ParseLimit(r.URL.Query().Get("limit"))
	if err != nil || !slices.Contains([]string{"ready", "open", "closed"}, view) {
		invalid(w, r)
		return
	}
	filter := httpapi.FilterHash("admin-station-claims-v1", view)
	start := time.Unix(0, 0)
	if view == "closed" {
		start = time.Now().Add(time.Hour)
	}
	at, id, ok := s.position(r.URL.Query().Get("cursor"), filter, start)
	if !ok {
		invalid(w, r)
		return
	}
	moment := pgtype.Timestamptz{Time: at, Valid: true}
	q, items, next := views.New(s.Pool), []claimView{}, ""
	if view == "closed" {
		rows, err := q.ClosedStationClaims(r.Context(), views.ClosedStationClaimsParams{BeforeAt: moment, BeforeID: id, PageLimit: int32(limit + 1)})
		if err != nil {
			failed(w, r, err)
			return
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = s.nextPosition(filter, rows[limit-1].UpdatedAt, rows[limit-1].ID)
		}
		for _, row := range rows {
			items = append(items, claimView{ID: idText(row.ID), Station: stationView{idText(row.StationID), row.DisplayName, row.Uf},
				CNPJ: row.OperatorCnpj, Role: row.Role, State: row.State, CreatedAt: row.CreatedAt.Time.UTC(), UpdatedAt: row.UpdatedAt.Time.UTC()})
		}
	} else {
		rows, err := q.OpenStationClaims(r.Context(), views.OpenStationClaimsParams{OnlyReady: view == "ready", AfterAt: moment, AfterID: id, PageLimit: int32(limit + 1)})
		if err != nil {
			failed(w, r, err)
			return
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = s.nextPosition(filter, rows[limit-1].CreatedAt, rows[limit-1].ID)
		}
		for _, row := range rows {
			items = append(items, claimView{ID: idText(row.ID), Station: stationView{idText(row.StationID), row.DisplayName, row.Uf},
				CNPJ: row.OperatorCnpj, Role: row.Role, State: row.State, Documents: int(row.Documents), DocumentsUntil: timeOrNil(row.DocumentsUntil),
				Competing: row.Competing, CreatedAt: row.CreatedAt.Time.UTC(), UpdatedAt: row.UpdatedAt.Time.UTC()})
		}
	}
	adminhttp.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

func (s Suite) readClaim(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	session, ok := adminhttp.SessionFromContext(r.Context())
	if !ok || !admindomain.ValidUUID(id) {
		invalid(w, r)
		return
	}
	body, err := s.claim(r.Context(), session, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		adminhttp.WriteError(w, r, http.StatusNotFound, "admin.not-found")
	case err != nil:
		failed(w, r, err)
	default:
		adminhttp.WriteJSON(w, http.StatusOK, body)
	}
}

func (s Suite) claim(ctx context.Context, session adminapp.Session, id string) (map[string]any, error) {
	q := views.New(s.Pool)
	row, err := q.StationClaim(ctx, uid(id))
	if err != nil {
		return nil, err
	}
	files, err := q.StationClaimDocuments(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	decided, err := q.StationClaimDecisions(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	others, err := q.CompetingStationClaims(ctx, views.CompetingStationClaimsParams{StationID: row.StationID, ID: row.ID})
	if err != nil {
		return nil, err
	}
	grants, err := q.Representations(ctx, views.RepresentationsParams{StationID: row.StationID, AfterID: zeroUUID(), PageLimit: 50})
	if err != nil {
		return nil, err
	}
	registered, err := s.registered(ctx, q, row.StationID)
	if err != nil {
		return nil, err
	}
	documents, history, competing := make([]documentView, 0, len(files)), make([]decisionView, 0, len(decided)), make([]competingView, 0, len(others))
	usable := []string{}
	for _, f := range files {
		if f.State == "AVAILABLE" {
			usable = append(usable, idText(f.ID))
		}
		documents = append(documents, documentView{idText(f.ID), f.EvidenceKind, f.State, f.BytesSize, f.CreatedAt.Time.UTC(), f.ExpiresAt.Time.UTC()})
	}
	for _, d := range decided {
		who := d.Reviewer
		if d.MemberName != "" {
			who = d.MemberName
		}
		history = append(history, decisionView{d.Decision, d.Reason, who, d.DecidedAt.Time.UTC()})
	}
	for _, o := range others {
		competing = append(competing, competingView{idText(o.ID), o.Role, o.State, o.CreatedAt.Time.UTC()})
	}
	own, err := s.linkedAccount(ctx, q, session)
	if err != nil {
		return nil, err
	}
	address := json.RawMessage(row.Address)
	if len(address) == 0 {
		address = json.RawMessage("{}")
	}
	return map[string]any{
		"claim": map[string]any{
			"id": idText(row.ID), "station": stationView{idText(row.StationID), row.DisplayName, row.Uf}, "address": address,
			"role": row.Role, "scopes": splitList(row.Scopes), "state": row.State, "requested_cnpj": row.OperatorCnpj, "registered_cnpj": registered,
			"created_at": row.CreatedAt.Time.UTC(), "updated_at": row.UpdatedAt.Time.UTC(),
			"snapshot": stationdomain.Snapshot(row.UpdatedAt.Time, row.OperatorCnpj, registered, usable),
		},
		"requester": requesterView{idText(row.AccountID), row.AccountAlias, row.AccountStatus, row.AccountSince.Time.UTC()},
		"documents": documents, "history": history, "competing": competing, "representations": representations(grants),
		"allowed": s.allowedDecisions(session, stationdomain.ReviewFacts{State: row.State, UsableDocuments: len(usable), AccountActive: row.AccountStatus == "active",
			OwnRequest: own != "" && own == idText(row.AccountID), RequestedCNPJ: row.OperatorCnpj, RegisteredCNPJ: registered}),
	}, nil
}

// allowedDecisions tells the screen which decisions would be accepted now, if
// the reviewer confirms the three checks.
func (s Suite) allowedDecisions(session adminapp.Session, facts stationdomain.ReviewFacts) []string {
	out := []string{}
	if !session.Allows(admindomain.ClaimsDecide) {
		return out
	}
	for _, decision := range []string{stationdomain.DecisionApproved, stationdomain.DecisionMoreInformation, stationdomain.DecisionDenied} {
		if stationdomain.CheckReview(decision, stationdomain.ReviewChecks{Identity: true, Authority: true, Registry: true}, facts) == nil {
			out = append(out, decision)
		}
	}
	return out
}

// openDocument sends one PDF. The bytes are read and checked first, the
// opening is audited, and only then the answer starts (B-BR-BO-31, BO-32).
func (s Suite) openDocument(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Reason string `json:"reason"`
	}
	m, ok := s.Admin.Command(w, r, "admin.station-claim.document", "station_claim", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	proof := chi.URLParam(r, "proof_id")
	if !admindomain.ValidUUID(m.TargetID) || !admindomain.ValidUUID(proof) {
		invalid(w, r)
		return
	}
	// The key of one opening never opens another document.
	m.RequestHash = fmt.Sprintf("%x", sha256.Sum256([]byte(m.RequestHash+"\x00"+proof)))
	document := views.StationDocumentParams{ID: uid(proof), ClaimID: uid(m.TargetID)}
	file, err := views.New(s.Pool).StationDocument(r.Context(), document)
	if errors.Is(err, pgx.ErrNoRows) {
		adminhttp.WriteError(w, r, http.StatusNotFound, "admin.not-found")
		return
	}
	if err != nil {
		failed(w, r, err)
		return
	}
	if s.Documents == nil {
		failed(w, r, causeStorage)
		return
	}
	body, err := s.Documents.Get(r.Context(), file.ObjectKey)
	sum := sha256.Sum256(body)
	if err != nil || hex.EncodeToString(sum[:]) != file.Sha256 {
		cause := causeMismatch
		// No upload is larger than the read allows, so a larger one was changed.
		if err != nil && !errors.Is(err, storage.ErrTooLarge) {
			cause = causeStorage
		}
		noteFailure(r.Context(), cause)
		adminhttp.WriteError(w, r, http.StatusServiceUnavailable, "station-claim.document-unavailable")
		return
	}
	result, err := s.Admin.Service.Store.Mutate(r.Context(), m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		// The storage took time: the document may have ended meanwhile.
		if _, err := views.New(tx).StationDocument(ctx, document); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		opened, err := json.Marshal(map[string]any{"document_id": proof})
		return adminapp.MutationResult{Status: http.StatusOK, Body: opened}, []adminapp.AuditEvent{{
			Action: m.Action, TargetType: m.TargetType, TargetID: m.TargetID, Reason: m.Reason, After: opened,
		}}, err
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
	writePrivateFile(w, "application/pdf", "documento.pdf", body)
}

func (s Suite) decideClaim(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Decision string `json:"decision"`
		Checks   struct {
			Identity  bool `json:"identity"`
			Authority bool `json:"authority"`
			Registry  bool `json:"registry"`
		} `json:"checks"`
		Snapshot string `json:"snapshot"`
		Reason   string `json:"reason"`
	}
	m, ok := s.Admin.Command(w, r, "admin.station-claim.decide", "station_claim", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	session, _ := adminhttp.SessionFromContext(r.Context())
	result, err := s.Admin.Service.Store.Mutate(r.Context(), m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		own, err := s.linkedAccount(ctx, views.New(tx), session)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		done, err := s.stations(tx).Decide(ctx, stationpg.Review{ClaimID: m.TargetID, Reviewer: actor(session), ReviewerAccount: own,
			Decision: dto.Decision, Reason: m.Reason, Checks: stationdomain.ReviewChecks(dto.Checks), Seen: dto.Snapshot})
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		return s.changed(m, map[string]any{"id": m.TargetID, "state": done.After, "representation_id": done.GrantID},
			map[string]any{"state": done.Before},
			map[string]any{"state": done.After, "representation_id": done.GrantID, "station_id": done.StationID, "cnpj": done.CNPJ, "checks": dto.Checks})
	})
	s.finishStation(w, r, result, err)
}

func (s Suite) listRepresentations(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	limit, err := httpapi.ParseLimit(r.URL.Query().Get("limit"))
	if err != nil || !slices.Contains([]string{"", "active", "suspended", "revoked", "expired"}, status) {
		invalid(w, r)
		return
	}
	filter, after := httpapi.FilterHash("admin-representations-v1", status), zeroUUID()
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		id, err := httpapi.Open(s.CursorSecret, cursor, filter, time.Now())
		if err != nil || !admindomain.ValidUUID(id) {
			invalid(w, r)
			return
		}
		after = uid(id)
	}
	rows, err := views.New(s.Pool).Representations(r.Context(), views.RepresentationsParams{
		Status: pgtype.Text{String: status, Valid: status != ""}, AfterID: after, PageLimit: int32(limit + 1)})
	if err != nil {
		failed(w, r, err)
		return
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = httpapi.Seal(s.CursorSecret, filter, idText(rows[limit-1].ID), time.Now())
	}
	adminhttp.WriteJSON(w, http.StatusOK, map[string]any{"items": representations(rows), "next_cursor": next})
}

func (s Suite) changeRepresentation(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Action  string `json:"action"`
		Reason  string `json:"reason"`
		Message string `json:"message"`
	}
	m, ok := s.Admin.Command(w, r, "admin.station-representation.state", "station_representation", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	message := strings.TrimSpace(dto.Message)
	if !slices.Contains([]string{"suspend", "reactivate", "end"}, dto.Action) || utf8.RuneCountInString(message) > 500 {
		invalid(w, r)
		return
	}
	session, _ := adminhttp.SessionFromContext(r.Context())
	result, err := s.Admin.Service.Store.Mutate(r.Context(), m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		own, err := s.linkedAccount(ctx, views.New(tx), session)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		done, err := s.stations(tx).ChangeGrant(ctx, m.TargetID, dto.Action, m.Reason, message, own)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		return s.changed(m, map[string]any{"id": m.TargetID, "status": done.After},
			map[string]any{"status": done.Before}, map[string]any{"status": done.After, "station_id": done.StationID, "message": message})
	})
	s.finishStation(w, r, result, err)
}

// stations binds the station rules to one transaction with live facts of the
// accounts and of the official registry.
func (s Suite) stations(tx pgx.Tx) stationpg.Backoffice {
	q := views.New(tx)
	return stationpg.Backoffice{Tx: tx, NewID: jobs.NewUUIDv4,
		AccountActive: func(ctx context.Context, account string) (bool, error) {
			status, err := q.LockAccountStatus(ctx, uid(account))
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil
			}
			return status == "active", err
		},
		Registered: func(ctx context.Context, station string) (string, error) { return s.registered(ctx, q, uid(station)) },
	}
}

func (s Suite) registered(ctx context.Context, q *views.Queries, station pgtype.UUID) (string, error) {
	cnpj, err := q.RegisteredCNPJ(ctx, station)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return cnpj, err
}

// linkedAccount is the app account of the person who acts, if any.
func (s Suite) linkedAccount(ctx context.Context, q *views.Queries, session adminapp.Session) (string, error) {
	if session.MemberID == "" {
		return "", nil
	}
	return q.MemberAccount(ctx, uid(session.MemberID))
}

func (s Suite) changed(m adminapp.Mutation, answer, was, now map[string]any) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
	body, err := json.Marshal(answer)
	if err != nil {
		return adminapp.MutationResult{}, nil, err
	}
	before, err := json.Marshal(was)
	if err != nil {
		return adminapp.MutationResult{}, nil, err
	}
	after, err := json.Marshal(now)
	return adminapp.MutationResult{Status: http.StatusOK, Body: body}, []adminapp.AuditEvent{{
		Action: m.Action, TargetType: m.TargetType, TargetID: m.TargetID, Reason: m.Reason, Before: before, After: after,
	}}, err
}

func (s Suite) finishStation(w http.ResponseWriter, r *http.Request, result adminapp.MutationResult, err error) {
	for _, refusal := range []struct {
		err    error
		code   string
		status int
	}{
		{stationapp.ErrClaimNotFound, "admin.not-found", http.StatusNotFound},
		{stationdomain.ErrReviewInput, "admin.invalid", http.StatusBadRequest},
		{stationdomain.ErrReviewChecks, "station-claim.checks-required", http.StatusBadRequest},
		{stationdomain.ErrReviewMessage, "station-claim.message-required", http.StatusBadRequest},
		{stationdomain.ErrReviewChanged, "station-claim.changed", http.StatusConflict},
		{stationdomain.ErrReviewClosed, "station-claim.closed", http.StatusConflict},
		{stationapp.ErrVerifyClosed, "station-claim.closed", http.StatusConflict},
		{stationdomain.ErrReviewOwn, "station-claim.own-request", http.StatusForbidden},
		{stationdomain.ErrReviewDocument, "station-claim.no-document", http.StatusConflict},
		{stationdomain.ErrReviewAccount, "station-claim.account-inactive", http.StatusConflict},
		{stationdomain.ErrReviewRegistry, "station-claim.registry-changed", http.StatusConflict},
		{stationdomain.ErrGrantState, "station-claim.representation-state", http.StatusConflict},
	} {
		if errors.Is(err, refusal.err) {
			adminhttp.WriteError(w, r, refusal.status, refusal.code)
			return
		}
	}
	s.Admin.FinishMutation(w, r, result, err, false)
}

func representations(rows []views.RepresentationsRow) []representationView {
	out := make([]representationView, 0, len(rows))
	for _, g := range rows {
		out = append(out, representationView{ID: idText(g.ID), ClaimID: idText(g.ClaimID), Station: stationView{idText(g.StationID), g.DisplayName, g.Uf},
			CNPJ: g.OperatorCnpj, Role: g.Role, Status: g.Status, Alias: g.AccountAlias, Reason: g.StatusReason,
			ValidFrom: g.ValidFrom.Time.UTC(), ValidTo: timeOrNil(g.ValidTo), ChangedAt: timeOrNil(g.StatusChangedAt)})
	}
	return out
}

func splitList(raw string) []string {
	if raw == "" {
		return []string{}
	}
	return strings.Split(raw, ",")
}

func zeroUUID() pgtype.UUID { return pgtype.UUID{Valid: true} }
