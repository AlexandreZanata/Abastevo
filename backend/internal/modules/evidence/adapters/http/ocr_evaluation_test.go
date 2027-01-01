package http

import (
	"context"
	"net/http"
	"testing"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
)

const ocrUpload = `{"client_submission_id":"u","content_type":"image/jpeg","size_bytes":10,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","photo_capture_id":"00000000-0000-4000-8000-000000000001","station_id":"00000000-0000-4000-8000-000000000002","captured_at":"2026-12-28T17:45:00Z"`

func TestOCREvaluationOptInIsAnOptionalSignedPhotoRevision(t *testing.T) {
	for _, tc := range []struct {
		name     string
		field    string
		revision int64
		code     int
	}{
		{"omitted", "", 0, 201},
		{"selected", `,"ocr_evaluation_consent_revision":12`, 12, 201},
		{"null", `,"ocr_evaluation_consent_revision":null`, 0, 400},
		{"string", `,"ocr_evaluation_consent_revision":"12"`, 0, 400},
		{"exponent", `,"ocr_evaluation_consent_revision":1e1`, 0, 400},
		{"zero", `,"ocr_evaluation_consent_revision":0`, 0, 400},
		{"oversize", `,"ocr_evaluation_consent_revision":9007199254740992`, 0, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := testHandler()
			reserve := h.Reserve
			h.Reserve = func(ctx context.Context, caller application.Caller, in application.Intent, raw []byte) (application.Result, error) {
				if tc.code != 201 || in.OCREvaluationConsentRevision != tc.revision {
					t.Fatalf("unexpected reservation revision %d", in.OCREvaluationConsentRevision)
				}
				return reserve(ctx, caller, in, raw)
			}
			if w := serve(h, http.MethodPost, "/v1/uploads", ocrUpload+tc.field+"}"); w.Code != tc.code {
				t.Fatalf("status %d, want %d", w.Code, tc.code)
			}
		})
	}
}
