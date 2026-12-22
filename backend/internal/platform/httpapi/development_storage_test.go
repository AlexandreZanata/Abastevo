package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDevelopmentStorageProxyRefusesAnonymousWrongBucketConsoleAndMethods(t *testing.T) {
	for _, tc := range []struct{ method, path, bucket string }{
		{"GET", "/abastevo-dev-photos/private", "abastevo-dev-photos"},
		{"POST", "/abastevo-dev-photos/private?X-Amz-Signature=fake", "abastevo-dev-photos"},
		{"GET", "/other/private?X-Amz-Signature=fake", "abastevo-dev-photos"},
		{"GET", "/abastevo-dev-photos/?X-Amz-Signature=fake", "other"},
		{"GET", "/console/?X-Amz-Signature=fake", "abastevo-dev-photos"},
	} {
		w := httptest.NewRecorder()
		// Even an accepted signature opens no other bucket, route or method;
		// without a verifier nothing passes.
		verify := func(*http.Request) error { return nil }
		if tc.path == "/abastevo-dev-photos/private" {
			verify = nil
		}
		DevelopmentStorageProxy(tc.bucket, verify).ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s=%d", tc.path, w.Code)
		}
	}
}
