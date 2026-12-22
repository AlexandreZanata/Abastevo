package e2e

import "net/http"

// Admin is an employee of Abastevo signed in to the back office.
type Admin struct {
	*Client
}

// NewAdmin signs in with the owner key of the stack.
func NewAdmin(t T, target *Target) *Admin {
	t.Helper()
	a := &Admin{NewClient(t, target)}
	a.Header.Set("Origin", target.Stack.AdminOrigin)
	answer := a.Post("/v1/admin/session", Body{"key": target.Stack.adminKey}).Want(http.StatusOK)
	a.Header.Set("X-Admin-CSRF", answer.Text("csrf_token"))
	cookies := (&http.Response{Header: answer.Header}).Cookies()
	if len(cookies) != 1 || cookies[0].Name != "__Host-abv_admin" || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("sign-in set the cookies %v", answer.Header.Values("Set-Cookie"))
	}
	a.Header.Set("Cookie", cookies[0].Name+"="+cookies[0].Value)
	return a
}

// change asks for one audited mutation, under its own idempotency key.
func (a *Admin) change(path string, body Body) Answer {
	a.t.Helper()
	request := a.Request(http.MethodPost, path, body.With(Body{"reason": "end-to-end check"}))
	request.Header.Set("Idempotency-Key", NewID(a.t))
	return a.Send(request)
}
