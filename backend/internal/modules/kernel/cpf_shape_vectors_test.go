package kernel

import (
	"os"
	"strings"
	"testing"
)

// The examples of B-BR-017 that every copy of the rule reads.
func TestSharedCPFShapeExamples(t *testing.T) {
	raw, err := os.ReadFile("../../../../contracts/testdata/privacy/cpf-shape-v1.psv")
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")[1:]
	if len(rows) < 25 {
		t.Fatalf("%d examples", len(rows))
	}
	for _, row := range rows {
		cells := strings.Split(row, "|")
		if len(cells) != 3 {
			t.Fatalf("example %q", row)
		}
		text, without, why := cells[0], cells[1], cells[2]
		if got := HasCPFShapedToken(text); got != (text != without) {
			t.Errorf("%s: HasCPFShapedToken(%q) = %v", why, text, got)
		}
		if got := PublicStationLegalName(text); got != without {
			t.Errorf("%s: PublicStationLegalName(%q) = %q, want %q", why, text, got, without)
		}
		want := strings.Join(strings.Fields(without), " ")
		if want == "" {
			want = "Posto 11222333000181"
		}
		if got := PublicStationName(text, "11222333000181"); got != want {
			t.Errorf("%s: PublicStationName(%q) = %q, want %q", why, text, got, want)
		}
	}
}
