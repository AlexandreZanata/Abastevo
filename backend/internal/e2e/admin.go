package e2e

import (
	"net/http"
	"strings"
)

// changeReason is what the audit log keeps for every change of a journey.
const changeReason = "end-to-end check"

// fence is the only network that reaches the back office. No other synthetic
// address begins like it.
const fence = "198.19.255."

func insideFence(address string) string {
	return fence + address[strings.LastIndex(address, ".")+1:]
}

// Admin is a person signed in to the back office.
type Admin struct {
	*Client
}

// backofficeClient is a browser on the page of the back office.
func backofficeClient(t T, target *Target) *Admin {
	t.Helper()
	a := &Admin{NewClient(t, target)}
	a.address = insideFence(a.address)
	a.Header.Set("Origin", target.Stack.AdminOrigin)
	return a
}

// NewAdmin signs in with the owner key of the stack.
func NewAdmin(t T, target *Target) *Admin {
	t.Helper()
	return signInAdmin(t, target, target.Stack.adminKey)
}

func signInAdmin(t T, target *Target, key string) *Admin {
	t.Helper()
	a := backofficeClient(t, target)
	answer := a.Post("/v1/admin/session", Body{"key": key}).Want(http.StatusOK)
	a.Header.Set("X-Admin-CSRF", answer.Text("csrf_token"))
	cookies := (&http.Response{Header: answer.Header}).Cookies()
	if len(cookies) != 1 || cookies[0].Name != "__Host-abv_admin" || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("sign-in set the cookies %v", answer.Header.Values("Set-Cookie"))
	}
	a.Header.Set("Cookie", cookies[0].Name+"="+cookies[0].Value)
	return a
}

// changeRequest is one audited mutation, under its own idempotency key.
func (a *Admin) changeRequest(path string, body Body) *http.Request {
	a.t.Helper()
	request := a.Request(http.MethodPost, path, body.With(Body{"reason": changeReason}))
	request.Header.Set("Idempotency-Key", NewID(a.t))
	return request
}

func (a *Admin) change(path string, body Body) Answer {
	a.t.Helper()
	return a.Send(a.changeRequest(path, body))
}
