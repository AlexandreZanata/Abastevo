package httpapi

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	storage "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
)

const relayBucket = "abastevo-dev-photos"

var relayCredentials = storage.Credentials{AccessKeyID: "synthetic-upload", SecretAccessKey: "synthetic-local-only"}

func relayTo(target *url.URL) http.Handler {
	return developmentStorageProxy(relayBucket, target, verifyWith(relayCredentials))
}

func verifyWith(cred storage.Credentials) func(*http.Request) error {
	return func(r *http.Request) error { return storage.VerifyPresigned(r, relayBucket, cred, time.Now()) }
}

type relayFixture struct {
	server   *httptest.Server
	received []*http.Request
	bodies   []string
}

func newRelayFixture(t *testing.T) *relayFixture {
	t.Helper()
	f := &relayFixture{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.received = append(f.received, r.Clone(r.Context()))
		f.bodies = append(f.bodies, string(body))
		w.Header().Set("ETag", `"synthetic"`)
		_, _ = w.Write([]byte("stored"))
	}))
	t.Cleanup(upstream.Close)
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	f.server = httptest.NewServer(relayTo(target))
	t.Cleanup(f.server.Close)
	return f
}

func (f *relayFixture) signed(t *testing.T, method string, now time.Time) string {
	t.Helper()
	in := storage.PresignInput{Endpoint: f.server.URL, Bucket: relayBucket, Key: "q/synthetic object", Namespace: "q/",
		ContentType: "image/jpeg", MaxBytes: 1024, TTL: time.Minute, Region: "us-east-1", Now: now}
	sign := map[string]func(storage.PresignInput, storage.Credentials) (storage.PresignedPUT, error){
		"PUT": storage.PresignPUT, "GET": storage.PresignGET, "HEAD": storage.PresignHEAD, "DELETE": storage.PresignDELETE}[method]
	out, err := sign(in, relayCredentials)
	if err != nil {
		t.Fatal(err)
	}
	return out.URL
}

func (f *relayFixture) send(t *testing.T, method, raw string, change func(*http.Request)) int {
	t.Helper()
	var body io.Reader
	if method == http.MethodPut {
		body = bytes.NewReader([]byte("photo"))
	}
	r, err := http.NewRequest(method, raw, body)
	if err != nil {
		t.Fatal(err)
	}
	if method == http.MethodPut {
		r.Header.Set("Content-Type", "image/jpeg")
	}
	if change != nil {
		change(r)
	}
	resp, err := f.server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func TestStorageRelayPassesEverySignedOperation(t *testing.T) {
	for _, method := range []string{"PUT", "GET", "HEAD", "DELETE"} {
		f := newRelayFixture(t)
		raw := f.signed(t, method, time.Now())
		if status := f.send(t, method, raw, func(r *http.Request) {
			r.Header.Set("If-None-Match", "*")
			r.Header.Set("Range", "bytes=0-9")
			r.Header.Set("Cookie", "session=synthetic")
			r.Header.Set("X-Forwarded-For", "192.0.2.1")
		}); status != 200 || len(f.received) != 1 {
			t.Fatalf("%s: status %d, %d requests upstream", method, status, len(f.received))
		}
		got := f.received[0]
		want, _ := url.Parse(raw)
		if got.Method != method || got.Host != want.Host || got.URL.RequestURI() != want.RequestURI() {
			t.Errorf("%s: signed method, host, path or query changed: %s %s%s", method, got.Method, got.Host, got.URL.RequestURI())
		}
		if got.Header.Get("If-None-Match") != "*" || got.Header.Get("Range") != "bytes=0-9" {
			t.Errorf("%s: storage headers lost: %v", method, got.Header)
		}
		if method == "PUT" && (got.Header.Get("Content-Type") != "image/jpeg" || got.ContentLength != 5 || f.bodies[0] != "photo") {
			t.Errorf("upload changed: %v %d %q", got.Header, got.ContentLength, f.bodies[0])
		}
		for _, name := range []string{"Cookie", "X-Forwarded-For"} {
			if got.Header.Get(name) != "" {
				t.Errorf("%s: %s reached private storage", method, name)
			}
		}
	}
}

func TestStorageRelayRefusesEverythingWithoutAValidSignature(t *testing.T) {
	now := time.Now()
	setQuery := func(name, value string) func(*http.Request) {
		return func(r *http.Request) {
			q := r.URL.Query()
			q.Set(name, value)
			r.URL.RawQuery = q.Encode()
		}
	}
	setHeader := func(name, value string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set(name, value) }
	}
	for name, tc := range map[string]struct {
		method string
		signed time.Time
		change func(*http.Request)
	}{
		"invented signature": {"PUT", now, setQuery("X-Amz-Signature", strings.Repeat("a", 64))},
		"known key identifier only": {"PUT", now, func(r *http.Request) {
			r.URL.RawQuery = "X-Amz-Credential=synthetic-upload&X-Amz-Signature=x"
		}},
		"streaming payload header":  {"PUT", now, setHeader("X-Amz-Content-Sha256", "STREAMING-UNSIGNED-PAYLOAD-TRAILER")},
		"copy source header":        {"PUT", now, setHeader("X-Amz-Copy-Source", "/abastevo-dev-photos/f/other")},
		"authorization header":      {"GET", now, setHeader("Authorization", "AWS4-HMAC-SHA256 Credential=synthetic-upload")},
		"other object":              {"GET", now, func(r *http.Request) { r.URL.Path = "/abastevo-dev-photos/f/other" }},
		"other method":              {"GET", now, func(r *http.Request) { r.Method = "DELETE" }},
		"other host":                {"GET", now, func(r *http.Request) { r.Host = "other.example.invalid" }},
		"other media type":          {"PUT", now, setHeader("Content-Type", "text/html")},
		"extended lifetime":         {"GET", now, setQuery("X-Amz-Expires", "600000")},
		"extra parameter":           {"PUT", now, setQuery("uploadId", "1")},
		"repeated parameter":        {"GET", now, func(r *http.Request) { r.URL.RawQuery += "&X-Amz-Date=20260101T000000Z" }},
		"expired":                   {"GET", now.Add(-2 * time.Minute), nil},
		"far in the future":         {"GET", now.Add(time.Hour), nil},
		"unsigned":                  {"GET", now, func(r *http.Request) { r.URL.RawQuery = "" }},
		"authorization header only": {"GET", now, func(r *http.Request) { r.URL.RawQuery = ""; r.Header.Set("Authorization", "AWS4-HMAC-SHA256 x") }},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRelayFixture(t)
			if status := f.send(t, tc.method, f.signed(t, tc.method, tc.signed), tc.change); status != http.StatusForbidden || len(f.received) != 0 {
				t.Fatalf("status %d, %d requests reached private storage", status, len(f.received))
			}
		})
	}
}
