package http

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const VerificationPath = "/v1/reports/verify"

type verificationInput struct {
	serial, hash string
	page         int
}

func decodeVerification(r *http.Request) (verificationInput, error) {
	var in verificationInput
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" || r.URL.RawQuery != "" || r.URL.ForceQuery || r.Header.Get("Content-Encoding") != "" {
		return in, domain.ErrInvalid
	}
	raw, err := httpapi.ReadBody(r, 512)
	var fields map[string]json.RawMessage
	if err != nil || httpapi.DecodeJSON(raw, &fields) != nil {
		return in, domain.ErrInvalid
	}
	in.page = 1
	for k, v := range fields {
		switch k {
		case "serial":
			if json.Unmarshal(v, &in.serial) != nil {
				return in, domain.ErrInvalid
			}
		case "page":
			in.page = 0
			if json.Unmarshal(v, &in.page) != nil {
				return in, domain.ErrInvalid
			}
		case "sha256":
			if json.Unmarshal(v, &in.hash) != nil || in.hash == "" {
				return in, domain.ErrInvalid
			}
		default:
			return in, domain.ErrInvalid
		}
	}
	return in, nil
}

// RegisterVerification is an anonymous read. The small POST keeps serials and
// file digests out of URLs, access logs, browser history and shared caches.
func RegisterVerification(router chi.Router, src app.Issuances) {
	router.Post(VerificationPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		in, err := decodeVerification(r)
		if err != nil {
			orgapi.WriteError(w, r, orgapi.Malformed)
			return
		}
		result, err := app.VerifyReport(r.Context(), src, in.serial, in.page, in.hash)
		switch {
		case errors.Is(err, domain.ErrInvalid):
			orgapi.WriteError(w, r, orgapi.Malformed)
		case errors.Is(err, app.ErrNotFound):
			orgapi.WriteError(w, r, orgapi.NotFound)
		case err != nil:
			orgapi.WriteError(w, r, orgapi.Unavailable)
		default:
			w.Header().Set("Content-Type", "application/json")
			receipt := map[string]any{
				"serial": result.Serial, "page": result.Page, "pages": result.Pages,
				"issued_at": result.IssuedAt.Format(time.RFC3339), "status": result.Status,
			}
			if result.Reference != (domain.PageProof{}) {
				receipt["text_sha256"], receipt["image_sha256"] = result.Reference.Text, result.Reference.Image
			}
			_ = json.NewEncoder(w).Encode(receipt)
		}
	})
}
