package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestServerPrivatePUTRetainsCommunityPolicyAndConditions(t *testing.T) {
	in := testInput("https://storage.example.invalid")
	in.Namespace = "org/example/doc/example/"
	in.Key = in.Namespace + "snapshot"
	in.ContentType = "application/pdf"
	in.MaxBytes = 10 << 20
	if _, err := PresignPUT(in, testCred()); err == nil {
		t.Fatal("community upload policy widened")
	}
	if _, err := PresignServerPUT(in, testCred()); err != nil {
		t.Fatal(err)
	}
	for _, mime := range []string{"", "text/plain\r\nX-ACL: public", "image/jpeg; x=1"} {
		copy := in
		copy.ContentType = mime
		if _, err := PresignServerPUT(copy, testCred()); err == nil {
			t.Fatal("unsafe type accepted")
		}
	}
	in.MaxBytes = 0
	if _, err := PresignServerPUT(in, testCred()); err == nil {
		t.Fatal("absent bound accepted")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "*" || r.Header.Get("Content-Type") != "image/jpeg" {
			t.Error("missing conditional/type header")
		}
		switch r.URL.Path {
		case "/created":
			w.WriteHeader(200)
		case "/exists":
			w.WriteHeader(412)
		case "/redirect":
			w.Header().Set("Location", "/created")
			w.WriteHeader(307)
		default:
			w.WriteHeader(503)
			_, _ = w.Write([]byte("PRIVATE-REMOTE-BODY"))
		}
	}))
	defer server.Close()
	for _, path := range []string{"/created", "/exists", "/redirect", "/error"} {
		created, err := PutIfAbsent(context.Background(), server.Client(), server.URL+path, "image/jpeg", []byte("synthetic"))
		switch path {
		case "/created":
			if err != nil || !created {
				t.Fatal(created, err)
			}
		case "/exists":
			if err != nil || created {
				t.Fatal(created, err)
			}
		default:
			if err == nil || strings.Contains(err.Error(), "PRIVATE-REMOTE-BODY") {
				t.Fatal("unsafe remote error")
			}
		}
	}
}

func TestServerPrivatePUTNeverSignsCommunityNamespaces(t *testing.T) {
	for _, namespace := range []string{QuarantinePrefix, "f/", "org/", "organization/", ""} {
		in := testInput("https://storage.example.invalid")
		in.Namespace = namespace
		in.Key = namespace + "snapshot"
		in.ContentType = "image/jpeg"
		in.MaxBytes = 1 << 20
		if _, err := PresignServerPUT(in, testCred()); !errors.Is(err, ErrServerNamespace) {
			t.Fatalf("server PUT signed namespace %q: %v", namespace, err)
		}
	}
}

// flakyTransport fails selected attempts with a transport error, optionally
// after the request already reached the server (response lost).
type flakyTransport struct {
	next     http.RoundTripper
	attempts int
	fail     func(attempt int) (failBefore, failAfter bool)
	bodies   []string
}

func (f *flakyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.attempts++
	if r.Body != nil {
		raw, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		f.bodies = append(f.bodies, string(raw))
		r.Body = io.NopCloser(bytes.NewReader(raw))
	}
	before, after := f.fail(f.attempts)
	if before {
		return nil, errors.New("http: server closed idle connection")
	}
	response, err := f.next.RoundTrip(r)
	if after {
		if response != nil {
			_ = response.Body.Close()
		}
		return nil, errors.New("read: connection reset by peer")
	}
	return response, err
}

// A pooled keep-alive connection closed by the provider fails a PUT that Go
// will not replay on its own. The conditional create (If-None-Match: *) is
// safe to send once more: an earlier success answers 412 and is then
// verified by the caller's authenticated read.
func TestPutIfAbsentReplaysOnceAfterTransportFailure(t *testing.T) {
	stored := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "*" {
			t.Error("conditional header missing on replay")
		}
		if _, ok := stored[r.URL.Path]; ok {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		stored[r.URL.Path] = string(raw)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	stale := &flakyTransport{next: server.Client().Transport, fail: func(n int) (bool, bool) { return n == 1, false }}
	created, err := PutIfAbsent(context.Background(), &http.Client{Transport: stale}, server.URL+"/stale", "image/jpeg", []byte("synthetic"))
	if err != nil || !created || stale.attempts != 2 || stored["/stale"] != "synthetic" || stale.bodies[1] != "synthetic" {
		t.Fatalf("stale connection not replayed: created=%v err=%v attempts=%d stored=%q", created, err, stale.attempts, stored["/stale"])
	}

	lost := &flakyTransport{next: server.Client().Transport, fail: func(n int) (bool, bool) { return false, n == 1 }}
	created, err = PutIfAbsent(context.Background(), &http.Client{Transport: lost}, server.URL+"/lost", "image/jpeg", []byte("synthetic"))
	if err != nil || created || lost.attempts != 2 || stored["/lost"] != "synthetic" {
		t.Fatalf("lost response replay must converge on 412: created=%v err=%v attempts=%d", created, err, lost.attempts)
	}

	down := &flakyTransport{next: server.Client().Transport, fail: func(int) (bool, bool) { return true, false }}
	if _, err = PutIfAbsent(context.Background(), &http.Client{Transport: down}, server.URL+"/down", "image/jpeg", []byte("synthetic")); err == nil || down.attempts != 2 {
		t.Fatalf("persistent transport failure must stop after one replay: err=%v attempts=%d", err, down.attempts)
	}
	var status *StatusError
	if !errors.As(err, &status) || status.Status != http.StatusServiceUnavailable {
		t.Fatalf("transport failure classification changed: %v", err)
	}
}

// staleConn is a pooled connection the provider closed while it sat idle and
// the client had not noticed yet: the next request is written, and only then
// does the connection turn out to be dead.
type staleConn struct {
	net.Conn
	stale atomic.Bool
}

func (c *staleConn) Write(p []byte) (int, error) {
	if c.stale.Load() {
		_ = c.Conn.Close()
		return len(p), nil
	}
	return c.Conn.Write(p)
}

const pooledConnections = 3

// stalePool returns a client whose pooled connections were all closed by the
// provider, and the number of connections it has opened. The handler receives
// every request but the ones that filled the pool.
func stalePool(t *testing.T, handler http.HandlerFunc) (string, *http.Client, func() int) {
	t.Helper()
	var mu sync.Mutex
	arrived := make(chan struct{}, pooledConnections)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/warm" {
			// Hold every request so each one needs its own connection.
			arrived <- struct{}{}
			<-release
			w.WriteHeader(http.StatusNoContent)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)

	var conns []*staleConn
	dialer := &net.Dialer{}
	transport := &http.Transport{MaxIdleConnsPerHost: pooledConnections, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dialer.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		tracked := &staleConn{Conn: conn}
		mu.Lock()
		conns = append(conns, tracked)
		mu.Unlock()
		return tracked, nil
	}}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport}

	var warm sync.WaitGroup
	for range pooledConnections {
		warm.Add(1)
		go func() {
			defer warm.Done()
			response, err := client.Get(server.URL + "/warm")
			if err != nil {
				t.Error("warm-up request failed")
				return
			}
			_, _ = io.Copy(io.Discard, response.Body)
			_ = response.Body.Close()
		}()
	}
	for range pooledConnections {
		<-arrived
	}
	close(release)
	warm.Wait()

	// Every pooled connection is idle now, and every one of them is stale.
	mu.Lock()
	defer mu.Unlock()
	if len(conns) != pooledConnections {
		t.Fatalf("warm-up pooled %d connections, want %d", len(conns), pooledConnections)
	}
	for _, conn := range conns {
		conn.stale.Store(true)
	}
	return server.URL, client, func() int { mu.Lock(); defer mu.Unlock(); return len(conns) }
}

// A provider closes its idle keep-alive connections by age, so several pooled
// connections go stale together. One replay is not enough when the replay
// draws the next stale connection: eight concurrent conditional writes failed
// that way on main (orgmedia, "unavailable"). The conditional create must
// reach a fresh connection however many stale ones are pooled, and the marker
// that lets the transport replay it must never be sent to the provider.
func TestPutIfAbsentSurvivesEveryStalePooledConnection(t *testing.T) {
	var mu sync.Mutex
	stored := map[string]string{}
	url, client, opened := stalePool(t, func(w http.ResponseWriter, r *http.Request) {
		if _, sent := r.Header["Idempotency-Key"]; sent {
			t.Error("the replay marker reached the provider")
		}
		if r.Header.Get("If-None-Match") != "*" {
			t.Error("conditional header missing")
		}
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if _, ok := stored[r.URL.Path]; ok {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		stored[r.URL.Path] = string(raw)
		w.WriteHeader(http.StatusOK)
	})
	created, err := PutIfAbsent(context.Background(), client, url+"/object", "image/jpeg", []byte("synthetic"))
	mu.Lock()
	defer mu.Unlock()
	if err != nil || !created || stored["/object"] != "synthetic" {
		t.Fatalf("conditional create lost to stale pooled connections: created=%v err=%v stored=%q", created, err, stored["/object"])
	}
	if opened() != pooledConnections+1 {
		t.Fatalf("the create used %d connections, want the %d stale ones and one fresh", opened(), pooledConnections)
	}
}

// The plain write and the deletion are safe to repeat too, and a remote
// service closes idle connections more often than the own storage.
func TestPutAndDeleteSurviveEveryStalePooledConnection(t *testing.T) {
	ctx := context.Background()
	for method, send := range map[string]func(context.Context, *http.Client, string) error{
		http.MethodPut: func(ctx context.Context, c *http.Client, url string) error {
			return Put(ctx, c, url, "image/jpeg", []byte("synthetic"))
		},
		http.MethodDelete: Delete,
	} {
		var received atomic.Int32
		url, client, opened := stalePool(t, func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			if _, sent := r.Header["Idempotency-Key"]; sent || r.Method != method || r.Header.Get("If-None-Match") != "" ||
				(method == http.MethodPut) != (string(raw) == "synthetic") {
				t.Errorf("%s arrived as %s %q %v", method, r.Method, raw, r.Header)
			}
			received.Add(1)
		})
		if err := send(ctx, client, url+"/object"); err != nil || received.Load() != 1 || opened() != pooledConnections+1 {
			t.Errorf("%s lost to stale pooled connections: %v, received %d times on %d connections", method, err, received.Load(), opened())
		}
		// A lost answer is asked for again once; a dead service is not asked for ever.
		lost := &flakyTransport{next: client.Transport, fail: func(n int) (bool, bool) { return false, n == 1 }}
		if err := send(ctx, &http.Client{Transport: lost}, url+"/object"); err != nil || lost.attempts != 2 {
			t.Errorf("%s after a lost answer: %v, %d attempts", method, err, lost.attempts)
		}
		down := &flakyTransport{next: client.Transport, fail: func(int) (bool, bool) { return true, false }}
		if err := send(ctx, &http.Client{Transport: down}, url+"/object"); err == nil || down.attempts != 2 || strings.Contains(err.Error(), url) {
			t.Errorf("%s to a dead service: %v, %d attempts", method, err, down.attempts)
		}
		abandoned, cancel := context.WithCancel(ctx)
		late := &flakyTransport{next: client.Transport, fail: func(int) (bool, bool) { cancel(); return true, false }}
		if err := send(abandoned, &http.Client{Transport: late}, url+"/object"); err == nil || late.attempts != 1 {
			t.Errorf("%s after its caller gave up: %v, %d attempts", method, err, late.attempts)
		}
	}
}
