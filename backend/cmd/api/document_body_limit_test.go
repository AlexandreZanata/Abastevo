package main

import (
	"net/http/httptest"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// The private document ingress alone may carry one exact 5 MiB JPEG plus the
// single byte that proves an oversized body; every other route keeps its cap.
func TestDocumentIngressBodyLimitIsExactAndNarrow(t *testing.T) {
	cfg := config.Config{Env: config.EnvProduction, MaxBodyBytes: 1 << 20}
	const path = "/v1/orgs/7b0e2a54-0000-4000-8000-000000020531/documents/7b0e2a54-0000-4000-8000-000000020532/content/upload"
	if got := requestBodyLimit(cfg)(httptest.NewRequest("POST", path, nil)); got != 5<<20+1 {
		t.Fatalf("document ingress cap = %d, want 5 MiB + 1", got)
	}
	for _, tc := range []struct{ method, path string }{
		{"PUT", path},
		{"POST", "/v1/orgs/7b0e2a54-0000-4000-8000-000000020531/documents/7b0e2a54-0000-4000-8000-000000020532/content/read"},
		{"POST", "/v1/orgs/7b0e2a54-0000-4000-8000-000000020531/documents/uploads/create"},
		{"POST", "/v1/orgs/7b0e2a54-0000-4000-8000-000000020531/fleet/assets/7b0e2a54-0000-4000-8000-000000020532/content/upload"},
		{"POST", "/v1/orgs/7b0e2a54-0000-4000-8000-000000020531/documents/7b0e2a54-0000-4000-8000-000000020532/content/upload/extra"},
		{"POST", "/v1/other/7b0e2a54-0000-4000-8000-000000020531/documents/7b0e2a54-0000-4000-8000-000000020532/content/upload"},
	} {
		if got := requestBodyLimit(cfg)(httptest.NewRequest(tc.method, tc.path, nil)); got != 1<<20 {
			t.Fatal("document ingress cap widened another route", tc)
		}
	}
}

// The larger request exists only for the document of a station request, and
// only while the switch is on (B-BR-BO-37).
func TestStationDocumentBodyLimitFollowsTheSwitch(t *testing.T) {
	path := "/v1/profile/claims/11111111-1111-4111-8111-111111111111/proof"
	limit := func(on bool, method, path string) int64 {
		return requestBodyLimit(config.Config{MaxBodyBytes: 1 << 20, StationClaimsEnabled: on})(httptest.NewRequest(method, path, nil))
	}
	if got := limit(true, "POST", path); got != maxProfileBody+1 {
		t.Fatalf("limit %d", got)
	}
	for _, got := range []int64{limit(false, "POST", path), limit(true, "PUT", path), limit(true, "POST", path+"/x"), limit(true, "POST", "/v1/profile/claims/mine")} {
		if got != 1<<20 {
			t.Fatalf("widened to %d", got)
		}
	}
}
