package http

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// B-BR-BO-60: with the second factor off, the login answers are these, byte for
// byte. The literals were recorded from the handler before the feature existed,
// so this file also passes on that code.
func TestLoginUnchangedWithoutSecondFactor(t *testing.T) {
	const (
		headers = "Cache-Control: no-store\nContent-Type: application/json\n"
		private = "Referrer-Policy: no-referrer\n"
		robots  = "X-Robots-Tag: noindex, nofollow\n"
		cookie  = "Set-Cookie: __Host-abv_admin=" + testSession + "; Path=/; Expires=Tue, 27 Oct 2026 20:00:00 GMT; HttpOnly; Secure; SameSite=Strict\n"
	)
	for _, tc := range []struct{ name, body, want string }{
		{"right key", `{"key":"` + testKey + `"}`, "200\n" + headers + private + cookie + robots +
			`{"csrf_token":"synthetic-csrf-token","expires_at":"2026-10-27T20:00:00Z"}`},
		{"wrong key", `{"key":"abv_admin_wrong"}`, "401\n" + headers + private + robots +
			`{"error":{"code":"admin.denied","details":[],"message":"admin request refused","trace_id":""}}`},
		{"a code is an unknown field", `{"key":"` + testKey + `","code":"123456"}`, "400\n" + headers + private + robots +
			`{"error":{"code":"admin.invalid","details":[],"message":"admin request refused","trace_id":""}}`},
	} {
		w := serve(t, testHandler(successStore(), nil), loginRequest(tc.body))
		var got strings.Builder
		fmt.Fprintf(&got, "%d\n", w.Code)
		header := w.Result().Header
		for _, name := range slices.Sorted(maps.Keys(header)) {
			for _, value := range header[name] {
				fmt.Fprintf(&got, "%s: %s\n", name, value)
			}
		}
		got.WriteString(w.Body.String())
		if got.String() != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got.String(), tc.want)
		}
	}
}
