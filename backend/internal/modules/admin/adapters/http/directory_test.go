package http

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

func (f *fakeStore) ListAccounts(_ context.Context, filter app.AccountFilter) ([]app.AccountRow, error) {
	first := app.AccountRow{Account: app.Account{ID: testMutation, Alias: "alpha", Status: "active", CreatedAt: time.Now().UTC()}, Granted: true}
	last := app.AccountRow{Account: app.Account{ID: sessionFixture().ID, Alias: "beta", Status: "active", CreatedAt: first.CreatedAt.Add(-time.Hour)}, Paid: true}
	if filter.BeforeID == first.ID && !filter.BeforeCreated.IsZero() {
		return []app.AccountRow{last}, nil
	}
	return []app.AccountRow{first, last}, nil
}

func TestDirectoryAuthorizationAndCursor(t *testing.T) {
	handler := testHandler(successStore(), func(h *Handler) { h.CursorSecret = []byte(strings.Repeat("x", 32)) })
	get := func(q string, want int) string {
		t.Helper()
		req := sessionRequest(http.MethodGet, "/v1/admin/accounts"+q, "")
		w := serve(t, handler, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status=%d want=%d", w.Code, want)
		}
		return w.Body.String()
	}
	req := sessionRequest(http.MethodGet, "/v1/admin/accounts", "")
	req.Header.Del("Cookie")
	if w := serve(t, handler, req); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous directory status %d", w.Code)
	}
	var page struct {
		Items []accountView `json:"items"`
		Next  string        `json:"next_cursor"`
	}
	if json.Unmarshal([]byte(get("?limit=1", 200)), &page) != nil || len(page.Items) != 1 || !page.Items[0].Granted || page.Next == "" {
		t.Fatal("missing grants or cursor")
	}
	cursor := page.Next
	if json.Unmarshal([]byte(get("?limit=1&cursor="+cursor, 200)), &page) != nil || len(page.Items) != 1 || !page.Items[0].Paid || page.Next != "" {
		t.Fatal("second page incorrect")
	}
	for _, q := range []string{"?q=a", "?q=%ff", "?q=alice&q=bob", "?status=other", "?status=active&status=deleted", "?access=all", "?limit=101", "?limit=0", "?unknown=1", "?cursor=bad", "?cursor=" + cursor + "&status=active", "?cursor=" + cursor + "&access=paid", "?cursor=" + cursor + "&q=abc"} {
		get(q, http.StatusBadRequest)
	}
}

func TestDirectoryEmployeeMustSearch(t *testing.T) {
	store := successStore()
	store.session = sessionFixture()
	store.session.MemberID, store.session.MemberName = testMutation, "Dora"
	store.session.Permissions = []domain.Permission{domain.AccountsRead}
	handler := testHandler(store, func(h *Handler) { h.CursorSecret = []byte(strings.Repeat("x", 32)) })
	for q, want := range map[string]int{
		"": 400, "?q=": 400, "?q=%20%20%20": 400, "?status=active": 400, "?access=paid&limit=100": 400, "?q=al": 400,
		"?q=alpha": 200, "?q=alpha&status=active": 200,
	} {
		w := serve(t, handler, sessionRequest(http.MethodGet, "/v1/admin/accounts"+q, ""))
		if w.Code != want || (want != 200 && strings.Contains(w.Body.String(), "alpha")) {
			t.Fatalf("%q status=%d want=%d", q, w.Code, want)
		}
	}
}

func TestTimedGrantInvalidDeadlinesOrReplacement(t *testing.T) {
	handler := testHandler(successStore(), nil)
	for _, fields := range []string{`"days":null`, `"days":"30"`, `"days":1.2`, `"days":1,"days":2`, `"days":5,"end_at":null`, `"days":1,"end_at":"2026-11-01T00:00:00Z"`, `"replace":true,"replace_id":null`, `"replace":true,"replace_id":"invalid"`, `"replace_id":"` + testMutation + `"`} {
		req := sessionRequest(http.MethodPost, "/v1/admin/accounts/"+testMutation+"/grants", `{"tier":"PRO","reason":"synthetic deadline",`+fields+`}`)
		if w := serve(t, handler, req); w.Code != http.StatusBadRequest {
			t.Fatalf("accepted %s, status=%d", fields, w.Code)
		}
	}
}
