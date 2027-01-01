package correction

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

// taken keeps what the route asked to store.
type taken struct {
	application.CorrectionStore
	rows []application.CorrectionRow
}

func (s *taken) ForAccount(_ context.Context, _ string, work func(application.CorrectionStore) error) error {
	return work(s)
}

func (s *taken) CorrectionByKey(context.Context, string, string) (application.CorrectionRow, error) {
	return application.CorrectionRow{}, application.ErrCorrectionNotFound
}
func (s *taken) CountRecent(context.Context, string) (int64, error)               { return 0, nil }
func (s *taken) CountOpen(context.Context, string, string, string) (int64, error) { return 0, nil }

func (s *taken) CreateCorrection(_ context.Context, id, station, account, field string, value []byte, note, ref, proximity, key string) (application.CorrectionRow, bool, error) {
	row := application.CorrectionRow{ID: id, StationID: station, AccountID: account, Field: field, ProposedValue: value, Note: note,
		EvidenceRef: ref, ProximityBucket: proximity, ClientSubmissionID: key, Status: application.CorrectionPending}
	s.rows = append(s.rows, row)
	return row, true, nil
}

// COR-01: the request names one station and one field, and nothing that the
// contract does not know.
func TestSubmitTakesOneStationAndOneField(t *testing.T) {
	const station = "00000000-0000-4000-8000-000000000001"
	const head = `{"family_id":"f","access_token":"a","client_submission_id":"k",`
	const good = head + `"field":"brand","proposed_value":{"value":"Alfa"}}`
	for name, c := range map[string]struct {
		body   string
		status int
	}{
		"one field":                     {good, http.StatusCreated},
		"no field":                      {head + `"proposed_value":{"value":"Alfa"}}`, http.StatusBadRequest},
		"two fields in a list":          {head + `"field":["brand","address"],"proposed_value":{"value":"Alfa"}}`, http.StatusBadRequest},
		"the field twice":               {head + `"field":"brand","field":"address","proposed_value":{"value":"Alfa"}}`, http.StatusBadRequest},
		"a field that does not exist":   {head + `"field":"price","proposed_value":{"value":"5.99"}}`, http.StatusBadRequest},
		"a member of another field":     {head + `"field":"brand","proposed_value":{"value":"Alfa","street":"Rua A"}}`, http.StatusBadRequest},
		"the value twice in two cases":  {head + `"field":"brand","proposed_value":{"value":"Alfa","VALUE":"Beta"}}`, http.StatusBadRequest},
		"an unknown member of the body": {head + `"price":"5.99","field":"brand","proposed_value":{"value":"Alfa"}}`, http.StatusBadRequest},
		"no value":                      {head + `"field":"brand"}`, http.StatusBadRequest},
		"a value that is not an object": {head + `"field":"brand","proposed_value":"Alfa"}`, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			store := &taken{}
			router := chi.NewRouter()
			Handler{
				Service: application.CorrectionService{Store: store, Clock: time.Now,
					NewID: func() (string, error) { return "00000000-0000-4000-8000-0000000000aa", nil }},
				Sessions: func(context.Context, string, string) (string, error) { return "account", nil },
			}.RegisterRoutes(router)
			r := httptest.NewRequest(http.MethodPost, "/v1/stations/"+station+"/corrections", strings.NewReader(c.body))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != c.status || (len(store.rows) == 1) != (c.status == http.StatusCreated) {
				t.Fatalf("answered %d with %d corrections stored, want %d: %s", w.Code, len(store.rows), c.status, w.Body)
			}
			if len(store.rows) == 1 && (store.rows[0].StationID != station || store.rows[0].Field != "brand" || string(store.rows[0].ProposedValue) != `{"value":"Alfa"}`) {
				t.Fatalf("stored %+v", store.rows[0])
			}
		})
	}
}
