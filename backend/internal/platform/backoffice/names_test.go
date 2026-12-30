package backoffice

import "testing"

func TestRepeatsName_BO47(t *testing.T) {
	for _, tc := range []struct {
		reason, name string
		want         bool
	}{
		{"offensive: synthetic  RUDE name", "Synthetic Rude Name", true},
		{"o nome é synthetic-rude.name, ofensivo", "Synthetic Rude Name", true},
		{"synthetic offensive name", "Synthetic Rude Name", false},
		{"rude name of a synthetic person", "Synthetic Rude Name", false},
		{"nome ofensivo: jose\u0301", "José", true},
		{"nome ofensivo: D’Ávila", "D'Ávila", true},
		{"trocou bananas por ofensas", "Ana", false},
		{"Ana", "Ana Maria", false},
	} {
		if got := repeatsName(tc.reason, tc.name); got != tc.want {
			t.Errorf("%q with the name %q: %v", tc.reason, tc.name, got)
		}
	}
}
