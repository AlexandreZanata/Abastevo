package domain

import "testing"

// The fan-out asks the zone of every rule it reads; loading it each time read
// the zone database from disk.
func TestLocationLoadsAZoneOnce(t *testing.T) {
	first, err := Location("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Location("America/Sao_Paulo"); err != nil || again != first {
		t.Fatalf("zone loaded again: %v", err)
	}
	if _, err := Location("Nowhere/Nothing"); err == nil {
		t.Fatal("unknown zone accepted")
	}
}
