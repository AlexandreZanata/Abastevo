// Package http serves the helpdesk (contracts/openapi/v1.yaml): the owner
// routes of an account or computer session, the capability transfers and the
// support routes of the administration.
package http

import (
	"encoding/json"
	"errors"
	"math"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// A message is at most 4000 characters; JSON escapes can cost twelve bytes
// for each.
const maxBody = 64 << 10

func refusal(err error) (int, string) {
	switch {
	case errors.Is(err, application.ErrInvalid):
		return http.StatusBadRequest, "invalid"
	case errors.Is(err, application.ErrAuth):
		return http.StatusUnauthorized, "auth-required"
	case errors.Is(err, application.ErrForbidden):
		return http.StatusForbidden, "auth-required"
	case errors.Is(err, application.ErrNotFound):
		return http.StatusNotFound, "not-found"
	case errors.Is(err, application.ErrConflict):
		return http.StatusConflict, "conflict"
	case errors.Is(err, application.ErrOpenLimit):
		return http.StatusConflict, "open-limit"
	case errors.Is(err, application.ErrTooLarge):
		return http.StatusRequestEntityTooLarge, "too-large"
	case errors.Is(err, application.ErrRateLimited):
		return http.StatusTooManyRequests, "rate-limited"
	case errors.Is(err, application.ErrStorageFull):
		return http.StatusTooManyRequests, "storage-full"
	}
	return http.StatusServiceUnavailable, "unavailable"
}

func retryAfter(w http.ResponseWriter, after time.Duration) {
	w.Header().Set("Retry-After", strconv.FormatInt(max(1, int64(math.Ceil(after.Seconds()))), 10))
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	status, code := refusal(err)
	var wait application.Wait
	if errors.As(err, &wait) {
		retryAfter(w, wait.After)
	}
	if status == http.StatusServiceUnavailable {
		httpapi.NoteFailure(r.Context(), err)
	}
	writeError(w, r, status, code)
}

// idle answers while the helpdesk is switched off or every place is taken.
// Neither is a failure, so it leaves no cause for the log.
func idle(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusServiceUnavailable, "unavailable")
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code string) {
	httpapi.WriteError(w, r, status, "helpdesk."+code, "helpdesk request unavailable or refused", nil)
}

func write(w http.ResponseWriter, r *http.Request, status int, value any) {
	raw, err := json.Marshal(value)
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Del("ETag")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func noContent(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// read decodes one bounded strict JSON object.
func read(r *http.Request, dst any) error {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		return application.ErrInvalid
	}
	raw, err := httpapi.ReadBody(r, maxBody)
	var limit *http.MaxBytesError
	if errors.Is(err, httpapi.ErrBodyTooLarge) || errors.As(err, &limit) {
		return application.ErrTooLarge
	}
	if err != nil || httpapi.DecodeJSON(raw, dst) != nil {
		return application.ErrInvalid
	}
	return nil
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func stampOrNil(t *time.Time) *string {
	if t == nil {
		return nil
	}
	out := stamp(*t)
	return &out
}

func nameOrNil(name string) *string {
	if name == "" {
		return nil
	}
	return &name
}

type summaryJSON struct {
	ID            string `json:"id"`
	Number        int64  `json:"number"`
	Category      string `json:"category"`
	Subject       string `json:"subject"`
	Status        string `json:"status"`
	Unread        bool   `json:"unread"`
	CreatedAt     string `json:"created_at"`
	LastMessageAt string `json:"last_message_at"`
	lastMessageJSON
}

// lastMessageJSON describes the last message of a report in a summary.
type lastMessageJSON struct {
	Author  string `json:"last_message_author"`
	Preview string `json:"last_message_preview"`
}

func lastMessage(r application.Report) lastMessageJSON {
	return lastMessageJSON{Author: r.LastAuthor, Preview: r.LastPreview}
}

func summary(r application.Report) summaryJSON {
	return summaryJSON{
		ID: r.ID, Number: r.Number, Category: string(r.Category), Subject: r.Subject, Status: string(r.Status),
		Unread: r.Unread, CreatedAt: stamp(r.CreatedAt), LastMessageAt: stamp(r.LastMessageAt), lastMessageJSON: lastMessage(r),
	}
}

type fileJSON struct {
	ID             string           `json:"id"`
	Kind           domain.Kind      `json:"kind"`
	State          domain.FileState `json:"state"`
	Bytes          int64            `json:"bytes"`
	Width          int              `json:"width"`
	Height         int              `json:"height"`
	DurationMillis int64            `json:"duration_ms"`
	// ThumbnailURL is in the owner's answers only.
	ThumbnailURL string `json:"thumbnail_url,omitempty"`
}

func file(f application.File) fileJSON {
	return fileJSON{
		ID: f.ID, Kind: f.Kind, State: f.State, Bytes: f.Bytes,
		Width: f.Width, Height: f.Height, DurationMillis: f.DurationMillis,
	}
}

type messageJSON struct {
	ID        string     `json:"id"`
	Author    string     `json:"author"`
	Body      string     `json:"body"`
	CreatedAt string     `json:"created_at"`
	Files     []fileJSON `json:"files"`
}

// message writes one message, its files as the caller's side sees them.
func message(m application.Message, show func(application.File) fileJSON) messageJSON {
	out := messageJSON{ID: m.ID, Author: m.Author, Body: m.Body, CreatedAt: stamp(m.CreatedAt), Files: []fileJSON{}}
	for _, f := range m.Files {
		out.Files = append(out.Files, show(f))
	}
	return out
}

type reportJSON struct {
	Report      summaryJSON   `json:"report"`
	AppVersion  string        `json:"app_version"`
	OSVersion   string        `json:"os_version"`
	DeviceModel string        `json:"device_model"`
	ClosedAt    *string       `json:"closed_at"`
	Messages    []messageJSON `json:"messages"`
}

// ownerFile adds what only the owner is answered: the address of the small
// copy of a ready picture.
func (h *Handler) ownerFile(f application.File) fileJSON {
	out := file(f)
	if f.State == domain.Ready && f.HasThumbnail {
		out.ThumbnailURL = h.Service.ThumbnailAddress(f.ID)
	}
	return out
}

// report writes a report as its owner sees it.
func (h *Handler) report(r application.Report) reportJSON {
	out := reportJSON{
		Report: summary(r), AppVersion: r.AppVersion, OSVersion: r.OSVersion, DeviceModel: r.DeviceModel,
		ClosedAt: stampOrNil(r.ClosedAt), Messages: []messageJSON{},
	}
	for _, m := range r.Messages {
		out.Messages = append(out.Messages, message(m, h.ownerFile))
	}
	return out
}

type linkJSON struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
}
