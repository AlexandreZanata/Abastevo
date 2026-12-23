package adapters

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/driverprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

type Handler struct {
	Store Store
	// Uploads bounds how often one account may send a photo: each one is
	// decoded, stored and replaces the last. Nil sets no bound.
	Uploads      *readlimit.Allowance[string]
	Authenticate func(*http.Request, string, string) (Owner, error)
}

func (h Handler) RegisterRoutes(r chi.Router) {
	r.Get("/v1/community/drivers/ranking", h.ranking)
	r.Get("/v1/community/drivers/{public_alias}", h.profile)
	r.Get("/v1/community/drivers/{public_alias}/photo", h.photo)
	r.Post("/v1/community/drivers/{public_alias}/photo/report", h.report)
	r.Post("/v1/community/drivers/me", h.owner(false, false))
	r.Post("/v1/community/drivers/me/photo", h.owner(true, false))
	r.Post("/v1/community/drivers/me/photo/remove", h.owner(false, true))
}

// driver is shown by its public name when the owner confirmed one, else by
// the alias, which stays the route key (B-BR-DRIVER-PROFILE-01).
type driver struct {
	Alias         string  `json:"public_alias"`
	Name          *string `json:"public_name"`
	Contributions int64   `json:"contributions"`
	HasPhoto      bool    `json:"has_photo"`
}

func public(row db.DriverStatsRow) driver {
	return driver{row.Alias, publicName(row.PublicName), row.Contributions, row.HasPhoto}
}

var errInvalid = errors.New("invalid driver request")

func query(raw string) (db.DriverStatsParams, error) {
	p := db.DriverStatsParams{MaxRows: 20}
	params, err := url.ParseQuery(raw)
	if err != nil {
		return p, errInvalid
	}
	for key, values := range params {
		if len(values) != 1 || values[0] == "" {
			return p, errInvalid
		}
		switch key {
		case "state":
			p.Uf = values[0]
		case "municipality_code":
			p.City = values[0]
		case "limit":
			n, err := strconv.ParseInt(values[0], 10, 32)
			if err != nil || n < 1 || n > 50 {
				return p, errInvalid
			}
			p.MaxRows = int32(n)
		default:
			return p, errInvalid
		}
	}
	if !domain.ValidScope(p.Uf, p.City) {
		return p, errInvalid
	}
	return p, nil
}

func (h Handler) ranking(w http.ResponseWriter, r *http.Request) {
	p, err := query(r.URL.RawQuery)
	if err != nil {
		failure(w, r, err)
		return
	}
	rows, err := db.New(h.Store.Pool).DriverStats(r.Context(), p)
	if err != nil {
		failure(w, r, err)
		return
	}
	items := make([]driver, len(rows))
	for i, row := range rows {
		items[i] = public(row)
	}
	respond(w, r, map[string][]driver{"items": items})
}

func (h Handler) profile(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		failure(w, r, errInvalid)
		return
	}
	row, err := profile(r.Context(), db.New(h.Store.Pool), chi.URLParam(r, "public_alias"))
	if err != nil {
		failure(w, r, err)
		return
	}
	respond(w, r, public(row))
}

func (h Handler) photo(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		failure(w, r, errInvalid)
		return
	}
	body, err := h.Store.Photo(r.Context(), chi.URLParam(r, "public_alias"))
	if err != nil {
		failure(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(body)
}

type credentials struct {
	Family string `json:"family_id"`
	Token  string `json:"access_token"`
}

type upload struct {
	credentials
	JPEG    string `json:"jpeg_base64"`
	Publish bool   `json:"publish"`
}

// command decodes one bounded JSON command with its session proof and restores
// the exact bytes, which a signature covers.
func command(r *http.Request, maxBytes int64, dst any, proof *credentials) error {
	mimeType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mimeType != "application/json" || r.URL.RawQuery != "" {
		return errInvalid
	}
	raw, err := httpapi.ReadBody(r, maxBytes)
	if err != nil {
		return err
	}
	if httpapi.DecodeJSON(raw, dst) != nil {
		return errInvalid
	}
	var family pgtype.UUID
	if family.Scan(proof.Family) != nil || proof.Token == "" || len(proof.Token) > 512 {
		return ErrUnauthorized
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	r.ContentLength = int64(len(raw))
	return nil
}

// signed resolves the account of a command from its session and key.
func (h Handler) signed(r *http.Request, maxBytes int64, dst any, proof *credentials) (Owner, error) {
	if err := command(r, maxBytes, dst, proof); err != nil {
		return Owner{}, err
	}
	if h.Authenticate == nil {
		return Owner{}, ErrUnauthorized
	}
	return h.Authenticate(r, proof.Family, proof.Token)
}

func (h Handler) owner(publish, remove bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input upload
		var dst any = &input.credentials
		maxBytes := int64(2048)
		if publish {
			dst = &input
			maxBytes = 720 << 10
		}
		owner, err := h.signed(r, maxBytes, dst, &input.credentials)
		if err != nil {
			failure(w, r, err)
			return
		}
		var row db.DriverStatsRow
		if publish {
			if !input.Publish || len(input.JPEG) > base64.StdEncoding.EncodedLen(application.MaxPhotoBytes) || strings.ContainsAny(input.JPEG, "\r\n") {
				failure(w, r, errInvalid)
				return
			}
			photo, decodeErr := base64.StdEncoding.Strict().DecodeString(input.JPEG)
			if decodeErr != nil {
				failure(w, r, errInvalid)
				return
			}
			if h.Uploads != nil {
				if wait := h.Uploads.Spend(owner.ID); wait > 0 {
					failure(w, r, &QuotaError{RetryAfterSeconds: int(wait/time.Second) + 1})
					return
				}
			}
			row, err = h.Store.Publish(r.Context(), owner, photo)
		} else {
			row, err = h.Store.Me(r.Context(), owner, remove)
		}
		if err != nil {
			failure(w, r, err)
			return
		}
		respond(w, r, public(row))
	}
}

type receipt struct {
	ID        string    `json:"report_id"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
	Replayed  bool      `json:"replayed"`
}

// report accepts one frozen reason about the photo the alias shows now.
func (h Handler) report(w http.ResponseWriter, r *http.Request) {
	var input struct {
		credentials
		Reason string `json:"reason"`
	}
	reporter, err := h.signed(r, 2048, &input, &input.credentials)
	if err != nil {
		failure(w, r, err)
		return
	}
	if !domain.ValidReportReason(input.Reason) {
		failure(w, r, errInvalid)
		return
	}
	filed, err := h.Store.Report(r.Context(), reporter, chi.URLParam(r, "public_alias"), input.Reason)
	if err != nil {
		failure(w, r, err)
		return
	}
	respond(w, r, map[string]receipt{"receipt": {filed.ID, filed.Reason, filed.CreatedAt.UTC(), filed.Replayed}})
}

func respond(w http.ResponseWriter, r *http.Request, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		failure(w, r, err)
		return
	}
	httpapi.WriteJSON(w, r, http.StatusOK, "private, no-store", body)
}

func failure(w http.ResponseWriter, r *http.Request, err error) {
	status, code := http.StatusServiceUnavailable, "unavailable"
	var quota *QuotaError
	switch {
	case errors.As(err, &quota):
		w.Header().Set("Retry-After", strconv.Itoa(quota.RetryAfterSeconds))
		status, code = http.StatusTooManyRequests, "rate-limited"
	case errors.Is(err, ErrOwnPhoto):
		status, code = http.StatusBadRequest, "own-photo"
	case errors.Is(err, ErrRemovedByModeration):
		status, code = http.StatusConflict, "photo-removed"
	case errors.Is(err, errInvalid), errors.Is(err, application.ErrPhoto):
		status, code = http.StatusBadRequest, "invalid"
	case errors.Is(err, httpapi.ErrBodyTooLarge):
		status, code = http.StatusRequestEntityTooLarge, "too-large"
	case errors.Is(err, ErrUnauthorized):
		status, code = http.StatusUnauthorized, "unauthorized"
	case errors.Is(err, pgx.ErrNoRows):
		status, code = http.StatusNotFound, "not-found"
	case errors.Is(err, ErrSuperseded):
		status, code = http.StatusConflict, "superseded"
	}
	httpapi.WriteError(w, r, status, "driver-profile."+code, http.StatusText(status), nil)
}
