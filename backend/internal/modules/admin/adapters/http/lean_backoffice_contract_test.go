package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// ADM-06, 07, 08 and 12, and B-BR-BO-04: contracts/lean/Abastevo/Rules/BackofficeDoor.lean.
// The three commands go through the real router, middleware and handlers; only
// the store is a fake, and it counts what ran.
func TestLeanBackofficeDoor(t *testing.T) {
	type in struct {
		Networks                   []string
		Keys                       []int
		Client, Who, Command, Body string
		Blocks, Origin, CSRF, Key  bool
		Fingerprint, Reason        int
	}
	type out struct {
		Status int
		Code   string
		Ran    bool
	}
	fingerprint := func(key int) string { return fmt.Sprintf("synthetic-%d", key) }
	leancontract.Replay(t, "backoffice/door", func(c in) out {
		store := successStore()
		switch c.Who {
		case "refused":
			store.authErr = domain.ErrUnauthorized
		case "unavailable":
			store.authErr = domain.ErrUnavailable
		case "owner":
			store.session.KeyFingerprint = fingerprint(c.Fingerprint)
		case "employee":
			store.session.MemberID = "member"
			store.session.Permissions = []domain.Permission{domain.ModerationRead, domain.ModerationDecide}
			if c.Blocks {
				store.session.Permissions = append(store.session.Permissions, domain.ModerationBlock)
			}
		}
		handler := testHandler(store, func(h *Handler) {
			for _, network := range c.Networks {
				h.AllowedCIDRs = append(h.AllowedCIDRs, netip.MustParsePrefix(network))
			}
			h.Service.Keys = nil
			for _, key := range c.Keys {
				configured := domain.ConfiguredKey{Hash: strings.Repeat("0", 64), Fingerprint: fingerprint(key)}
				h.Service.Keys = append(h.Service.Keys, configured)
			}
			h.ClientIP = func(*http.Request) (string, error) {
				if c.Client == "" {
					return "", errors.New("synthetic: no address")
				}
				return c.Client, nil
			}
		})
		blocks := 0
		router := chi.NewRouter()
		handler.RegisterRoutes(router)
		guarded := router.With(handler.AdminMiddleware()...)
		guarded.Post("/v1/admin/moderation/cases/{id}/block", func(w http.ResponseWriter, r *http.Request) {
			var dto struct {
				Reason string `json:"reason"`
			}
			reason := func() string { return dto.Reason }
			if _, ok := handler.Command(w, r, "admin.moderation.block", "moderation_case", &dto, reason); ok {
				blocks++
				w.WriteHeader(http.StatusNoContent)
			}
		})

		method, path := http.MethodDelete, "/v1/admin/session"
		switch c.Command {
		case "block":
			method, path = http.MethodPost, "/v1/admin/moderation/cases/"+testMutation+"/block"
		case "revoke-all":
			method, path = http.MethodPost, "/v1/admin/sessions/revoke-all"
		}
		// Spaces around the reason do not count, and a letter with an accent is one character.
		body := `{"reason":"  ` + strings.Repeat("ç", c.Reason) + ` "}`
		switch c.Body {
		case "malformed":
			body = `{"reason":`
		case "too-large":
			body = `{"reason":"` + strings.Repeat("x", maxBodyBytes) + `"}`
		}
		req := sessionRequest(method, path, body)
		if c.Who == "nobody" {
			req.Header.Del("Cookie")
		}
		if !c.Origin {
			req.Header.Set("Origin", testOrigin+".example.net")
		}
		if !c.CSRF {
			req.Header.Set(csrfHeader, testCSRF+"x")
		}
		if !c.Key {
			req.Header.Set(idempotencyHeader, "1")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var refusal struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &refusal)
		return out{w.Code, refusal.Error.Code, store.logouts+store.revokes+blocks == 1}
	})
}

// directoryStore keeps what the directory was asked for.
type directoryStore struct {
	*fakeStore
	asked *app.AccountFilter
}

func (d *directoryStore) ListAccounts(_ context.Context, filter app.AccountFilter) ([]app.AccountRow, error) {
	d.asked = &filter
	return nil, nil
}

// B-BR-ADM-13: contracts/lean/Abastevo/Rules/BackofficeData.lean.
func TestLeanBackofficeDirectory(t *testing.T) {
	type in struct {
		Who, Status, Access string
		Search              int
		Limit               *int
	}
	type out struct{ Status, Size int }
	leancontract.Replay(t, "backoffice/directory", func(c in) out {
		store := &directoryStore{fakeStore: successStore()}
		if c.Who != "owner" {
			store.session.MemberID, store.session.Permissions = "member", []domain.Permission{domain.UsageRead}
			if c.Who == "reader" {
				store.session.Permissions = []domain.Permission{domain.AccountsRead}
			}
		}
		handler := testHandler(store.fakeStore, func(h *Handler) { h.Service.Store = store })
		text := strings.Repeat("a", c.Search)
		// The spaces around a search are not part of it.
		query := url.Values{"q": {"  " + text + " "}, "status": {c.Status}, "access": {c.Access}}
		if c.Limit != nil {
			query.Set("limit", fmt.Sprint(*c.Limit))
		}
		w := serve(t, handler, sessionRequest(http.MethodGet, "/v1/admin/accounts?"+query.Encode(), ""))
		if store.asked == nil {
			return out{Status: w.Code}
		}
		if store.asked.Query != text || store.asked.Status != c.Status || store.asked.Access != c.Access {
			t.Errorf("%+v: the store was asked for %+v", c, *store.asked)
		}
		// The store reads one account more, which says that there is a next page.
		return out{w.Code, store.asked.Limit - 1}
	})
}
