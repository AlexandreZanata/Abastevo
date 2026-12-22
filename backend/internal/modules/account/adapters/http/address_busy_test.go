package http

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// A busy address reads like any other temporary failure: it says nothing
// about the address, and installed apps know the code.
func TestABusyAddressReadsLikeATemporaryFailure(t *testing.T) {
	rec := httptest.NewRecorder()
	fail(rec, httptest.NewRequest(http.MethodPost, "/v1/accounts/recovery", nil), domain.ErrAddressBusy)
	other := httptest.NewRecorder()
	fail(other, httptest.NewRequest(http.MethodPost, "/v1/accounts/recovery", nil), domain.ErrKeyCollision)
	if rec.Code != http.StatusServiceUnavailable || rec.Code != other.Code || rec.Body.String() != other.Body.String() {
		t.Fatalf("busy address = %d %s", rec.Code, rec.Body)
	}
}
