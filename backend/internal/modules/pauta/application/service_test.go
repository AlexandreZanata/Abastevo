package application

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautabilling/adapters"
)

// Nobody buys while sales are off or the provider is not configured, and the
// refusal comes before any read of the database.
func TestCheckoutStaysClosedWithoutSalesOrProvider(t *testing.T) {
	const id = "20000000-0000-4000-8000-000000000001"
	for name, s := range map[string]*Service{
		"nothing configured":         {},
		"sales without the provider": {Sales: true},
		"provider without sales":     {Billing: &billing.Service{}},
	} {
		if url, err := s.Checkout(t.Context(), id, "", ""); url != "" || !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: %q, %v", name, url, err)
		}
	}
	closed := &Service{}
	if _, err := closed.Portal(t.Context(), id); !errors.Is(err, ErrUnavailable) {
		t.Error("portal:", err)
	}
	if st, _, err := closed.Status(t.Context(), id); err != nil || st.Active {
		t.Error("status:", st, err)
	}
	request := Request{City: "5103403", Revision: "synthetic", Brand: "Radio Sample", Liters: 50}
	if _, err := closed.Edition(t.Context(), id, request); !errors.Is(err, domain.ErrInactive) {
		t.Error("edition:", err)
	}
}
