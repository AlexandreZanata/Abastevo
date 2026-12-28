package http

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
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
	// A part is in memory from its first byte until the storage has it: many
	// may be arriving at once, few may be on their way to the storage.
	readingPlaces = 32
	storingPlaces = 4
	// A file is streamed from the storage, so a download holds no copy of it.
	downloadPlaces = 64
	adminDownloads = 8
	// What one account and one client address may hold at once, so that no
	// single sender takes every place. An app sends one part at a time.
	accountUploads, addressUploads     = 2, 8
	accountDownloads, addressDownloads = 6, 12
	// placeWait keeps a short burst waiting instead of failing it.
	placeWait = 2 * time.Second
	// partDeadline is how long a slow connection may take to send one part.
	partDeadline = 30 * time.Second
	// PartTimeout bounds the whole request of one part.
	PartTimeout = partDeadline + 15*time.Second
	// A download may take contentGrace and one second for each contentRate
	// bytes, so that a slow line finishes the longest recording.
	contentGrace = time.Minute
	contentRate  = 64 << 10
)

// ContentDeadline is how long reading length bytes of a file may take.
func ContentDeadline(length int64) time.Duration {
	return contentGrace + time.Duration(length/contentRate)*time.Second
}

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

// shares counts what each account, or each client address, holds at once.
type shares struct {
	mu    sync.Mutex
	limit int
	held  map[string]int
}

func newShares(limit int) *shares { return &shares{limit: limit, held: map[string]int{}} }

// take refuses at once a holder that has its share; an unnamed one is not
// counted.
func (s *shares) take(holder string) (release func(), ok bool) {
	if holder == "" {
		return func() {}, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held[holder] >= s.limit {
		return nil, false
	}
	s.held[holder]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.held[holder]--; s.held[holder] == 0 {
			delete(s.held, holder)
		}
	}, true
}

// lane is the places of one kind of transfer and the shares of them.
type lane struct {
	accounts, addresses *shares
	all                 places
}

func newLane(account, address, all int) lane {
	return lane{accounts: newShares(account), addresses: newShares(address), all: newPlaces(all)}
}

// take gives a place to a transfer of the account from the address.
func (l lane) take(ctx context.Context, account, address string) (release func(), ok bool) {
	leaveAccount, ok := l.accounts.take(account)
	if !ok {
		return nil, false
	}
	leaveAddress, ok := l.addresses.take(address)
	if !ok {
		leaveAccount()
		return nil, false
	}
	leave, ok := l.all.take(ctx)
	if !ok {
		leaveAddress()
		leaveAccount()
		return nil, false
	}
	return func() {
		leave()
		leaveAddress()
		leaveAccount()
	}, true
}

func (h *Handler) address(r *http.Request) string {
	if h.Client == nil {
		return ""
	}
	return h.Client(r)
}

func busy(w http.ResponseWriter, r *http.Request) {
	retryAfter(w, placeWait)
	fail(w, r, application.ErrUnavailable)
}

func readPartBody(body io.Reader, length int64) ([]byte, error) {
	// Never allocate from an upload header. The server has already checked
	// the reservation. Leave room for the overrun byte and the final EOF
	// probe without growing the buffer or copying a complete part.
	if length < 1 || length > partBytes {
		return nil, application.ErrInvalid
	}
	buf := bytes.NewBuffer(make([]byte, 0, int(length)+1+bytes.MinRead))
	n, err := buf.ReadFrom(io.LimitReader(body, length+1))
	if err == nil && n > length && n <= partBytes {
		// Preserve 413 for oversized chunked bodies without keeping any
		// more bytes of a part that already exceeds its reservation.
		var extra int64
		extra, err = io.Copy(io.Discard, io.LimitReader(body, partBytes+1-n))
		n += extra
	}
	var limit *http.MaxBytesError
	switch {
	case errors.As(err, &limit), n > partBytes:
		return nil, application.ErrTooLarge
	case err != nil || n != length:
		return nil, application.ErrInvalid
	}
	return buf.Bytes(), nil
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
	release, ok := h.arriving.take(r.Context(), target.Account, h.address(r))
	if !ok {
		busy(w, r)
		return
	}
	defer release()
	// A part takes longer to arrive than the server's read timeout allows.
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Now().Add(partDeadline))
	_ = controller.SetWriteDeadline(time.Now().Add(PartTimeout))
	data, err := readPartBody(r.Body, target.Length)
	if err != nil {
		fail(w, r, err)
		return
	}
	stored, ok := h.storing.take(r.Context())
	if !ok {
		busy(w, r)
		return
	}
	defer stored()
	if err := h.Service.StorePart(r.Context(), target, data); err != nil {
		fail(w, r, err)
		return
	}
	noContent(w)
}

func (h *Handler) content(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	// Each variant has its own capability; an unknown one has none.
	read := h.Service.Content
	switch {
	case !query.Has("variant"):
	case query.Get("variant") == application.ThumbnailVariant:
		read = h.Service.ThumbnailContent
	default:
		fail(w, r, application.ErrForbidden)
		return
	}
	content, err := read(r.Context(), chi.URLParam(r, "file_id"), query.Get("expires"), query.Get("token"))
	if err != nil {
		fail(w, r, err)
		return
	}
	release, ok := h.leaving.take(r.Context(), content.Account, h.address(r))
	if !ok {
		busy(w, r)
		return
	}
	defer release()
	send(w, r, h.Service, content, fail)
}

// byteRange is the one range of a file of size bytes that a request asks for.
// What is not one well formed range is answered whole; ok is false when the
// range lies outside the file.
func byteRange(header http.Header, size int64) (start, length int64, partial, ok bool) {
	spec, bytesUnit := strings.CutPrefix(header.Get("Range"), "bytes=")
	first, last, dashed := strings.Cut(strings.TrimSpace(spec), "-")
	// Nothing names a version of the file, so a conditional range is not one.
	if !bytesUnit || !dashed || strings.Contains(spec, ",") || header.Get("If-Range") != "" {
		return 0, size, false, true
	}
	if first == "" {
		suffix, err := strconv.ParseUint(last, 10, 63)
		switch {
		case err != nil:
			return 0, size, false, true
		case suffix == 0:
			return 0, 0, false, false
		}
		length = min(int64(suffix), size)
		return size - length, length, true, true
	}
	from, err := strconv.ParseUint(first, 10, 63)
	if err != nil {
		return 0, size, false, true
	}
	to := size - 1
	if last != "" {
		asked, err := strconv.ParseUint(last, 10, 63)
		if err != nil || asked < from {
			return 0, size, false, true
		}
		to = min(int64(asked), to)
	}
	if int64(from) >= size {
		return 0, 0, false, false
	}
	return int64(from), to - int64(from) + 1, true, true
}

// send streams processed bytes as the only type they may be read as, under a
// name the server chose (B-BR-HELP-04). Nothing is read from the storage that
// the answer does not carry.
func send(w http.ResponseWriter, r *http.Request, service *application.Service, content application.Content,
	refuse func(http.ResponseWriter, *http.Request, error)) {
	header := w.Header()
	start, length, partial, ok := byteRange(r.Header, content.Size)
	if !ok {
		header.Set("Content-Range", fmt.Sprintf("bytes */%d", content.Size))
		header.Set("Cache-Control", "no-store")
		http.Error(w, "range outside the file", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	body, err := service.Open(r.Context(), content, start, length)
	if err != nil {
		refuse(w, r, err)
		return
	}
	defer body.Close()
	name := "arquivo.jpg"
	if content.Kind == domain.Recording {
		name = "gravacao.mp4"
	}
	header.Del("ETag")
	header.Set("Content-Type", application.ContentType(content.Kind))
	header.Set("Content-Length", strconv.FormatInt(length, 10))
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Disposition", `inline; filename="`+name+`"`)
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("Accept-Ranges", "bytes")
	status := http.StatusOK
	if partial {
		header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, start+length-1, content.Size))
		status = http.StatusPartialContent
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(ContentDeadline(length)))
	w.WriteHeader(status)
	// A short copy ends the connection: the announced length was not sent.
	_, _ = io.Copy(w, body)
}
