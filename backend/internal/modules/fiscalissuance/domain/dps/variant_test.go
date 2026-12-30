package dps

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

const syntheticCPF = "52998224725"

func variant() Variant {
	v := Variant{Service: sample()}
	v.Service.Profile = DomesticSimplesV1
	return v
}

func person() Variant {
	v := variant()
	v.Service.Buyer.CNPJ, v.BuyerCPF = "", syntheticCPF
	return v
}

// B-BR-FIS-264 to 268.
func TestVariantCases(t *testing.T) {
	for _, tc := range []struct {
		name string
		base func() Variant
		edit func(*Variant)
		want bool
	}{
		{"nothing changes", variant, func(*Variant) {}, false},
		{"person", person, func(*Variant) {}, true},
		{"person and company", person, func(v *Variant) { v.Service.Buyer.CNPJ = sample().Buyer.CNPJ }, false},
		{"wrong digit", person, func(v *Variant) { v.BuyerCPF = "52998224724" }, false},
		{"punctuated", person, func(v *Variant) { v.BuyerCPF = "529.982.247-25" }, false},
		{"equal digits", person, func(v *Variant) { v.BuyerCPF = "11111111111" }, false},
		{"no buyer", variant, func(v *Variant) { v.Service.Buyer.CNPJ, v.DiscountCentavos = "", 1 }, false},
		{"provider buys", variant, func(v *Variant) { v.Service.Buyer.CNPJ, v.DiscountCentavos = v.Service.ProviderCNPJ, 1 }, false},
		{"other city", variant, func(v *Variant) { v.Service.Buyer.City = "3550308" }, true},
		{"person in other city", person, func(v *Variant) { v.Service.Buyer.City = "3550308" }, true},
		{"empty city", variant, func(v *Variant) { v.Service.Buyer.City = "" }, false},
		{"zero city", variant, func(v *Variant) { v.Service.Buyer.City = "0000000" }, false},
		{"service elsewhere", person, func(v *Variant) { v.Service.Facts.ServiceCity = "3550308" }, false},
		{"buyer decides the place", variant, func(v *Variant) { v.Service.Buyer.City, v.Service.Facts.ServiceCode = "3550308", "170501" }, false},
		{"same code in the city", person, func(v *Variant) { v.Service.Facts.ServiceCode = "170501" }, true},
		{"smallest rate", variant, func(v *Variant) { v.WithheldBasisPoints = 1 }, true},
		{"withheld cap", variant, func(v *Variant) { v.WithheldBasisPoints = 500 }, true},
		{"above cap", variant, func(v *Variant) { v.WithheldBasisPoints = 501 }, false},
		{"negative rate", variant, func(v *Variant) { v.WithheldBasisPoints = -1 }, false},
		{"person withholds", person, func(v *Variant) { v.WithheldBasisPoints = 200 }, false},
		{"withheld away", variant, func(v *Variant) { v.Service.Buyer.City, v.WithheldBasisPoints = "3550308", 200 }, false},
		{"one centavo off", variant, func(v *Variant) { v.DiscountCentavos = 1 }, true},
		{"one centavo left", variant, func(v *Variant) { v.DiscountCentavos = 12344 }, true},
		{"free service", variant, func(v *Variant) { v.DiscountCentavos = 12345 }, false},
		{"surcharge", variant, func(v *Variant) { v.DiscountCentavos = -1 }, false},
		{"all that combine", variant, func(v *Variant) { v.DiscountCentavos, v.WithheldBasisPoints = 345, 201 }, true},
		{"ordinary profile", person, func(v *Variant) { v.Service.Profile = DomesticB2BSimplified }, false},
		{"old competence", person, func(v *Variant) { v.Service.Facts.Competence = "2026-10-31" }, false},
		{"RTC still required", person, func(v *Variant) {
			v.Service.Facts.Competence, v.Service.IssuedAt = "2027-03-01", v.Service.IssuedAt.AddDate(1, 0, 0)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.base()
			tc.edit(&v)
			if v.Valid() != tc.want || (v.ID() != "") != tc.want {
				t.Fatal("unexpected decision")
			}
		})
	}
}

// B-BR-FIS-264. The type that is signed and kept never accepts the new
// profile, a person, another city or an empty corporate buyer.
func TestVariantIsNotASnapshot(t *testing.T) {
	v := person()
	reject(t, v.Service)
	v.Service.Profile = DomesticB2BSimplified
	reject(t, v.Service)
	s := sample()
	s.Buyer.City = "3550308"
	reject(t, s)
	v = variant()
	v.DiscountCentavos = 345
	if v.BaseCentavos() != 12000 || v.ID() != sample().ID() {
		t.Fatal("base or identifier")
	}
}

func TestVariantIsPrivate(t *testing.T) {
	v := person()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{string(raw), fmt.Sprintf("%v %+v %#v %s", v, v, v, v), slog.AnyValue(v).Resolve().String()} {
		if strings.Contains(out, syntheticCPF) || strings.Contains(out, v.Service.ProviderCNPJ) {
			t.Fatal("private buyer printed")
		}
	}
}
