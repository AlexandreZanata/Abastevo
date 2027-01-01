package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	protocol "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
)

const (
	org      = "20000000-0000-4000-8000-0000000000ab"
	clientID = "30000000-0000-4000-8000-0000000000cd"
)

func generate(t *testing.T) (string, ed25519.PublicKey) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "synthetic-private-key")
	var out bytes.Buffer
	if err := run([]string{"keygen", path}, nil, &out, io.Discard, nil); err != nil {
		t.Fatal(err)
	}
	pub, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimSuffix(strings.TrimPrefix(out.String(), "ed25519:"), "\n"))
	if err != nil || len(pub) != ed25519.PublicKeySize || out.String() != "ed25519:"+base64.RawURLEncoding.EncodeToString(pub)+"\n" {
		t.Fatal("expected only a canonical public key")
	}
	if decoded, ok := protocol.DecodeKey(strings.TrimSuffix(out.String(), "\n")); !ok || !bytes.Equal(decoded, pub) {
		t.Fatal("server rejected public key format")
	}
	return path, pub
}

func TestKeygenExclusivePrivateFile(t *testing.T) {
	path, pub := generate(t)
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != 0600 {
		t.Fatal("expected a regular 0600 private file")
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("cannot read generated key")
	}
	value, err := x509.ParsePKCS8PrivateKey(original)
	key, ok := value.(ed25519.PrivateKey)
	if err != nil || !ok || !pub.Equal(key.Public()) {
		t.Fatal("private key does not correspond to the public output")
	}
	var out bytes.Buffer
	err = run([]string{"keygen", path}, nil, &out, io.Discard, nil)
	if err == nil || out.Len() != 0 || strings.Contains(err.Error(), path) {
		t.Fatal("unsafe duplicate key generation")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("overwrote an existing private file")
	}
}

func TestConcurrentKeygenEmitsOnePublicKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "exclusive")
	type attempt struct {
		output string
		err    error
	}
	const n = 6
	done := make(chan attempt, n)
	start := make(chan struct{})
	for range n {
		go func() {
			<-start
			var out bytes.Buffer
			err := run([]string{"keygen", path}, nil, &out, io.Discard, nil)
			done <- attempt{out.String(), err}
		}()
	}
	close(start)
	var published string
	for range n {
		got := <-done
		if got.err != nil {
			if got.output != "" {
				t.Fatal("refused creation produced output")
			}
			continue
		}
		if published != "" || got.output == "" {
			t.Fatal("expected a single public key")
		}
		published = got.output
	}
	key, err := readKey(path)
	if err != nil || published != "ed25519:"+base64.RawURLEncoding.EncodeToString(key.Public().(ed25519.PublicKey))+"\n" {
		t.Fatal("exclusive creation lost the winning key")
	}
}

func localTLS(t *testing.T, h http.HandlerFunc) (string, *x509.CertPool) {
	t.Helper()
	s := httptest.NewUnstartedServer(h)
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	t.Cleanup(s.Close)
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	return s.URL, roots
}

func successHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Fiscal-Limit", "25000")
	w.Header().Set("X-Fiscal-Used", "1")
	w.Header().Set("X-Fiscal-Term-End", "1900000000")
}

func TestCallSignsExactBytesOfEachAllowedOperationOverTLS(t *testing.T) {
	key, pub := generate(t)
	const result = `{"operation_id":"10000000-0000-4000-8000-000000000001","replayed":false}`
	type received struct{ url, auth, body string }
	requests := make(chan received, 10)
	origin, roots := localTLS(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil || r.TLS == nil || r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || len(r.Header.Values("Authorization")) != 1 {
			t.Error("invalid request framing")
		}
		for _, header := range []string{"Cookie", "Origin", "Content-Encoding", "Accept-Encoding", "Referer"} {
			if len(r.Header.Values(header)) != 0 {
				t.Error("unexpected header", header)
			}
		}
		requests <- received{r.RequestURI, r.Header.Get("Authorization"), string(raw)}
		successHeaders(w)
		io.WriteString(w, result)
	})
	ids := map[string]bool{}
	const settlement = `{"schema_version":1,"operation_id":"10000000-0000-4000-8000-000000000003","entry_id":"10000000-0000-4000-8000-000000000001","revision":1,"kind":"SETTLE","method":"PIX","amount_centavos":100,"reference":"SYNTHETIC-0001"}`
	uuid4 := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	for _, tc := range []struct{ op, body string }{
		{"overview/read", "{}" + strings.Repeat(" ", 8190)},
		{"stock/read", `{"sku":"MESA-01"}`},
		{"operations/read", `{"operation_id":"10000000-0000-4000-8000-000000000001"}`},
		{"stock/history", `{"sku":"MESA-01","revision":3}`},
		{"report/read", " \n{ \"month\": \"2027-01\" }\n"},
		{"entries/post", `{"schema_version":1,"operation_id":"10000000-0000-4000-8000-000000000001","kind":"SERVICE","amount_centavos":100}`},
		{"drafts/create", `{"schema_version":1,"operation_id":"10000000-0000-4000-8000-000000000002","sale_id":"10000000-0000-4000-8000-000000000001","model":"NFSE"}`},
		{"cash/read", `{"month":"2027-01"}`},
		{"cash/movements", `{"month":"2027-01","method":"PIX","status":"PENDING"}`},
		{"cash/history", `{"entry_id":"10000000-0000-4000-8000-000000000001"}`},
		{"cash/terms", `{"entry_id":"10000000-0000-4000-8000-000000000001"}`},
		{"cash/schedule", `{"schema_version":1,"operation_id":"10000000-0000-4000-8000-000000000004","entry_id":"10000000-0000-4000-8000-000000000001","revision":1,"schedule_revision":0,"installments":[{"due_date":"2027-01-31","amount_centavos":50},{"due_date":"2027-02-28","amount_centavos":50}]}`},
		{"cash/agenda", `{"period":"2027-01"}`},
		{"cash/record", settlement},
		{"cash/record", settlement}, // A business replay still needs fresh proof.
	} {
		op, body := tc.op, tc.body
		var out bytes.Buffer
		before := time.Now().Unix()
		if err := run([]string{"call", key, origin, org, clientID, op}, strings.NewReader(body), &out, io.Discard, roots); err != nil {
			t.Fatal(err)
		}
		if out.String() != result {
			t.Fatal("success response changed")
		}
		req := <-requests
		path := "/v1/fiscal/organizations/" + org + "/" + op
		if req.url != path || req.body != body {
			t.Fatal("path or JSON bytes changed")
		}
		parts := strings.Split(req.auth, ".")
		if len(parts) != 4 || parts[0] != "Fiscal-Ed25519 "+clientID {
			t.Fatal("wrong authorization format")
		}
		at, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || at < before || at > time.Now().Unix() || parts[1] != strconv.FormatInt(at, 10) {
			t.Fatal("timestamp not canonical")
		}
		if !uuid4.MatchString(parts[2]) || ids[parts[2]] {
			t.Fatal("expected fresh UUIDv4")
		}
		ids[parts[2]] = true
		signature, err := base64.RawURLEncoding.Strict().DecodeString(parts[3])
		message := "abastevo-fiscal-v1\n" + clientID + "\n" + parts[1] + "\n" + parts[2] + "\nPOST\n" + origin + "\n" + path + "\n" + body
		if err != nil || !ed25519.Verify(pub, []byte(message), signature) {
			t.Fatal("signature did not verify")
		}
		proof, ok := protocol.Parse(req.auth)
		if !ok || !proof.Verify(pub, origin, path, []byte(body)) || !proof.Current(before) || protocol.RequiredScope(op) == "" {
			t.Fatal("server did not recognize the signed operation")
		}
	}
}

// B-BR-FIS-238. The notice never changes stdout, the exit or a refusal.
func TestCallWarnsBeforeItsKeyEnds(t *testing.T) {
	key, _ := generate(t)
	now := time.Now().Unix()
	for _, tc := range []struct {
		name string
		ends []string
		warn bool
	}{
		{"older server", nil, false}, {"tomorrow", []string{strconv.FormatInt(now+86400, 10)}, true},
		{"later", []string{strconv.FormatInt(now+20*86400, 10)}, false}, {"unreadable", []string{"private-text"}, false},
		{"ambiguous", []string{strconv.FormatInt(now+86400, 10), "1"}, false}, {"not positive", []string{"0"}, false},
	} {
		origin, roots := localTLS(t, func(w http.ResponseWriter, _ *http.Request) {
			successHeaders(w)
			for _, end := range tc.ends {
				w.Header().Add("X-Fiscal-Key-End", end)
			}
			io.WriteString(w, `{"items":[]}`)
		})
		var out, notice bytes.Buffer
		if err := run([]string{"call", key, origin, org, clientID, "overview/read"}, strings.NewReader("{}"), &out, &notice, roots); err != nil || out.String() != `{"items":[]}` {
			t.Fatal(tc.name, "changed the response")
		}
		if tc.warn != strings.Contains(notice.String(), time.Unix(now+86400, 0).UTC().Format(time.RFC3339)) || !tc.warn && notice.Len() != 0 ||
			strings.Contains(notice.String(), "private-text") || strings.Contains(notice.String(), key) || strings.Contains(notice.String(), clientID) {
			t.Errorf("%s: wrong notice", tc.name)
		}
	}
}

func TestCallRejectsUnsafeOrigin(t *testing.T) {
	for _, v := range []string{"", "http://example.org", "https://", "https:///example.org", "HTTPS://example.org",
		"https://user@example.org", "https://example.org@host", "https://example.org/", "https://example.org?",
		"https://example.org#", "https://example.org:a", "https://example.org:", "https://example.org:0",
		"https://example.org:00080", "https://example.org:65536", "https://bad_te.st", "https://-bad.org", "https://a..b",
		"https://example.ORG", "https://example.org.", "https://example.org%2Fwrong", "https://[::1%25zone]",
		"https://127.0.0.01", "https://example.org/x", "https://example.org/?secret", "https://example.org#secret",
		"https://example.org\r\nHost: other.example", "https://example.org\\@other.test"} {
		if validOrigin(v) {
			t.Errorf("accepted invalid synthetic origin %q", v)
		}
	}
	for _, v := range []string{"https://api.example.org", "https://api.example.org:8443", "https://127.0.0.1:9443", "https://[::1]:9443"} {
		if !validOrigin(v) {
			t.Errorf("rejected valid origin %q", v)
		}
	}
}

func TestCallRejectsInvalidInputBeforeSending(t *testing.T) {
	key, _ := generate(t)
	var hits atomic.Int32
	origin, roots := localTLS(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
	args := []string{"call", key, origin, org, clientID, "report/read"}
	reject := func(argv []string, body string) {
		t.Helper()
		var out bytes.Buffer
		err := run(argv, strings.NewReader(body), &out, io.Discard, roots)
		if err == nil || out.Len() != 0 || hits.Load() != 0 || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), org) || strings.Contains(err.Error(), "private-text") {
			t.Fatal("invalid input sent or disclosed")
		}
	}
	reject(nil, "")
	reject(args[:5], "{}")
	reject(append(args, "private-text"), "{}")
	for _, op := range []string{"clients/grant", "checkout/start", "../cash/read", "overview%2Fread", "cash/history?x", "cash/record#x", "report/read/", "/report/read", "cash/schedule/", "cash/agenda?period=OVERDUE", "cash%2Fterms"} {
		reject(append(args[:5:5], op), "{}")
	}
	for _, id := range []string{"00000000-0000-0000-0000-000000000000", "private-text", "../" + org, strings.ToUpper(org)} {
		reject([]string{"call", key, origin, id, clientID, "cash/read"}, "{}")
		reject([]string{"call", key, origin, org, id, "cash/read"}, "{}")
	}
	for _, body := range []string{"", "[]", "{}{}", "null", "{}" + strings.Repeat(" ", 8191), `{"private-text":`, "{\"x\":\"\xff\"}"} {
		reject(args, body)
	}
	link := key + ".link"
	if err := os.Symlink(key, link); err != nil {
		t.Fatal("make temporary symlink")
	}
	reject([]string{"keygen", link}, "")
	reject([]string{"call", link, origin, org, clientID, "cash/read"}, "{}")
	if err := os.Chmod(key, 0644); err != nil {
		t.Fatal("change temporary permissions")
	}
	reject(args, "{}")
	if os.Chmod(key, 0600) != nil || os.WriteFile(key, []byte("private-text"), 0600) != nil {
		t.Fatal("prepare invalid key")
	}
	reject(args, "{}")
}

func TestCallNoRedirectOrDisclosureOnUntrustedResponse(t *testing.T) {
	key, _ := generate(t)
	for _, tc := range []struct {
		name   string
		status int
		edit   func(http.Header)
		body   string
	}{
		{"redirect read", 302, func(h http.Header) { h.Set("Location", "/private-text") }, "private-text"},
		{"redirect write", 307, func(h http.Header) { h.Set("Location", "/private-text") }, "private-text"},
		{"unknown code", 403, nil, `{"code":"private-text"}`},
		{"known failure", 429, nil, `{"code":"QUOTA_EXCEEDED"}`},
		{"untrusted certificate", 200, nil, `{"private-text":true}`},
		{"invalid JSON", 200, nil, "private-text"},
		{"compressed", 200, func(h http.Header) { h.Set("Content-Encoding", "gzip") }, `{"private-text":true}`},
		{"wrong type", 200, func(h http.Header) { h.Set("Content-Type", "text/html") }, `{"private-text":true}`},
		{"excess usage", 200, func(h http.Header) { h.Set("X-Fiscal-Used", "25001") }, `{"private-text":true}`},
		{"missing term", 200, func(h http.Header) { h.Del("X-Fiscal-Term-End") }, `{"private-text":true}`},
		{"ambiguous term", 200, func(h http.Header) { h.Add("X-Fiscal-Term-End", "1900000001") }, `{"private-text":true}`},
		{"oversized response", 200, nil, "{}" + strings.Repeat(" ", 4<<20)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			origin, roots := localTLS(t, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				successHeaders(w)
				if tc.edit != nil {
					tc.edit(w.Header())
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			want := int32(1)
			if tc.name == "untrusted certificate" {
				roots = x509.NewCertPool()
				want = 0
			}
			var out bytes.Buffer
			err := run([]string{"call", key, origin, org, clientID, "entries/post"}, strings.NewReader(`{"private-text":1}`), &out, io.Discard, roots)
			if err == nil || hits.Load() != want || out.Len() != 0 {
				t.Fatal("expected a single safe refusal without stdout")
			}
			for _, private := range []string{"private-text", key, org, origin, clientID, "Authorization", "Fiscal-Ed25519"} {
				if strings.Contains(err.Error(), private) {
					t.Fatal("error leaked private data")
				}
			}
			if tc.status == 429 && !strings.Contains(err.Error(), "QUOTA_EXCEEDED") {
				t.Fatal("lost documented refusal code")
			}
		})
	}
}
