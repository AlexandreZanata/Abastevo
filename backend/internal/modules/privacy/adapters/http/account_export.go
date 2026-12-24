package http

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	privacydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

// The two reads of an export. The download is the only route whose answer can
// be large.
const (
	AccountExportStatusPath   = "/v1/accounts/exports/status"
	AccountExportDownloadPath = "/v1/accounts/exports/download"
)

const (
	// accountExportWriteDeadline bounds one blocked write. Once the send
	// buffer is full (up to 4 MB) a write returns only after a large share of
	// it has drained, so this is far longer than one part needs by itself.
	accountExportWriteDeadline = 2 * time.Minute
	// accountExportReadTimeout bounds the database read of one later part.
	accountExportReadTimeout = 10 * time.Second
)

// AccountExportHandler serves the account data export of a session owner
// (B-BR-EXP-01, EXP-07).
type AccountExportHandler struct {
	Ports privacyapp.AccountExportPorts
	// Authenticate returns the account of a live session, or writes the
	// refusal and returns false.
	Authenticate func(w http.ResponseWriter, r *http.Request, familyID, accessToken string) (string, bool)
	// Downloads bounds the downloads of one account.
	Downloads *readlimit.Allowance[string]
}

// RegisterRoutes mounts the three account export paths.
func (h AccountExportHandler) RegisterRoutes(r chi.Router) {
	r.Post("/v1/accounts/exports", h.request)
	r.Post(AccountExportStatusPath, h.status)
	r.Post(AccountExportDownloadPath, h.download)
}

type accountExportDTO struct {
	FamilyID    string `json:"family_id"`
	AccessToken string `json:"access_token"`
	ExportID    string `json:"export_id"`
}

// owner reads the body and resolves the account from the session alone.
func (h AccountExportHandler) owner(w http.ResponseWriter, r *http.Request) (string, accountExportDTO, bool) {
	w.Header().Set("Cache-Control", "no-store")
	var dto accountExportDTO
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err == nil && kind == "application/json" {
		var raw []byte
		if raw, err = httpapi.ReadBody(r, 4<<10); err == nil {
			err = httpapi.DecodeJSON(raw, &dto)
		}
	}
	if err != nil || kind != "application/json" || dto.FamilyID == "" || dto.AccessToken == "" || len(dto.ExportID) > 36 {
		badAccountExport(w, r)
		return "", dto, false
	}
	account, ok := h.Authenticate(w, r, dto.FamilyID, dto.AccessToken)
	return account, dto, ok
}

func badAccountExport(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, r, http.StatusBadRequest, "account.bad-body", "malformed account request", nil)
}

type accountExportJSON struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Format      string `json:"format"`
	RequestedAt string `json:"requested_at"`
	ReadyAt     string `json:"ready_at,omitempty"`
	ExpiresAt   string `json:"expires_at,omitempty"`
	SizeBytes   int64  `json:"size_bytes,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
}

func writeAccountExport(w http.ResponseWriter, r *http.Request, status int, e privacydomain.AccountExport, expired, replayed bool) {
	out := accountExportJSON{ID: e.ID, Status: e.Status, Format: privacydomain.AccountExportFormat, RequestedAt: e.RequestedAt.UTC().Format(time.RFC3339)}
	if e.Status == privacydomain.StatusReady {
		out.ReadyAt, out.ExpiresAt = e.ReadyAt.UTC().Format(time.RFC3339), e.ExpiresAt.UTC().Format(time.RFC3339)
		out.SizeBytes, out.SHA256 = e.SizeBytes, e.SHA256
	}
	if expired {
		out.Status, out.SizeBytes, out.SHA256 = "EXPIRED", 0, ""
	}
	raw, _ := json.Marshal(map[string]any{"export": out, "replayed": replayed})
	httpapi.WriteJSON(w, r, status, "no-store", raw)
}

func failAccountExport(w http.ResponseWriter, r *http.Request, err error) {
	var limit privacydomain.ExportLimitError
	switch {
	case errors.As(err, &limit):
		w.Header().Set("Retry-After", readlimit.RetryAfter(limit.RetryAfter))
		httpapi.WriteError(w, r, http.StatusTooManyRequests, "account.export-limit", "export limit reached, retry later", nil)
	case errors.Is(err, privacydomain.ErrNotFound):
		httpapi.WriteError(w, r, http.StatusNotFound, "account.export-not-found", "export not found", nil)
	case errors.Is(err, privacydomain.ErrBadState):
		httpapi.WriteError(w, r, http.StatusConflict, "account.export-not-ready", "export is not ready", nil)
	case errors.Is(err, privacydomain.ErrExpired):
		httpapi.WriteError(w, r, http.StatusGone, "account.export-expired", "export expired, request a new one", nil)
	case errors.Is(err, privacydomain.ErrExportGone):
		httpapi.WriteError(w, r, http.StatusUnauthorized, "account.session-invalid", "valid account proof required", nil)
	default:
		w.Header().Set("Retry-After", "5")
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "account.unavailable", "account service unavailable", nil)
	}
}

func (h AccountExportHandler) request(w http.ResponseWriter, r *http.Request) {
	account, dto, ok := h.owner(w, r)
	if !ok {
		return
	}
	if dto.ExportID != "" {
		badAccountExport(w, r)
		return
	}
	got, replayed, err := privacyapp.RequestAccountExport(r.Context(), h.Ports, account)
	if err != nil {
		failAccountExport(w, r, err)
		return
	}
	writeAccountExport(w, r, http.StatusAccepted, got, false, replayed)
}

func (h AccountExportHandler) status(w http.ResponseWriter, r *http.Request) {
	account, dto, ok := h.owner(w, r)
	if !ok {
		return
	}
	got, expired, err := privacyapp.AccountExportStatus(r.Context(), h.Ports, account, dto.ExportID)
	if err != nil {
		failAccountExport(w, r, err)
		return
	}
	writeAccountExport(w, r, http.StatusOK, got, expired, false)
}

// download sends the stored parts one at a time, so neither memory nor a
// database connection is held while a slow client reads. A part that is gone
// midway leaves the answer shorter than its declared length. After the first
// part the request time limit no longer applies; each part has its own
// (B-BR-EXP-11).
func (h AccountExportHandler) download(w http.ResponseWriter, r *http.Request) {
	account, dto, ok := h.owner(w, r)
	if !ok {
		return
	}
	if dto.ExportID == "" {
		badAccountExport(w, r)
		return
	}
	got, err := privacyapp.OpenAccountExport(r.Context(), h.Ports, account, dto.ExportID)
	if err != nil {
		failAccountExport(w, r, err)
		return
	}
	if h.Downloads != nil {
		if wait := h.Downloads.Spend(account); wait > 0 {
			failAccountExport(w, r, privacydomain.ExportLimitError{RetryAfter: wait})
			return
		}
	}
	part, err := h.Ports.Store.Chunk(r.Context(), got, 0)
	if err != nil {
		failAccountExport(w, r, err)
		return
	}
	header := w.Header()
	header.Set("Content-Type", "application/json")
	header.Set("Content-Disposition", `attachment; filename="abastevo-account-export.json"`)
	header.Set("Content-Length", strconv.FormatInt(got.SizeBytes, 10))
	header.Set("X-Content-SHA256", got.SHA256)
	header.Set("X-Content-Type-Options", "nosniff")
	control := http.NewResponseController(w)
	for seq := 0; ; {
		// Unsupported by some writers, which then keep the server's deadline.
		_ = control.SetWriteDeadline(time.Now().Add(accountExportWriteDeadline))
		if _, err := w.Write(part); err != nil {
			return
		}
		if seq++; seq == got.Chunks {
			return
		}
		if part, err = h.nextPart(r.Context(), got, seq); err != nil {
			return
		}
	}
}

// nextPart reads one later part. A client that went away is noticed by the
// next write, not by this context.
func (h AccountExportHandler) nextPart(ctx context.Context, e privacydomain.AccountExport, seq int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), accountExportReadTimeout)
	defer cancel()
	return h.Ports.Store.Chunk(ctx, e, seq)
}
