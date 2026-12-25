package http

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
)

const (
	partBytes = domain.PartBytes
	openLimit = domain.MaxOpenReports
)

const (
	// Each place holds one part, or one whole file, in memory.
	uploadPlaces   = 4
	downloadPlaces = 4
	// placeWait keeps a short burst waiting instead of failing it.
	placeWait = 2 * time.Second
	// partDeadline is how long a slow connection may take to send one part.
	partDeadline = 30 * time.Second
	// contentDeadline is how long a slow connection may take to read one file.
	contentDeadline = 2 * time.Minute
)

type places chan struct{}

func newPlaces(count int) places { return make(places, count) }

func (p places) take(ctx context.Context) (release func(), ok bool) {
	wait := time.NewTimer(placeWait)
	defer wait.Stop()
	select {
	case p <- struct{}{}:
		return func() { <-p }, true
	case <-ctx.Done():
	case <-wait.C:
	}
	return nil, false
}

func busy(w http.ResponseWriter, r *http.Request) {
	retryAfter(w, placeWait)
	fail(w, r, application.ErrUnavailable)
}

func (h *Handler) part(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	target, err := h.Service.Part(r.Context(), chi.URLParam(r, "file_id"), chi.URLParam(r, "index"),
		query.Get("expires"), query.Get("token"))
	if err != nil {
		fail(w, r, err)
		return
	}
	if r.ContentLength > partBytes {
		fail(w, r, application.ErrTooLarge)
		return
	}
	if target.Received {
		noContent(w)
		return
	}
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/octet-stream" {
		fail(w, r, application.ErrInvalid)
		return
	}
	release, ok := h.uploads.take(r.Context())
	if !ok {
		busy(w, r)
		return
	}
	defer release()
	// A part takes longer to arrive than the server's read timeout allows.
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Now().Add(partDeadline))
	_ = controller.SetWriteDeadline(time.Now().Add(partDeadline + 5*time.Second))
	data, err := io.ReadAll(io.LimitReader(r.Body, partBytes+1))
	var limit *http.MaxBytesError
	switch {
	case errors.As(err, &limit), len(data) > partBytes:
		fail(w, r, application.ErrTooLarge)
		return
	case err != nil:
		fail(w, r, application.ErrInvalid)
		return
	}
	if err := h.Service.StorePart(r.Context(), target, data); err != nil {
		fail(w, r, err)
		return
	}
	noContent(w)
}

func (h *Handler) content(w http.ResponseWriter, r *http.Request) {
	release, ok := h.downloads.take(r.Context())
	if !ok {
		busy(w, r)
		return
	}
	defer release()
	query := r.URL.Query()
	content, err := h.Service.Content(r.Context(), chi.URLParam(r, "file_id"), query.Get("expires"), query.Get("token"))
	if err != nil {
		fail(w, r, err)
		return
	}
	serve(w, r, content)
}

// serve writes processed bytes as the only type they may be read as, under a
// name the server chose (B-BR-HELP-04).
func serve(w http.ResponseWriter, r *http.Request, content application.Content) {
	name := "arquivo.jpg"
	if content.Kind == domain.Recording {
		name = "gravacao.mp4"
	}
	header := w.Header()
	header.Del("ETag")
	header.Set("Content-Type", application.ContentType(content.Kind))
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Disposition", `inline; filename="`+name+`"`)
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("Accept-Ranges", "bytes")
	// Several ranges would answer as a multipart document; one is enough to
	// seek in a recording.
	if strings.Contains(r.Header.Get("Range"), ",") {
		r.Header.Del("Range")
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(contentDeadline))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(content.Data))
}
