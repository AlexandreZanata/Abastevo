package orgapi

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// B-BR-FIS-230/234: closed reasons, never a value of the person.
func TestPartyRefusalIsRegistered(t *testing.T) {
	for _, pair := range [][2]string{{"buyer", "DIFFERS_FROM_PARTY"}, {"buyer", "PARTY_ERASED"}, {"supplier_id", "NOT_MATCHING"}} {
		w := httptest.NewRecorder()
		WriteError(w, httptest.NewRequest("POST", "/", nil), PartyValidation(pair[0], pair[1]))
		if want := `"details":[{"field":"` + pair[0] + `","code":"` + pair[1] + `"}]`; w.Code != 422 || !strings.Contains(w.Body.String(), want) {
			t.Fatal(pair, w.Code, w.Body.String())
		}
	}
	for _, pair := range [][2]string{{"buyer", "52998224725"}, {"name", "NOT_MATCHING"}, {"", ""}} {
		if PartyValidation(pair[0], pair[1]) != Unavailable {
			t.Fatal("an unregistered refusal was accepted")
		}
	}
}

// B-BR-FIS-100/101: closed reasons, never the refused value.
func TestGoodsPreviewRefusalIsRegistered(t *testing.T) {
	for _, pair := range [][2]string{{"issued_at", "OUTSIDE_SCENARIO_PERIOD"},
		{"consumer_document", "REQUIRED_FROM_BRL_1000"}, {"consumer_document", "INVALID_DOCUMENT"}} {
		w := httptest.NewRecorder()
		WriteError(w, httptest.NewRequest("POST", "/", nil), GoodsPreviewValidation(pair[0], pair[1]))
		if want := `"details":[{"field":"` + pair[0] + `","code":"` + pair[1] + `"}]`; w.Code != 422 || !strings.Contains(w.Body.String(), want) {
			t.Fatal(pair, w.Code, w.Body.String())
		}
	}
	for _, pair := range [][2]string{{"consumer_document", "52998224725"}, {"issued_at", "2027-03-01"}, {"issued_at", "INVALID_DOCUMENT"}, {"", ""}} {
		if GoodsPreviewValidation(pair[0], pair[1]) != Unavailable {
			t.Fatal("an unregistered refusal was accepted")
		}
	}
}

// B-BR-FIS-104: only the four RTC codes, each at most once.
func TestIncompleteRTCIsRegistered(t *testing.T) {
	w := httptest.NewRecorder()
	WriteError(w, httptest.NewRequest("POST", "/", nil), IncompleteRTC([]string{"nbs", "operation", "cst", "classification"}))
	if w.Code != 422 || strings.Count(w.Body.String(), `"code":"REQUIRED"`) != 4 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, fields := range [][]string{nil, {"120012000"}, {"nbs", "nbs"}, {"unit_id"}, {"nbs", "operation", "cst", "classification", "nbs"}} {
		if IncompleteRTC(fields) != Unavailable {
			t.Fatal("an unregistered refusal was accepted", fields)
		}
	}
}
