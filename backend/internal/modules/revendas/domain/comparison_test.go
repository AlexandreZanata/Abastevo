package domain

import (
	"strings"
	"testing"
)

func TestPublicProposalRequiresConsentAndBoundedInputs(t *testing.T) {
	valid := Draft{Brand: "Já Veículos & Cia.", Consent: true, Comparison: Comparison{KM: 30000, Years: 10, A: Vehicle{"Elétrico 1+", "eletrico", 9999, 30000}, B: Vehicle{"A/B: Sport", "gasolina", 1, 1}}}
	if !valid.Valid() {
		t.Fatal("valid bounds refused")
	}
	for _, bad := range []func(*Draft){
		func(v *Draft) { v.Consent = false }, func(v *Draft) { v.Brand = "A" }, func(v *Draft) { v.Brand = "  Teste" }, func(v *Draft) { v.Brand = "---" },
		func(v *Draft) { v.Brand = strings.Repeat("ê", 51) }, func(v *Draft) { v.Brand = "Meu  nome" }, func(v *Draft) { v.Comparison.KM = 30001 },
		func(v *Draft) { v.Comparison.A.Name = "a@example.invalid" }, func(v *Draft) { v.Comparison.B.Name = "<iframe>" }, func(v *Draft) { v.Comparison.Years = 0 },
		func(v *Draft) { v.Comparison.A.Fuel = "gás" }, func(v *Draft) { v.Comparison.B.Efficiency = 0 }, func(v *Draft) { v.Comparison.A.Price = 10000 },
	} {
		v := valid
		bad(&v)
		if v.Valid() {
			t.Fatal("invalid publication accepted")
		}
	}
}
