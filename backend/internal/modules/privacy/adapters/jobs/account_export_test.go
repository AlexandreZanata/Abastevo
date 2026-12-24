package jobs

import (
	"context"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

func TestAccountExportJobCarriesTheRequestIdentityOnly(t *testing.T) {
	built := ""
	h := AccountExport{Build: func(_ context.Context, id string) error { built = id; return nil }}
	if h.Kind() != "account-export-build" || h.Version() != 1 {
		t.Fatal(h.Kind(), h.Version())
	}
	if err := h.Handle(context.Background(), jobs.Job{Payload: AccountExportPayload("export-1")}); err != nil || built != "export-1" {
		t.Fatal(built, err)
	}
	for _, bad := range []string{`{`, `{"version":2,"export_id":"x"}`, `{"version":1}`} {
		if h.Handle(context.Background(), jobs.Job{Payload: []byte(bad)}) == nil {
			t.Error("accepted", bad)
		}
	}
}
