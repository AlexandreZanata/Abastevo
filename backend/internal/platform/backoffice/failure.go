package backoffice

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"

	evidencepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// Causes that the answer does not tell apart, but the log does (B-BR-BO-32,
// B-BR-BO-41, B-BR-EMP-689).
const (
	causeStorage  httpapi.FailureClass = "storage"
	causeMismatch httpapi.FailureClass = "mismatch"
	causeCompany  httpapi.FailureClass = "company-index-mismatch"
)

// noteFailure is a variable for the tests.
var noteFailure = httpapi.NoteFailure

// note keeps the cause of a 503 for the log. A fixed cause hides that the client
// left, which is not a failure, so that is asked here.
func note(r *http.Request, err error) {
	if !errors.Is(r.Context().Err(), context.Canceled) {
		noteFailure(r.Context(), err)
	}
}

func failed(w http.ResponseWriter, r *http.Request, err error) {
	note(r, err)
	unavailable(w, r)
}

// photoCause tells changed bytes and a refusal of the database from a storage
// that gives no photo.
func photoCause(err error) error {
	var database *pgconn.PgError
	switch {
	case errors.Is(err, evidencepg.ErrPhotoUnverified):
		return causeMismatch
	case errors.As(err, &database):
		return err
	}
	return causeStorage
}
