package httpserver

import (
	"bytes"
	"io"
	"net/http"
	"strings"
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
