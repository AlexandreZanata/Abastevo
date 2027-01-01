package http

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// downStore is a store whose database stopped answering for session reads.
type downStore struct{ application.Store }

func (downStore) Family(context.Context, string) (domain.SessionFamily, bool, error) {
	return domain.SessionFamily{}, false, errors.New("dial tcp 10.0.0.1:5432: connection refused")
}

// The app refreshes its session on its own. A 401 here once made it drop the
// session and delete the saved account key because the database was down.
func TestDatabaseOutageNeverLooksLikeARefusedSession(t *testing.T) {
	f := newProviderHandler(t)
	sess := f.signup(t, "outage@example.invalid", "482916")
	svc := svcOf(t, f)
	healthy := svc.Store
	svc.Store = downStore{healthy}
	refresh := `{"family_id":"` + sess.FamilyID + `","refresh_token":"` + sess.RefreshToken + `"}`
	for path, body := range map[string]string{
		"/v1/accounts/sessions/refresh": refresh,
		"/v1/accounts/sessions/revoke":  deleteBody(sess),
		"/v1/accounts/providers/list":   deleteBody(sess),
		"/v1/accounts/bindings/list":    deleteBody(sess),
		"/v1/accounts/deletion/preview": deleteBody(sess),
		"/v1/accounts/deletion":         deleteBody(sess),
	} {
		rec := f.call(t, "POST", path, body)
		if rec.Code != 503 || !strings.Contains(rec.Body.String(), `"account.unavailable"`) || strings.Contains(rec.Body.String(), "5432") {
			t.Errorf("%s during an outage: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	svc.Store = healthy
	if rec := f.call(t, "POST", "/v1/accounts/sessions/refresh", refresh); rec.Code != 200 {
		t.Fatalf("the session must survive the outage: %d %s", rec.Code, rec.Body.String())
	}
	// A session that does not exist is still a refusal.
	if rec := f.call(t, "POST", "/v1/accounts/sessions/refresh", `{"family_id":"missing","refresh_token":"bad"}`); rec.Code != 401 {
		t.Fatalf("unknown session: %d", rec.Code)
	}
}
