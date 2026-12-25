package http

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

const (
	defaultListLimit = 20
	maxListLimit     = 50
	maxCursor        = 512
	maxProof         = 512
)

// Handler mounts the owner, computer and transfer routes. None takes a cookie
// or a device signature: the proof travels in the body or in the address.
type Handler struct {
	Service *application.Service
	// Sessions resolves (family_id, access_token) to the live account, and
	// answers httpapi.ErrProofUnavailable when it could not be checked.
	Sessions func(ctx context.Context, familyID, accessToken string) (string, error)
	// CursorSecret seals the list cursor; Origin binds it.
	CursorSecret []byte
	Origin       string
	// Client groups a request by its client address; nil while addresses
	// cannot be trusted.
	Client func(*http.Request) string

	arriving, leaving lane
	storing           places
}

// NewHandler gives report uploads and file reads their own places, so neither
// delays a price photo (B-BR-HELP-05).
func NewHandler(service *application.Service, sessions func(context.Context, string, string) (string, error), cursorSecret []byte,
	origin string, client func(*http.Request) string) *Handler {
	return &Handler{
		Service: service, Sessions: sessions, CursorSecret: cursorSecret, Origin: origin, Client: client,
		arriving: newLane(accountUploads, addressUploads, readingPlaces),
		leaving:  newLane(accountDownloads, addressDownloads, downloadPlaces),
		storing:  newPlaces(storingPlaces),
	}
}

// RegisterRoutes mounts the routes on r.
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/v1/helpdesk/reports/list", h.available(h.list))
	r.Post("/v1/helpdesk/reports", h.available(h.create))
	r.Post("/v1/helpdesk/reports/{report_id}/read", h.available(h.readReport))
	r.Post("/v1/helpdesk/reports/{report_id}/messages", h.available(h.reply))
	r.Post("/v1/helpdesk/reports/{report_id}/close", h.available(h.closeReport))
	r.Post("/v1/helpdesk/files", h.available(h.reserve))
	r.Post("/v1/helpdesk/files/{file_id}/complete", h.available(h.complete))
	r.Post("/v1/helpdesk/files/{file_id}/status", h.available(h.status))
	r.Post("/v1/helpdesk/files/{file_id}/link", h.available(h.link))
	r.Put("/v1/helpdesk/files/{file_id}/parts/{index}", h.available(h.part))
	r.Get("/v1/helpdesk/content/{file_id}", h.available(h.content))
	r.Post("/v1/helpdesk/web-codes", h.available(h.createCode))
	r.Post("/v1/helpdesk/web-sessions", h.available(h.openSession))
	r.Post("/v1/helpdesk/web-sessions/end", h.available(h.endSession))
}

func (h *Handler) available(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.Service.Available() {
			fail(w, r, application.ErrUnavailable)
			return
		}
		next(w, r)
	}
}

// proof holds exactly one of the two credentials of the owner.
type proof struct {
	FamilyID      *string `json:"family_id,omitempty"`
	AccessToken   *string `json:"access_token,omitempty"`
	HelpdeskToken *string `json:"helpdesk_token,omitempty"`
}

func bounded(value *string) bool { return value != nil && *value != "" && len(*value) <= maxProof }

func (h *Handler) session(ctx context.Context, familyID, accessToken *string) (string, error) {
	if !bounded(familyID) || !bounded(accessToken) {
		return "", application.ErrInvalid
	}
	if h.Sessions == nil {
		return "", application.ErrUnavailable
	}
	owner, err := h.Sessions(ctx, *familyID, *accessToken)
	if errors.Is(err, httpapi.ErrProofUnavailable) {
		return "", application.ErrUnavailable
	}
	if err != nil || owner == "" {
		return "", application.ErrAuth
	}
	return owner, nil
}

func (h *Handler) owner(ctx context.Context, p proof) (string, error) {
	session := p.FamilyID != nil || p.AccessToken != nil
	if session == (p.HelpdeskToken != nil) {
		return "", application.ErrInvalid
	}
	if session {
		return h.session(ctx, p.FamilyID, p.AccessToken)
	}
	if !bounded(p.HelpdeskToken) {
		return "", application.ErrInvalid
	}
	return h.Service.SessionAccount(ctx, *p.HelpdeskToken)
}

// decode reads the body and proves the account named by it.
func (h *Handler) decode(w http.ResponseWriter, r *http.Request, dto any, p *proof) (string, bool) {
	err := read(r, dto)
	var owner string
	if err == nil {
		owner, err = h.owner(r.Context(), *p)
	}
	if err != nil {
		fail(w, r, err)
		return "", false
	}
	return owner, true
}

func (h *Handler) filter(owner string) string {
	return httpapi.FilterHash("helpdesk-v1", h.Origin, owner)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		proof
		Cursor *string `json:"cursor,omitempty"`
		Limit  *int    `json:"limit,omitempty"`
	}
	owner, ok := h.decode(w, r, &dto, &dto.proof)
	if !ok {
		return
	}
	limit := defaultListLimit
	if dto.Limit != nil {
		limit = *dto.Limit
	}
	after, valid := h.position(dto.Cursor, h.filter(owner))
	if limit < 1 || limit > maxListLimit || !valid {
		fail(w, r, application.ErrInvalid)
		return
	}
	reports, next, open, err := h.Service.List(r.Context(), owner, after, limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	answer := struct {
		Items      []summaryJSON `json:"items"`
		NextCursor *string       `json:"next_cursor"`
		OpenCount  int           `json:"open_count"`
		OpenLimit  int           `json:"open_limit"`
	}{Items: []summaryJSON{}, OpenCount: open, OpenLimit: openLimit}
	for _, item := range reports {
		answer.Items = append(answer.Items, summary(item))
	}
	if next != nil {
		cursor := seal(h.CursorSecret, h.filter(owner), *next)
		answer.NextCursor = &cursor
	}
	write(w, r, http.StatusOK, answer)
}

// position opens an optional cursor of this list.
func (h *Handler) position(cursor *string, filter string) (*application.Position, bool) {
	if cursor == nil {
		return nil, true
	}
	if *cursor == "" || len(*cursor) > maxCursor {
		return nil, false
	}
	return open(h.CursorSecret, *cursor, filter)
}

func seal(secret []byte, filter string, at application.Position) string {
	return httpapi.Seal(secret, filter, at.At.UTC().Format(time.RFC3339Nano)+" "+at.ID, time.Now())
}

func open(secret []byte, cursor, filter string) (*application.Position, bool) {
	key, err := httpapi.Open(secret, cursor, filter, time.Now())
	if err != nil {
		return nil, false
	}
	instant, id, _ := strings.Cut(key, " ")
	at, err := time.Parse(time.RFC3339Nano, instant)
	if _, ok := application.UUID(id); err != nil || !ok {
		return nil, false
	}
	return &application.Position{At: at, ID: id}, true
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		proof
		ClientToken string    `json:"client_token"`
		Category    string    `json:"category"`
		Subject     string    `json:"subject"`
		Body        string    `json:"body"`
		AppVersion  *string   `json:"app_version"`
		OSVersion   *string   `json:"os_version"`
		DeviceModel *string   `json:"device_model"`
		FileIDs     *[]string `json:"file_ids"`
	}
	owner, ok := h.decode(w, r, &dto, &dto.proof)
	if !ok {
		return
	}
	if dto.AppVersion == nil || dto.OSVersion == nil || dto.DeviceModel == nil || dto.FileIDs == nil {
		fail(w, r, application.ErrInvalid)
		return
	}
	created, err := h.Service.CreateReport(r.Context(), owner, application.ReportInput{
		ClientToken: dto.ClientToken, Category: dto.Category, Subject: dto.Subject, Body: dto.Body,
		AppVersion: *dto.AppVersion, OSVersion: *dto.OSVersion, DeviceModel: *dto.DeviceModel, FileIDs: *dto.FileIDs,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusCreated, h.report(created))
}

// reportAction serves the two routes that carry only their proof.
func (h *Handler) reportAction(w http.ResponseWriter, r *http.Request, act func(context.Context, string, string) (application.Report, error)) {
	var dto proof
	owner, ok := h.decode(w, r, &dto, &dto)
	if !ok {
		return
	}
	got, err := act(r.Context(), owner, chi.URLParam(r, "report_id"))
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, h.report(got))
}

func (h *Handler) readReport(w http.ResponseWriter, r *http.Request) {
	h.reportAction(w, r, h.Service.Read)
}

func (h *Handler) closeReport(w http.ResponseWriter, r *http.Request) {
	h.reportAction(w, r, h.Service.Close)
}

func (h *Handler) reply(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		proof
		ClientToken string    `json:"client_token"`
		Body        string    `json:"body"`
		FileIDs     *[]string `json:"file_ids"`
	}
	owner, ok := h.decode(w, r, &dto, &dto.proof)
	if !ok {
		return
	}
	if dto.FileIDs == nil {
		fail(w, r, application.ErrInvalid)
		return
	}
	got, err := h.Service.Reply(r.Context(), owner, chi.URLParam(r, "report_id"),
		application.ReplyInput{ClientToken: dto.ClientToken, Body: dto.Body, FileIDs: *dto.FileIDs})
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusCreated, h.report(got))
}

type partJSON struct {
	Index    int     `json:"index"`
	Length   int64   `json:"length"`
	Received bool    `json:"received"`
	URL      *string `json:"url"`
}

func (h *Handler) reserve(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		proof
		ClientToken string `json:"client_token"`
		Kind        string `json:"kind"`
		Bytes       int64  `json:"bytes"`
		SHA256      string `json:"sha256"`
	}
	owner, ok := h.decode(w, r, &dto, &dto.proof)
	if !ok {
		return
	}
	upload, err := h.Service.Reserve(r.Context(), owner,
		application.Declaration{ClientToken: dto.ClientToken, Kind: dto.Kind, Bytes: dto.Bytes, SHA256: dto.SHA256})
	if err != nil {
		fail(w, r, err)
		return
	}
	parts := make([]partJSON, len(upload.Parts))
	for i, p := range upload.Parts {
		parts[i] = partJSON{Index: p.Index, Length: p.Length, Received: p.Received}
		if p.URL != "" {
			parts[i].URL = &p.URL
		}
	}
	write(w, r, http.StatusCreated, map[string]any{
		"file_id": upload.FileID, "state": upload.State, "part_bytes": partBytes,
		"expires_at": stamp(upload.ExpiresAt), "parts": parts,
	})
}

// fileAction serves the routes of one owned file that carry only their proof.
func fileAction[T any](h *Handler, w http.ResponseWriter, r *http.Request, status int,
	act func(context.Context, string, string) (T, error), answer func(T) any) {
	var dto proof
	owner, ok := h.decode(w, r, &dto, &dto)
	if !ok {
		return
	}
	got, err := act(r.Context(), owner, chi.URLParam(r, "file_id"))
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, status, answer(got))
}

func (h *Handler) fileAnswer(f application.File) any { return h.ownerFile(f) }

func (h *Handler) complete(w http.ResponseWriter, r *http.Request) {
	fileAction(h, w, r, http.StatusAccepted, h.Service.Complete, h.fileAnswer)
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	fileAction(h, w, r, http.StatusOK, h.Service.Status, h.fileAnswer)
}

func (h *Handler) link(w http.ResponseWriter, r *http.Request) {
	fileAction(h, w, r, http.StatusOK, h.Service.Link, func(link application.Link) any {
		return linkJSON{URL: link.URL, ExpiresAt: stamp(link.ExpiresAt)}
	})
}

func (h *Handler) createCode(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID    *string `json:"family_id"`
		AccessToken *string `json:"access_token"`
	}
	if err := read(r, &dto); err != nil {
		fail(w, r, err)
		return
	}
	owner, err := h.session(r.Context(), dto.FamilyID, dto.AccessToken)
	if err != nil {
		fail(w, r, err)
		return
	}
	code, expires, err := h.Service.CreateCode(r.Context(), owner, *dto.FamilyID)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusCreated, map[string]string{"code": code, "expires_at": stamp(expires)})
}

func (h *Handler) openSession(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Code string `json:"code"`
	}
	err := read(r, &dto)
	if err == nil && (dto.Code == "" || len(dto.Code) > 32) {
		err = application.ErrInvalid
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	session, err := h.Service.OpenSession(r.Context(), dto.Code)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusCreated, map[string]any{
		"helpdesk_token": session.Token, "expires_at": stamp(session.ExpiresAt), "public_name": nameOrNil(session.PublicName),
	})
}

func (h *Handler) endSession(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		HelpdeskToken *string `json:"helpdesk_token"`
	}
	err := read(r, &dto)
	if err == nil && !bounded(dto.HelpdeskToken) {
		err = application.ErrInvalid
	}
	if err == nil {
		err = h.Service.EndSession(r.Context(), *dto.HelpdeskToken)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	noContent(w)
}
