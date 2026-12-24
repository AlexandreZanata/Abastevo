package http

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	privacydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

// downloadStore serves one ready export from memory. Only Find and Chunk are
// used by a download.
type downloadStore struct {
	privacyapp.AccountExportStore
	export privacydomain.AccountExport
	part   []byte
	chunk  func(ctx context.Context, seq int) error
	reads  []int
}

func (s *downloadStore) Find(context.Context, string, string) (privacydomain.AccountExport, error) {
	return s.export, nil
}

func (s *downloadStore) Chunk(ctx context.Context, _ privacydomain.AccountExport, seq int) ([]byte, error) {
	s.reads = append(s.reads, seq)
	if s.chunk != nil {
		if err := s.chunk(ctx, seq); err != nil {
			return nil, err
		}
	}
	return s.part, ctx.Err()
}

func readyExport(parts int) *downloadStore {
	part := bytes.Repeat([]byte("a"), privacydomain.AccountExportChunkBytes)
	return &downloadStore{part: part, export: privacydomain.AccountExport{ID: "export", AccountID: "owner",
		Status: privacydomain.StatusReady, Chunks: parts, SizeBytes: int64(parts * len(part)), ExpiresAt: time.Now().Add(time.Hour)}}
}

func exportRoutes(store *downloadStore, limit time.Duration) http.Handler {
	r := chi.NewRouter()
	if limit > 0 {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx, cancel := context.WithTimeout(r.Context(), limit)
				defer cancel()
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
	}
	AccountExportHandler{
		Ports:        privacyapp.AccountExportPorts{Store: store},
		Authenticate: func(http.ResponseWriter, *http.Request, string, string) (string, bool) { return "owner", true },
		Downloads:    readlimit.NewAllowance[string](100, time.Minute, nil),
	}.RegisterRoutes(r)
	return r
}

const downloadBody = `{"family_id":"f","access_token":"a","export_id":"export"}`

func fetch(t *testing.T, h http.Handler) (int64, int64, error) {
	t.Helper()
	server := httptest.NewServer(h)
	defer server.Close()
	response, err := http.Post(server.URL+AccountExportDownloadPath, "application/json", strings.NewReader(downloadBody))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	read, err := io.Copy(io.Discard, response.Body)
	return read, response.ContentLength, err
}

// The request time limit bounds the database work before the first byte, not
// how long a slow client takes (B-BR-EXP-11).
func TestAccountExportDownloadOutlivesTheRequestLimit(t *testing.T) {
	store := readyExport(4)
	store.chunk = func(_ context.Context, seq int) error {
		if seq > 0 {
			time.Sleep(60 * time.Millisecond)
		}
		return nil
	}
	read, declared, err := fetch(t, exportRoutes(store, 100*time.Millisecond))
	if err != nil || read != declared || declared != 4*privacydomain.AccountExportChunkBytes {
		t.Fatal("download cut short", read, declared, err)
	}
}

// Parts removed by a newer export, retention or erasure never leave an answer
// that looks complete (B-BR-EXP-11).
func TestAccountExportDownloadOfRemovedBytesEndsShort(t *testing.T) {
	store := readyExport(4)
	store.chunk = func(_ context.Context, seq int) error {
		if seq == 2 {
			return privacydomain.ErrExpired
		}
		return nil
	}
	read, declared, err := fetch(t, exportRoutes(store, 0))
	if !errors.Is(err, io.ErrUnexpectedEOF) || read >= declared {
		t.Fatal("truncation not visible to the client", read, declared, err)
	}
}

// failingWriter is a client that went away after one part.
type failingWriter struct {
	http.ResponseWriter
	writes int
}

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.writes++; w.writes > 1 {
		return 0, errors.New("client gone")
	}
	return len(p), nil
}

// One part is read at a time, and none after the client went away.
func TestAccountExportDownloadReadsOnePartPerWrite(t *testing.T) {
	store := readyExport(100)
	w := &failingWriter{ResponseWriter: httptest.NewRecorder()}
	request := httptest.NewRequest(http.MethodPost, AccountExportDownloadPath, strings.NewReader(downloadBody))
	request.Header.Set("Content-Type", "application/json")
	exportRoutes(store, 0).ServeHTTP(w, request)
	if len(store.reads) != 2 || w.writes != 2 {
		t.Fatal("parts read ahead of the client", store.reads, w.writes)
	}
}

// A write blocks until the client has drained a good part of the send buffer,
// which on a weak link takes far longer than one part alone needs. A client
// that is slow but still there gets the whole document (B-BR-EXP-11).
func TestAccountExportDownloadWaitsForASlowClient(t *testing.T) {
	store := readyExport(64)
	server := httptest.NewServer(exportRoutes(store, 0))
	defer server.Close()
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
		if tcp, ok := conn.(*net.TCPConn); ok {
			err = tcp.SetReadBuffer(64 << 10)
		}
		return conn, err
	}}}
	response, err := client.Post(server.URL+AccountExportDownloadPath, "application/json", strings.NewReader(downloadBody))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	first, err := io.CopyN(io.Discard, response.Body, 1<<10)
	if err != nil {
		t.Fatal(err)
	}
	// Longer than the old limit of one part, far below the present one.
	time.Sleep(12 * time.Second)
	rest, err := io.Copy(io.Discard, response.Body)
	if err != nil || first+rest != response.ContentLength {
		t.Fatal("slow client cut off", first+rest, response.ContentLength, err)
	}
}
