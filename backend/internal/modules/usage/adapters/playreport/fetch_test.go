package playreport

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/googleauth"
)

const testBucket = "pubsite_prod_rev_12345678901234567890"

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func credential(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "synthetic-project", "client_email": "play@synthetic-project.iam.gserviceaccount.com",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"token_uri":   "https://denied.example.invalid/",
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "synthetic-service-account")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func response(status int, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body))}
}

func TestFetchOnlyMonthlyOfficialReportAndReadOnlyOAuth(t *testing.T) {
	path := credential(t)
	for _, bucket := range []string{testBucket, "pubsite_prod_0123456789", "pubsite_prod_rev_1234567890123456789012"} {
		report := []byte{0xff, 0xfe, 'C', 0, 'S', 0, 'V', 0}
		calls := 0
		transport := roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			switch calls {
			case 1:
				if r.URL.String() != googleauth.TokenURI || r.Method != "POST" {
					t.Fatal("unexpected token endpoint")
				}
				if err := r.ParseForm(); err != nil {
					t.Fatal(err)
				}
				assertion := strings.Split(r.PostForm.Get("assertion"), ".")
				if len(assertion) != 3 {
					t.Fatal("missing signed assertion")
				}
				payload, err := base64.RawURLEncoding.DecodeString(assertion[1])
				var claims map[string]any
				if err != nil || json.Unmarshal(payload, &claims) != nil || claims["scope"] != "https://www.googleapis.com/auth/devstorage.read_only" || claims["aud"] != googleauth.TokenURI {
					t.Fatal("unexpected OAuth authorization")
				}
				return response(200, []byte(`{"access_token":"synthetic-bearer","token_type":"Bearer","expires_in":3600}`)), nil
			case 2:
				if r.URL.String() != "https://storage.googleapis.com/"+bucket+"/stats/installs/installs_com.abastevo_202612_overview.csv" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer synthetic-bearer" {
					t.Fatal("unexpected report request")
				}
				return response(200, report), nil
			default:
				t.Fatal("unexpected extra HTTP request")
				return nil, nil
			}
		})
		got, err := fetch(t.Context(), path, bucket, "202612", transport)
		if err != nil || calls != 2 || !bytes.Equal(got, report) {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	}
}

func TestFetchRefusesInvalidInputsBeforeNetwork(t *testing.T) {
	path := credential(t)
	deny := roundTrip(func(*http.Request) (*http.Response, error) { t.Fatal("attempted network"); return nil, nil })
	for _, bucket := range []string{"", "pubsite_prod_123456789", "pubsite_prod_rev_12345678901234567890123", testBucket + "/../other", "https://example.invalid", testBucket + "?token", "PUBSITE_prod_1234567890", testBucket + "\n"} {
		if _, err := fetch(t.Context(), path, bucket, "202601", deny); err == nil {
			t.Fatal("invalid bucket")
		}
	}
	for _, month := range []string{"20260", "2026-01", "202600", "202613", "202601/..", "202601?leak", "202601\n"} {
		if _, err := fetch(t.Context(), path, testBucket, month, deny); err == nil {
			t.Fatal("invalid month")
		}
	}
	privatePath := filepath.Join(t.TempDir(), "sensitive-path")
	for _, data := range [][]byte{nil, []byte("private-value"), bytes.Repeat([]byte("1"), 128<<10)} {
		if data != nil {
			if err := os.WriteFile(privatePath, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := Fetch(t.Context(), privatePath, testBucket, "202601"); err == nil || strings.Contains(err.Error(), "sensitive-path") || strings.Contains(err.Error(), "private-value") {
			t.Fatal("credential validation leak")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := fetch(ctx, path, testBucket, "202601", deny); !errors.Is(err, context.Canceled) {
		t.Fatal("already canceled before request")
	}
}

func TestFetchFailClosedNoSensitiveErrors(t *testing.T) {
	path := credential(t)
	for _, tc := range []struct {
		name                 string
		code                 int
		size                 int
		token, unknownLength bool
	}{
		{"unauthorized", 401, 8, true, false}, {"token redirect", 302, 8, true, false}, {"report redirect", 307, 8, false, false},
		{"unavailable", 403, 8, false, false}, {"missing", 404, 8, false, false}, {"partial", 206, 8, false, false},
		{"transport", 0, 8, false, false}, {"empty", 200, 0, false, false}, {"over limit", 200, (2 << 20) + 1, false, false},
		{"streamed over limit", 200, (2 << 20) + 1, false, true}, {"exact limit", 200, 2 << 20, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			transport := roundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 && !tc.token {
					return response(200, []byte(`{"access_token":"synthetic-bearer","token_type":"Bearer","expires_in":3600}`)), nil
				}
				if calls > 2 || (tc.token && calls > 1) {
					t.Fatal("followed redirect")
				}
				if tc.code == 0 {
					return nil, errors.New("sensitive provider detail")
				}
				res := response(tc.code, bytes.Repeat([]byte{'x'}, tc.size))
				if tc.unknownLength {
					res.ContentLength = -1
				}
				res.Header.Set("Location", "https://denied.example.invalid/private")
				return res, nil
			})
			out, err := fetch(t.Context(), path, testBucket, "202601", transport)
			if tc.size == 2<<20 {
				if err != nil || len(out) != tc.size {
					t.Fatalf("exact limit err=%v", err)
				}
			} else if err == nil || len(out) != 0 || strings.Contains(err.Error(), "sensitive") || strings.Contains(err.Error(), "synthetic") || strings.Contains(err.Error(), testBucket) || strings.Contains(err.Error(), "private") {
				t.Fatal("unsafe failure")
			}
		})
	}
}
