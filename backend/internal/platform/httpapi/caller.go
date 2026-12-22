package httpapi

import (
	"errors"
	"net/http"
)

// ErrProofUnchecked marks a request proof that the server could not check, for
// example because the database did not answer. It says nothing about the proof:
// a phone that reads a 401 registers its key again and repeats the write.
var ErrProofUnchecked = errors.New("httpapi: request proof not checked")

// WriteCallerError answers a request whose caller is not known: 503 when the
// proof could not be checked and 401 for every other error, so an error that
// nobody marked still refuses the caller.
func WriteCallerError(w http.ResponseWriter, r *http.Request, module string, err error) {
	if errors.Is(err, ErrProofUnchecked) {
		w.Header().Set("Retry-After", "5")
		WriteError(w, r, http.StatusServiceUnavailable, module+".unavailable", "try again later", nil)
		return
	}
	WriteError(w, r, http.StatusUnauthorized, module+".auth-required", "authentication required", nil)
}
