package adapters

import (
	"net/http"
	"net/url"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
)

// Authenticate one registered method before a token or revocation can reach
// the ledger. Consume credential fields so only operation parameters remain.
func (s *server) authenticateClient(r *http.Request, form url.Values) (string, bool) {
	id, secret := form.Get("client_id"), form.Get("client_secret")
	method := domain.Public
	switch {
	case len(r.Header.Values("Authorization")) > 0:
		if len(r.Header.Values("Authorization")) != 1 || form.Has("client_id") || form.Has("client_secret") {
			return "", false
		}
		user, password, ok := r.BasicAuth()
		if !ok {
			return "", false
		}
		var idErr, secretErr error
		id, idErr = url.QueryUnescape(user)
		secret, secretErr = url.QueryUnescape(password)
		if idErr != nil || secretErr != nil {
			return "", false
		}
		method = domain.SecretBasic
	case form.Has("client_secret"):
		method = domain.SecretPost
	}
	form.Del("client_id")
	form.Del("client_secret")
	return id, s.registry.Authenticate(id, method, secret)
}
