package http

import (
	"errors"
	"mime"
	"net/http"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

const CookieName = "__Host-abv_pauta_ref"

type Referral struct {
	Store  adapters.Store
	Origin string
}

func (h Referral) RegisterRoutes(r chi.Router) {
	if h.Store.Enabled {
		r.Post("/v1/pauta/referral", h.consent)
	}
}

func (h Referral) consent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	reject := func(status int) {
		httpapi.WriteError(w, r, status, "pauta.referral.refused", "referral consent refused", nil)
	}
	if h.Origin == "" || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != h.Origin {
		reject(http.StatusForbidden)
		return
	}
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" || r.URL.RawQuery != "" {
		reject(http.StatusBadRequest)
		return
	}
	raw, err := httpapi.ReadBody(r, 1024)
	if errors.Is(err, httpapi.ErrBodyTooLarge) {
		reject(http.StatusRequestEntityTooLarge)
		return
	}
	var dto struct {
		Code    string `json:"code"`
		Consent *bool  `json:"consent"`
	}
	if err != nil || httpapi.DecodeJSON(raw, &dto) != nil || dto.Consent == nil {
		reject(http.StatusBadRequest)
		return
	}
	cookie := &http.Cookie{Name: CookieName, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1, Expires: time.Unix(1, 0).UTC()}
	if *dto.Consent {
		if len(h.Store.CookieKey) < 32 {
			reject(http.StatusServiceUnavailable)
			return
		}
		now := time.Now().UTC()
		cookie.Value, err = h.Store.IssueCookie(dto.Code, now)
		if err != nil {
			reject(http.StatusBadRequest)
			return
		}
		cookie.MaxAge = int(adapters.CookieTTL / time.Second)
		cookie.Expires = now.Add(adapters.CookieTTL)
	}
	http.SetCookie(w, cookie)
	w.WriteHeader(http.StatusNoContent)
}
