package http

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
)

// The phone gives up at 20 s, the answer leaves before the lease ends, and the
// lease ends before anybody else may claim the session.
func TestUploadDeadlinesFitTheLease(t *testing.T) {
	if placeWait+readLimit >= transferLimit {
		t.Error("a phone that uses the whole reading time leaves none for storage")
	}
	if transferLimit+releaseLimit >= answerLimit || answerLimit >= application.UploadLease {
		t.Error("the transfer can outlive its answer or its lease")
	}
	if readingPlaces*domain.MaxUploadBytes > 96<<20 {
		t.Error("photos in memory exceed the reviewed 96 MiB")
	}
}

type gatewayServer struct {
	gateway *UploadGateway
	server  *httptest.Server
	path    string
	photo   []byte
	reading atomic.Int32 // transfers admitted to send their bytes
}

// newGatewayServer runs the gateway behind a real connection, so deadlines and
// slow bodies behave as they do for a phone.
func newGatewayServer(t *testing.T, writeTimeout time.Duration) *gatewayServer {
	t.Helper()
	g := &gatewayServer{photo: bytes.Repeat([]byte("p"), 64<<10)}
	sum := sha256.Sum256(g.photo)
	session := domain.Session{ID: "s1", Status: domain.StateIssued, MIME: domain.AllowedMIME, DeclaredBytes: int64(len(g.photo)),
		ClaimedSHA256: hex.EncodeToString(sum[:]), ExpiresAt: time.Now().Add(time.Hour)}
	g.gateway = NewUploadGateway([]byte(strings.Repeat("k", 32)), "https://api.example.invalid", time.Now)
	g.gateway.Claim = func(context.Context, string, string, time.Time) (domain.Session, bool, error) {
		g.reading.Add(1)
		return session, false, nil
	}
	g.gateway.Finish = func(context.Context, string, string, bool, int64) error { return nil }
	g.gateway.Put = func(context.Context, string, string, []byte) error { return nil }
	target, _, _, err := g.gateway.Authorize(context.Background(), session)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	g.path = u.RequestURI()
	g.server = httptest.NewUnstartedServer(g.gateway)
	g.server.Config.WriteTimeout = writeTimeout
	g.server.Start()
	t.Cleanup(g.server.Close)
	return g
}

// slowPhone sends the headers and the first bytes of a photo, then stalls.
func (g *gatewayServer) slowPhone(t *testing.T) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", g.server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if _, err := io.WriteString(conn, "PUT "+g.path+" HTTP/1.1\r\nHost: api.example.invalid\r\nContent-Type: image/jpeg\r\nContent-Length: 65536\r\n\r\npppp"); err != nil {
		t.Fatal(err)
	}
	return conn
}

func (g *gatewayServer) waitReading(t *testing.T, want int32) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); g.reading.Load() < want; time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d transfers admitted", g.reading.Load(), want)
		}
	}
}

func (g *gatewayServer) send(t *testing.T) (int, error) {
	t.Helper()
	r, err := http.NewRequest(http.MethodPut, g.server.URL+g.path, bytes.NewReader(g.photo))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", domain.AllowedMIME)
	resp, err := g.server.Client().Do(r)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

func TestSlowPhonesDoNotBlockOtherUploads(t *testing.T) {
	g := newGatewayServer(t, 15*time.Second)
	const slow = 24
	for i := 0; i < slow; i++ {
		g.slowPhone(t)
	}
	g.waitReading(t, slow)
	if status, err := g.send(t); err != nil || status != http.StatusNoContent {
		t.Fatalf("a normal upload beside slow phones: %d %v", status, err)
	}
}

func TestUploadWaitsBrieflyForAReadingPlace(t *testing.T) {
	g := newGatewayServer(t, 15*time.Second)
	places := cap(g.gateway.slots)
	phones := make([]net.Conn, places)
	for i := range phones {
		phones[i] = g.slowPhone(t)
	}
	g.waitReading(t, int32(places))
	time.AfterFunc(200*time.Millisecond, func() { phones[0].Close() })
	if status, err := g.send(t); err != nil || status != http.StatusNoContent {
		t.Fatalf("a place was free after 200 ms: %d %v", status, err)
	}
}

func TestSlowStorageStillAnswersThePhone(t *testing.T) {
	g := newGatewayServer(t, 200*time.Millisecond)
	g.gateway.Put = func(context.Context, string, string, []byte) error {
		time.Sleep(500 * time.Millisecond)
		return nil
	}
	if status, err := g.send(t); err != nil || status != http.StatusNoContent {
		t.Fatalf("the photo was stored but the phone got: %d %v", status, err)
	}
}
