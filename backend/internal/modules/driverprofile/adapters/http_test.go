package adapters

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
	"github.com/go-chi/chi/v5"
)

const root = "/v1/community/drivers"
const session = `"family_id":"aaaaaaaa-0000-4000-8000-000000000001","access_token":"synthetic"`

func request(t *testing.T, r http.Handler, method, path, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, root+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != status || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("%s %s: got %d, expected %d, %s", method, path, w.Code, status, w.Body)
	}
	if strings.Contains(w.Body.String(), "synthetic") || strings.Contains(w.Body.String(), "access_token") {
		t.Fatal("private data in response")
	}
	return w
}
func TestRankingRejectsAmbiguousScope(t *testing.T) {
	r := chi.NewRouter()
	Handler{}.RegisterRoutes(r)
	for _, v := range []string{"state=MT&state=SP", "municipality_code=5103403", "state=SP&municipality_code=5103403", "limit=0", "limit=51", "state=", "state=mt", "account_id=x", "latitude=12", "state=%ZZ"} {
		request(t, r, "GET", "/ranking?"+v, "", 400)
	}
	request(t, r, "GET", "/unknown", "", 404)
}
func TestProofBytesAndPublicationConsent(t *testing.T) {
	r := chi.NewRouter()
	input := "{ " + session + ", \"publish\":true,\"jpeg_base64\":\"AA==\" }"
	allow := false
	verified := false
	Handler{Authenticate: func(r *http.Request, family, access string) (Owner, error) {
		b, err := io.ReadAll(r.Body)
		if err != nil || string(b) != input || r.ContentLength != int64(len(input)) || access != "synthetic" {
			t.Fatal("signed request changed")
		}
		verified = true
		if !allow {
			return Owner{}, ErrUnauthorized
		}
		return Owner{}, nil
	}}.RegisterRoutes(r)
	request(t, r, "POST", "/me/photo", input, 401)
	if !verified {
		t.Fatal("proof was not checked")
	}
	allow = true
	input = "{" + session + ",\"jpeg_base64\":\"AA==\"}"
	request(t, r, "POST", "/me/photo", input, 400)
	input = "{" + session + ",\"publish\":true,\"jpeg_base64\":\"AA==\"}"
	request(t, r, "POST", "/me/photo", input, 400)
	request(t, r, "POST", "/me", input, 400)
	request(t, r, "POST", "/me/photo/remove", "{"+session+",\"owner\":\"other\"}", 400)
	request(t, r, "POST", "/me", "{"+session+",\"access_token\":\"other\"}", 400)
	request(t, r, "POST", "/me/photo", strings.Repeat("a", 720<<10+1), 413)
	request(t, r, "POST", "/me/photo/remove", strings.Repeat("a", 2049), 413)
	for _, path := range []string{"/me", "/me/photo/remove"} {
		input = "{" + session + "}"
		request(t, r, "POST", path, input, 401)
	}
}

// Each upload is decoded and stored, so one account cannot repeat it freely.
func TestPhotoUploadsAreBoundedPerAccount(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	account := "a"
	r := chi.NewRouter()
	Handler{
		Uploads:      readlimit.NewAllowance[string](2, time.Minute, func() time.Time { return now }),
		Authenticate: func(*http.Request, string, string) (Owner, error) { return Owner{ID: account}, nil },
	}.RegisterRoutes(r)
	input := "{" + session + ",\"publish\":true,\"jpeg_base64\":\"AA==\"}"
	request(t, r, "POST", "/me/photo", input, 400)
	request(t, r, "POST", "/me/photo", input, 400)
	request(t, r, "POST", "/me/photo", input, 429)
	account = "b"
	request(t, r, "POST", "/me/photo", input, 400)
	account, now = "a", now.Add(time.Minute)
	request(t, r, "POST", "/me/photo", input, 400)
	request(t, r, "POST", "/me/photo", input, 429)
}
