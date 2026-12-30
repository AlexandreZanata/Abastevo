package backoffice

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

// sourceView is one data source as the last daily check found it. The panel has the
// words for the codes (B-BR-HEALTH-10).
type sourceView struct {
	Source     string     `json:"source"`
	State      *string    `json:"state"`
	Reason     string     `json:"reason"`
	Since      *string    `json:"since"`
	DataOn     *string    `json:"data_on"`
	FailedDays int        `json:"failed_days"`
	HandMade   bool       `json:"hand_made"`
	CheckedAt  *time.Time `json:"checked_at"`
}

func (s Suite) registerSources(r chi.Router) {
	r.Get("/v1/admin/sources", s.listSources)
}

func (s Suite) listSources(w http.ResponseWriter, r *http.Request) {
	listed, err := sourcehealth.List(r.Context(), s.Pool)
	if err != nil {
		httpapi.NoteFailure(r.Context(), err)
		unavailable(w, r)
		return
	}
	items := make([]sourceView, 0, len(listed))
	for _, one := range listed {
		view := sourceView{Source: one.Source.ID, HandMade: one.Source.HandMade}
		if one.Checked {
			state, at := string(one.Check.State), one.Check.CheckedAt.UTC()
			view.State, view.Reason, view.FailedDays, view.CheckedAt = &state, one.Check.Reason, one.Check.FailedDays, &at
			view.Since, view.DataOn = dayOrNil(one.Check.Since), dayOrNil(one.Check.EditionOn)
		}
		items = append(items, view)
	}
	adminhttp.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func dayOrNil(day time.Time) *string {
	if day.IsZero() {
		return nil
	}
	text := day.Format(time.DateOnly)
	return &text
}
