package http

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func decodeDays(t *testing.T, rec *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	var body struct {
		Days []map[string]any `json:"days"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Days
}
