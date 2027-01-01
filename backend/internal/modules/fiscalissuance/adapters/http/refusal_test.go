package http

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/cash"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

// BUC-FIS-148. The panel and the signed API name the same refusal.
func TestSpecificRefusals(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{ledger.ErrInsufficientStock, 409, "STOCK_INSUFFICIENT"},
		{ledger.ErrStale, 409, "STOCK_CHANGED"},
		{app.ErrUnit, 422, "STOCK_PRODUCT_MISMATCH"},
		{app.ErrOpening, 409, "OPENING_UNAVAILABLE"},
		{app.ErrDraftReserved, 409, "DRAFT_RESERVED"},
		{app.ErrPartyDiffers, 422, "VALIDATION_FAILED"},
		{app.ErrPartyErased, 422, "VALIDATION_FAILED"},
		{app.ErrPartySupplier, 422, "VALIDATION_FAILED"},
		{cash.ErrReference, 409, "BANK_REFERENCE_IN_USE"},
		{cash.ErrConflict, 409, "CONFLICT"},
		{app.ErrConflict, 409, "CONFLICT"},
		{app.ErrAfterToday, 422, "VALIDATION_FAILED"},
		{app.ErrTooEarly, 422, "VALIDATION_FAILED"},
		{site.ErrRequired, 409, "ESTABLISHMENT_REQUIRED"},
		{site.ErrUndecided, 409, "ESTABLISHMENT_DEFAULT_REQUIRED"},
		{site.ErrClosed, 409, "ESTABLISHMENT_CLOSED"},
		{site.ErrPair, 409, "ESTABLISHMENT_PAIR_REFUSED"},
		{site.ErrDecided, 409, "CONFLICT"},
		{site.ErrUnknown, 404, "NOT_FOUND"},
		{errors.New("private detail"), 503, "UNAVAILABLE"},
	} {
		err := fmt.Errorf("private detail: %w", c.err)
		panel := httptest.NewRecorder()
		orgapi.WriteError(panel, httptest.NewRequest("POST", "/", nil), mapped(err, ""))
		signed := httptest.NewRecorder()
		machineError(signed, err)
		for _, w := range []*httptest.ResponseRecorder{panel, signed} {
			if w.Code != c.status || !strings.Contains(w.Body.String(), `"code":"`+c.code+`"`) || strings.Contains(w.Body.String(), "private") {
				t.Fatalf("%v answered %d %s", c.err, w.Code, w.Body)
			}
		}
	}
}

// B-BR-FIS-104. The panel receives the name of each missing code and nothing else.
func TestMissingCodesRefusal(t *testing.T) {
	w := httptest.NewRecorder()
	err := fmt.Errorf("private detail: %w", app.RTCMissing{Fields: []string{"operation", "cst", "classification"}})
	orgapi.WriteError(w, httptest.NewRequest("POST", "/", nil), mapped(err, ""))
	want := `"details":[{"field":"operation","code":"REQUIRED"},{"field":"cst","code":"REQUIRED"},{"field":"classification","code":"REQUIRED"}]`
	if w.Code != 422 || !strings.Contains(w.Body.String(), `"code":"VALIDATION_FAILED"`) || !strings.Contains(w.Body.String(), want) || strings.Contains(w.Body.String(), "private") {
		t.Fatal(w.Code, w.Body)
	}
}

// B-BR-FIS-231/232. Only the panel names this refusal. A signed client has no
// party operation, so there it stays an unexpected failure.
func TestPartyDocumentRefusal(t *testing.T) {
	panel, signed := httptest.NewRecorder(), httptest.NewRecorder()
	orgapi.WriteError(panel, httptest.NewRequest("POST", "/", nil), mapped(app.ErrPartyDocument, ""))
	machineError(signed, app.ErrPartyDocument)
	if panel.Code != 409 || !strings.Contains(panel.Body.String(), `"code":"PARTY_DOCUMENT_TAKEN"`) || signed.Code != 503 {
		t.Fatal(panel.Code, panel.Body, signed.Code)
	}
}
