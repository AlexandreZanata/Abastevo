package sourcehealth

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// asker trusts the test server and keeps the rest of the real client.
func asker(server *httptest.Server) Asker {
	a := NewAsker()
	a.Client.Transport = server.Client().Transport
	return a
}

func TestTheAnswerIsReadUpToItsLimit(t *testing.T) {
	var asked atomic.Int64
	header := "CNPJ;MARCA\n"
	mux := http.NewServeMux()
	serve := func(path string, answer http.HandlerFunc) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			asked.Add(1)
			if r.Method != http.MethodGet || r.Header.Get("User-Agent") != "abastevo-source-health/1" {
				t.Errorf("%s asked by %q with %s", path, r.Header.Get("User-Agent"), r.Method)
			}
			answer(w, r)
		})
	}
	text := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }
	}
	var sent atomic.Int64
	serve("/known", text(header+"1;A"))
	serve("/other", text("<html>em manutenção</html>"))
	serve("/empty", text(""))
	serve("/large", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, header)
		for range 1 << 14 { // 16 MiB that nobody wants
			n, err := w.Write(make([]byte, 1<<10))
			sent.Add(int64(n))
			if err != nil {
				return
			}
		}
	})
	serve("/large-other", text(strings.Repeat("x", 300)+"CNPJ"))
	serve("/gone", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGone) })
	serve("/missing", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	serve("/broken", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	serve("/near", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/known", http.StatusFound) })
	serve("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	server := httptest.NewTLSServer(mux)
	defer server.Close()

	for _, tc := range []struct {
		name    string
		address Address
		want    string
		asked   int64
	}{
		{"the known file", Address{URL: "/known", MaxBytes: 64, Marker: "CNPJ", MarkerAtStart: true}, Answered, 1},
		{"no marker to look for", Address{URL: "/other", MaxBytes: 64}, Answered, 1},
		{"another page", Address{URL: "/other", MaxBytes: 64, Marker: "CNPJ"}, ReasonForm, 1},
		{"nothing", Address{URL: "/empty", MaxBytes: 64}, ReasonSilent, 1},
		{"a large file with its header", Address{URL: "/large", MaxBytes: 64, Marker: "CNPJ", MarkerAtStart: true}, Answered, 1},
		{"a large file with another header", Address{URL: "/large-other", MaxBytes: 64, Marker: "CNPJ", MarkerAtStart: true}, ReasonForm, 1},
		{"a large page whose marker may come later", Address{URL: "/large-other", MaxBytes: 64, Marker: "CNPJ"}, Answered, 1},
		{"404", Address{URL: "/missing", MaxBytes: 64}, ReasonGone, 1},
		{"410", Address{URL: "/gone", MaxBytes: 64}, ReasonGone, 1},
		{"502", Address{URL: "/broken", MaxBytes: 64}, ReasonSilent, 1},
		{"a redirect in the same place", Address{URL: "/near", MaxBytes: 64, Marker: "CNPJ"}, Answered, 2},
		{"redirects without an end", Address{URL: "/loop", MaxBytes: 64}, ReasonSilent, maxRedirects + 1},
	} {
		asked.Store(0)
		tc.address.URL = server.URL + tc.address.URL
		if got := asker(server).Ask(t.Context(), tc.address, nil); got != tc.want || asked.Load() != tc.asked {
			t.Errorf("%s: %q after %d requests, want %q after %d", tc.name, got, asked.Load(), tc.want, tc.asked)
		}
	}
	if sent.Load() > 8<<20 {
		t.Errorf("a request for 64 bytes let the server send %d", sent.Load())
	}
}

func TestAForeignRedirectIsNotFollowed(t *testing.T) {
	var followed atomic.Int64
	foreign := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Add(1) }))
	defer foreign.Close()
	insecure := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Add(1) }))
	defer insecure.Close()
	for _, target := range []string{foreign.URL, insecure.URL, "https://user@" + strings.TrimPrefix(foreign.URL, "https://")} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target, http.StatusMovedPermanently)
		}))
		if got := asker(server).Ask(t.Context(), Address{URL: server.URL, MaxBytes: 64}, nil); got != ReasonMoved {
			t.Errorf("sent to %s: %q, want %q", target, got, ReasonMoved)
		}
		server.Close()
	}
	if followed.Load() != 0 {
		t.Errorf("the other place was asked %d times", followed.Load())
	}
}

func TestASlowAnswerIsLeft(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "CNPJ")
		w.(http.Flusher).Flush()
		<-release
	}))
	defer server.Close()
	defer close(release)
	slow := asker(server)
	if slow.Client.Timeout != 10*time.Second {
		t.Errorf("a source may take %s", slow.Client.Timeout)
	}
	slow.Client.Timeout = 50 * time.Millisecond
	start := time.Now()
	if got := slow.Ask(t.Context(), Address{URL: server.URL, MaxBytes: 64, Marker: "CNPJ"}, nil); got != ReasonSilent {
		t.Errorf("an answer without an end: %q", got)
	}
	if spent := time.Since(start); spent > 5*time.Second {
		t.Errorf("it took %s", spent)
	}
}

// The real client opens public addresses only, whatever a name server says. It does not
// trust the test server either, so the connections are counted and not the requests.
func TestAPrivateAddressIsNeverOpened(t *testing.T) {
	var opened atomic.Int64
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			opened.Add(1)
		}
	}
	server.StartTLS()
	defer server.Close()
	if got := NewAsker().Ask(t.Context(), Address{URL: server.URL, MaxBytes: 64}, nil); got != ReasonSilent || opened.Load() != 0 {
		t.Errorf("%q after %d connections", got, opened.Load())
	}
}

func TestTheReaderOfTheSourceDecides(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "0123456789") }))
	defer server.Close()
	for limit, want := range map[int64]string{10: "0123456789 true", 4: "0123 false"} {
		got := asker(server).Ask(t.Context(), Address{URL: server.URL, MaxBytes: limit}, func(body []byte, whole bool) string {
			if whole {
				return string(body) + " true"
			}
			return string(body) + " false"
		})
		if got != want {
			t.Errorf("limit %d: %q, want %q", limit, got, want)
		}
	}
	// A worker that stops is not a source that is away.
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if got := asker(server).Ask(stopped, Address{URL: server.URL, MaxBytes: 4}, nil); got != "" {
		t.Errorf("a stopped worker: %q", got)
	}
}
