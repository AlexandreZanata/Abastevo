package application

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
)

// The paid API keeps answering while anonymous questions hold every public
// search slot.
func TestPublicSearchesCannotHoldThePaidSlots(t *testing.T) {
	public, err := New(snapshot.Files)
	if err != nil {
		t.Fatal(err)
	}
	public.wait = time.Millisecond
	paid := public.WithOwnSlots()
	for range parallelPaths {
		public.slots <- struct{}{}
	}
	if _, err := public.Trip(t.Context(), "3550308", "3304557", false); !errors.Is(err, ErrBusy) {
		t.Fatalf("the public slots were free: %v", err)
	}
	if _, err := paid.Trip(t.Context(), "3550308", "3304557", false); err != nil {
		t.Fatalf("the paid API waited for public searches: %v", err)
	}
	if _, err := public.Trip(t.Context(), "3550308", "3304557", false); err != nil {
		t.Fatalf("an answer already found needs no slot: %v", err)
	}
}
