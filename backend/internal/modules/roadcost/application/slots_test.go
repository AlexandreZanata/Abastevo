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
		<-public.slots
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

// Reject an unsupported cargo without using a route slot, even when the
// outbound leg was cached and the reverse search would need to wait.
func TestUnsupportedCargoDoesNotQueueForARoute(t *testing.T) {
	s, err := New(snapshot.Files)
	if err != nil {
		t.Fatal(err)
	}
	s.wait = time.Millisecond
	q := FreightQuestion{From: "3550308", To: "3304557", Axles: 5, Cargo: "GOLD", Combination: true, EmptyReturn: true}
	if _, err := s.Trip(t.Context(), q.From, q.To, false); err != nil {
		t.Fatal(err)
	}
	for range parallelPaths {
		<-s.slots
	}
	if _, err := s.Freight(t.Context(), q); !errors.Is(err, ErrInvalid) {
		t.Errorf("unsupported cargo: %v", err)
	}
	q.Cargo = "GENERAL"
	if _, err := s.Freight(t.Context(), q); !errors.Is(err, ErrBusy) {
		t.Errorf("a valid return needs the reverse road: %v", err)
	}
}
