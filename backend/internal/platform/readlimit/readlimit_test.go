package readlimit

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func setup(perSecond int) (func(client, path string) *httptest.ResponseRecorder, *Limiter, *time.Time) {
	now := time.Unix(1_800_000_000, 0)
	l := New(perSecond, func(r *http.Request) (string, error) {
		if r.RemoteAddr == "" {
			return "", errors.New("no peer")
		}
		return r.RemoteAddr, nil
	}, func(r *http.Request) bool { return r.URL.Path == "/costly" }, func() time.Time { return now })
	h := l.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	return func(client, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = client
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}, l, &now
}

func TestOneClientRunsOutAndRecovers(t *testing.T) {
	get, limiter, now := setup(2)
	refused := 0
	limiter.Refused = func() { refused++ }
	for i := range 2 * burstSeconds {
		if w := get("192.0.2.1", "/costly"); w.Code != http.StatusOK {
			t.Fatalf("read %d refused", i)
		}
	}
	w := get("192.0.2.1", "/costly")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status=%d headers=%v", w.Code, w.Header())
	}
	if refused != 1 {
		t.Fatalf("%d refusals observed", refused)
	}
	if get("192.0.2.2", "/costly").Code != http.StatusOK || get("192.0.2.1", "/cheap").Code != http.StatusOK {
		t.Fatal("another client or a cheap read was refused")
	}
	*now = now.Add(time.Second)
	if get("192.0.2.1", "/costly").Code != http.StatusOK {
		t.Fatal("the allowance did not come back")
	}
}

func TestIPv6ClientsShareTheirNetwork(t *testing.T) {
	get, _, _ := setup(1)
	for i := range burstSeconds {
		get(fmt.Sprintf("2001:db8::%d", i+1), "/costly")
	}
	if get("2001:db8::ffff", "/costly").Code != http.StatusTooManyRequests {
		t.Fatal("rotating addresses inside one /64 escaped the limit")
	}
	if get("2001:db8:0:1::1", "/costly").Code != http.StatusOK {
		t.Fatal("another /64 was refused")
	}
}

func TestDisabledAndUnresolvedClientsPass(t *testing.T) {
	get, _, _ := setup(0)
	for range 50 {
		if get("192.0.2.1", "/costly").Code != http.StatusOK {
			t.Fatal("a disabled limiter refused")
		}
	}
	get, _, _ = setup(1)
	for range 50 {
		if get("", "/costly").Code != http.StatusOK {
			t.Fatal("an unresolved client was refused")
		}
	}
}

func TestClientTableStaysBounded(t *testing.T) {
	get, l, _ := setup(1)
	for i := range maxClients + 10 {
		if get(fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255), "/costly").Code != http.StatusOK {
			t.Fatal("a new client was refused by a full table")
		}
	}
	if len(l.subjects) > maxClients {
		t.Fatalf("clients=%d", len(l.subjects))
	}
}
