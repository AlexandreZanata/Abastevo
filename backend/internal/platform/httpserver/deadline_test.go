package httpserver

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A tenth of the production times: the work must end while its answer can
// still be written. Otherwise the reader gets a cut connection.
func TestAnExpiredRequestStillGetsAnAnswer(t *testing.T) {
	opts := testOptions(&bytes.Buffer{})
	opts.RequestTimeout, opts.WriteTimeout = DefaultRequestTimeout/10, DefaultWriteTimeout/10
	srv := startTestServer(t, opts, func(r Router) {
		r.Use(AnswerExpired)
		r.Get("/spoken", func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
			http.Error(w, "late", http.StatusInternalServerError)
		})
		r.Get("/silent", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	})
	for path, want := range map[string]int{"/spoken": http.StatusInternalServerError, "/silent": http.StatusServiceUnavailable} {
		resp, err := http.Get("http://" + srv.Addr().String() + path)
		if err != nil {
			t.Fatalf("%s: the reader got no answer: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s: status %d, want %d", path, resp.StatusCode, want)
		}
		if path == "/silent" && (resp.Header.Get("Retry-After") == "" || resp.Header.Get("Cache-Control") != "no-store" ||
			!strings.Contains(string(body), `"code":"request.timeout"`)) {
			t.Fatalf("silent: %v %s", resp.Header, body)
		}
	}
}

func TestAnInvertedDeadlineIsRefusedAtStartup(t *testing.T) {
	opts := testOptions(&bytes.Buffer{})
	opts.RequestTimeout = opts.WriteTimeout
	if srv, err := New(opts, http.NewServeMux()); err == nil {
		srv.listener.Close()
		t.Fatal("a request may outlive the time its answer can be written")
	}
}

func TestARouteMayKeepItsOwnDeadline(t *testing.T) {
	opts := testOptions(&bytes.Buffer{})
	opts.RequestTimeout = time.Second
	opts.Deadline = func(r *http.Request) time.Duration {
		if r.URL.Path == "/transfer" {
			return time.Minute
		}
		return 0
	}
	left := make(chan time.Duration, 1)
	measure := func(_ http.ResponseWriter, r *http.Request) {
		deadline, _ := r.Context().Deadline()
		left <- time.Until(deadline)
	}
	srv := startTestServer(t, opts, func(r Router) {
		r.Get("/transfer", measure)
		r.Get("/work", measure)
	})
	for path, want := range map[string]time.Duration{"/transfer": time.Minute, "/work": time.Second} {
		resp, err := http.Get("http://" + srv.Addr().String() + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := <-left; got > want || got < want/2 {
			t.Fatalf("%s has %v left, want about %v", path, got, want)
		}
	}
}

// A file on a slow connection leaves the server for longer than WriteTimeout.
// Only a route with its own deadline gets that time, for one request.
func TestARouteWithALongDeadlineMayAnswerASlowReader(t *testing.T) {
	opts := testOptions(&bytes.Buffer{})
	opts.RequestTimeout, opts.ReadTimeout, opts.WriteTimeout = 100*time.Millisecond, 400*time.Millisecond, 400*time.Millisecond
	opts.Deadline = func(r *http.Request) time.Duration {
		switch r.URL.Path {
		case "/file":
			return 20 * time.Second
		case "/late":
			return 600 * time.Millisecond
		}
		return 0
	}
	size := 32 << 20 // more than both sockets hold
	answer := func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, size)) }
	srv := startTestServer(t, opts, func(r Router) {
		r.Use(AnswerExpired)
		r.Get("/file", answer)
		r.Get("/work", answer)
		r.Get("/late", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	})
	client := &http.Client{Transport: &http.Transport{MaxConnsPerHost: 1}}
	defer client.CloseIdleConnections()
	for _, step := range []struct {
		path   string
		status int
		whole  bool
	}{{"/file", http.StatusOK, true}, {"/work", http.StatusOK, false}, {"/late", http.StatusServiceUnavailable, false}} {
		resp, err := client.Get("http://" + srv.Addr().String() + step.path)
		if err != nil {
			t.Fatalf("%s: the reader got no answer: %v", step.path, err)
		}
		time.Sleep(2 * opts.WriteTimeout)
		got, err := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != step.status || (got == int64(size) && err == nil) != step.whole {
			t.Errorf("%s: status %d, %d bytes, %v", step.path, resp.StatusCode, got, err)
		}
	}
}

// The shared cache runs a handler on a context of its own with the same
// deadline. Its timer may fire first, and the answer must still not be an
// empty 200.
func TestAHandlerThatEndsOnADerivedDeadlineIsAnsweredToo(t *testing.T) {
	handler := AnswerExpired(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		deadline, _ := r.Context().Deadline()
		derived, cancel := context.WithDeadline(context.WithoutCancel(r.Context()), deadline)
		defer cancel()
		<-derived.Done()
	}))
	var readers sync.WaitGroup
	var empty atomic.Int64
	for range 100 {
		readers.Go(func() {
			for range 20 {
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Millisecond)
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil))
				cancel()
				if w.Code != http.StatusServiceUnavailable {
					empty.Add(1)
				}
			}
		})
	}
	if readers.Wait(); empty.Load() != 0 {
		t.Fatalf("%d of 2000 expired requests got an empty success", empty.Load())
	}
}

func TestAReaderWhoLeftIsNotCountedAsATimeout(t *testing.T) {
	ctx, leave := context.WithTimeout(t.Context(), time.Minute)
	leave()
	w := httptest.NewRecorder()
	AnswerExpired(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil))
	if w.Body.Len() != 0 {
		t.Fatalf("answered %d %s", w.Code, w.Body)
	}
}
