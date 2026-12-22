package http

import (
	"errors"
	"fmt"
	"testing"

	data "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

// A series without the fuel is an answer; only an unknown failure is an outage
// that a client may retry (B-BR-EMP-841).
func TestWatchRefusalsAreToldApartFromAnOutage(t *testing.T) {
	for name, tc := range map[string]struct{ err, want error }{
		"unknown series":       {data.ErrDatasetNotFound, orgapi.NotFound},
		"rights pending":       {domain.ErrRightsPending, orgapi.NotFound},
		"no sample of fuel":    {fmt.Errorf("watch: %w", data.ErrSeriesUnavailable), orgapi.NotFound},
		"already followed":     {data.ErrWatchConflict, orgapi.Conflict},
		"invalid choice":       {domain.ErrInvalidDataset, orgapi.ValidationFailed},
		"database unavailable": {errors.New("synthetic outage"), orgapi.Unavailable},
	} {
		if got := watchError(tc.err); !errors.Is(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}
