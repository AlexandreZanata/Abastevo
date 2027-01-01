package http

import (
	"context"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

func TestDeletionPreviewOnlyNamesMyMembershipsAndNeverDeletes(t *testing.T) {
	f := newProviderHandler(t)
	sess := f.signup(t, "preview@example.invalid", "482916")
	me, err := f.handler.Service.ValidateAccess(t.Context(), sess.FamilyID, sess.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	const path = "/v1/accounts/deletion/preview"
	body := deleteBody(sess)
	if got := f.call(t, "POST", path, body); got.Code != 503 {
		t.Fatalf("missing reader: %d", got.Code)
	}
	calls := 0
	f.handler.PreviewExit = func(_ context.Context, id string, limit int, after string) ([]kernel.ExitOrganization, string, error) {
		calls++
		if id != me || limit != 50 || after != "" {
			t.Fatal("unbound preview")
		}
		return []kernel.ExitOrganization{{ID: "203426b6-7ccb-4f63-b0d9-a3afcc525f52", Name: "Fleet", LastOwner: true}}, "", nil
	}
	for _, bad := range []string{strings.Replace(body, sess.AccessToken, "untrusted", 1), body[:len(body)-1] + ",\"account_id\":\"forged\"}", body[:len(body)-1] + ",\"after_org_id\":\"invalid\"}"} {
		got := f.call(t, "POST", path, bad)
		if got.Code < 400 || got.Code >= 500 || strings.Contains(got.Body.String(), "Fleet") || calls != 0 {
			t.Fatalf("accepted bad proof/filter: %d", got.Code)
		}
	}
	got := f.call(t, "POST", path, body)
	if got.Code != 200 || got.Header().Get("Cache-Control") != "no-store" || calls != 1 {
		t.Fatalf("preview %d", got.Code)
	}
	for _, s := range []string{`"last_owner":true`, `"name":"Fleet"`, `"retains":["EMPLOYEE_RECORD","BUSINESS_RECORDS"]`, `"next_after_org_id":""`} {
		if !strings.Contains(got.Body.String(), s) {
			t.Fatal("missing notice", s)
		}
	}
	if _, err = f.handler.Service.ValidateAccess(t.Context(), sess.FamilyID, sess.AccessToken); err != nil {
		t.Fatal("preview changed the session")
	}
	// Session revoked mid-preview fails closed without returning organization names.
	f.handler.PreviewExit = func(_ context.Context, id string, _ int, _ string) ([]kernel.ExitOrganization, string, error) {
		if err := f.handler.Service.RevokeAll(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		return []kernel.ExitOrganization{{ID: "203426b6-7ccb-4f63-b0d9-a3afcc525f52", Name: "SecretOrg", LastOwner: false}}, "", nil
	}
	if got := f.call(t, "POST", path, body); got.Code != 401 || strings.Contains(got.Body.String(), "SecretOrg") {
		t.Fatalf("revoked session returned preview: %d %s", got.Code, got.Body.String())
	}
}
