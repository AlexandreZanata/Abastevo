package application_test

import (
	"errors"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/application"
)

// B-BR-EMP-369: a damage has the kind null and nothing else. The model has no word for the empty text, because the
// parser refuses it before the report is built; for an incident the report itself would refuse it.
func TestEmp3ADamageWithAnEmptyKindIsMalformed(t *testing.T) {
	if _, err := app.ParseReport(reportOperation(t, nil)); err != nil {
		t.Fatal("a damage without a kind was refused", err)
	}
	empty := func(_, p map[string]any) { p["incident_kind"] = "" }
	if _, err := app.ParseReport(reportOperation(t, empty)); !errors.Is(err, app.ErrMalformed) {
		t.Fatal("the empty kind of a damage was read as no kind", err)
	}
}
