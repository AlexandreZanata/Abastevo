package backoffice

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	evidencepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
)

func TestPhotoCause(t *testing.T) {
	refused := fmt.Errorf("read: %w", &pgconn.PgError{Code: "42501"})
	for name, tc := range map[string]struct{ err, want error }{
		"changed bytes":           {fmt.Errorf("photo: %w", evidencepg.ErrPhotoUnverified), causeMismatch},
		"no answer of the object": {errors.New("GET f/photo-1: 500"), causeStorage},
		"refused by the database": {refused, refused},
	} {
		if got := photoCause(tc.err); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
