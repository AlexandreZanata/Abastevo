package adapters

import (
	"os"
	"strings"
	"testing"
)

func TestRegionsFailClosedAndRespectBounds(t *testing.T) {
	r, err := ranges(strings.NewReader("192.0.2.1 192.0.2.10 MT\n2001:db8::1 2001:db8::ff SP\n"))
	if err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]string{"::ffff:192.0.2.1": "MT", "192.0.2.10": "MT", "192.0.2.11": "unknown", "127.0.0.1": "unknown", "invalid": "unknown", "2001:db8::ff": "SP", "2001:db8::100": "unknown"} {
		if got := r.Lookup(v); got != want {
			t.Fatalf("got %s want %s", got, want)
		}
	}
	for _, s := range []string{"192.0.2.1 192.0.2.1 ZZ", "192.0.2.1 192.0.2.0 SP", ":: :: MT\n:: :: SP", "invalid", "192.0.2.1 :: MT"} {
		if _, err = ranges(strings.NewReader(s)); err == nil {
			t.Fatal("invalid range accepted")
		}
	}
	if path := os.Getenv("ANPFUEL_TEST_REGIONS"); path != "" {
		real, e := LoadRegions(path)
		if e != nil || len(real) < 27 {
			t.Fatal(e, len(real))
		}
	}
}
