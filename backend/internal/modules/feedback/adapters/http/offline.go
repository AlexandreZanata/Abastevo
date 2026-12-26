package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// offline dispatches only the paired header and body marker. Refusing an
// incomplete pair prevents fallback to an ordinary write if a proxy strips
// the key, or a client reaches a server built before offline delivery.
func (h Handler) offline(w http.ResponseWriter, r *http.Request, account string, session sessionDTO, marker, revision json.RawMessage, command application.OfflineCommand) bool {
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) == 0 && marker == nil && revision == nil {
		return false
	}
	if len(keys) != 1 || !application.ValidOfflineID(keys[0]) || string(marker) != "true" ||
		command.Kind != application.OfflineComment && (json.Unmarshal(revision, &command.Revision) != nil || command.Revision < 1 || command.Revision > 2147483647) {
		bad(w, r)
		return true
	}
	if h.Offline == nil {
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "feedback.offline-disabled", "offline delivery unavailable", nil)
		return true
	}
	command.Key = keys[0]
	result, err := h.Offline.Deliver(r.Context(), account, session.FamilyID, session.AccessToken, command)
	switch {
	case errors.Is(err, application.ErrOfflineConflict):
		httpapi.WriteError(w, r, http.StatusConflict, "feedback.idempotency-conflict", "idempotency key already used", nil)
	case err != nil:
		fail(w, r, err)
	case command.Kind == application.OfflineComment:
		write(w, r, http.StatusCreated, map[string]any{"comment": commentJSONOf(result.Comment)})
	case command.Kind == application.OfflineVote:
		tally, err := tallyJSONOf(result.Tally)
		if err != nil {
			fail(w, r, err)
			return true
		}
		write(w, r, http.StatusOK, map[string]any{"tally": tally})
	case command.Kind == application.OfflineReport:
		write(w, r, http.StatusAccepted, map[string]string{"status": "reported"})
	}
	return true
}
