package domain

import (
	"slices"
	"strings"
	"testing"
)

func TestSupplierNormalizesItsContent(t *testing.T) {
	v, err := NewSupplier(Supplier{Kinds: []SupplierKind{SupplierParts, SupplierStation}, Name: "  Posto Norte ", Document: "11.222.333/0001-81", State: "MT", StationID: "x"})
	if err != nil || v.Name != "Posto Norte" || v.DocumentKind != CNPJDocument || v.Document != "11222333000181" || !slices.Equal(v.Kinds, []SupplierKind{SupplierStation, SupplierParts}) {
		t.Fatal("supplier", v, err)
	}
	// AS-10: the alphanumeric CNPJ of the federal registry's own example.
	if kind, document, err := SupplierDocument("12.ABC.345/01DE-35"); err != nil || kind != CNPJDocument || document != "12ABC34501DE35" {
		t.Fatal("alphanumeric CNPJ", kind, err)
	}
	if kind, document, err := SupplierDocument("529.982.247-25"); err != nil || kind != CPFDocument || document != "52998224725" {
		t.Fatal("CPF", kind, err)
	}
}

func TestSupplierRefusesWrongContent(t *testing.T) {
	good := Supplier{Kinds: []SupplierKind{SupplierWorkshop}, Name: "Oficina"}
	for name, edit := range map[string]func(*Supplier){
		"no kind":             func(v *Supplier) { v.Kinds = nil },
		"unknown kind":        func(v *Supplier) { v.Kinds = []SupplierKind{"BANK"} },
		"repeated kind":       func(v *Supplier) { v.Kinds = []SupplierKind{SupplierWorkshop, SupplierWorkshop} },
		"blank name":          func(v *Supplier) { v.Name = " \t" },
		"long name":           func(v *Supplier) { v.Name = strings.Repeat("a", 121) },
		"control in contact":  func(v *Supplier) { v.Contact = "a\nb" },
		"unknown state":       func(v *Supplier) { v.State = "XX" },
		"wrong CNPJ digits":   func(v *Supplier) { v.Document = "11222333000182" },
		"wrong CPF digits":    func(v *Supplier) { v.Document = "52998224726" },
		"repeated CPF digits": func(v *Supplier) { v.Document = "11111111111" },
		"other document kind": func(v *Supplier) { v.Document, v.DocumentKind = "52998224725", CNPJDocument },
		"station of workshop": func(v *Supplier) { v.StationID = "x" },
	} {
		t.Run(name, func(t *testing.T) {
			v := good
			edit(&v)
			if _, err := NewSupplier(v); err != ErrInvalid {
				t.Fatal("accepted", err)
			}
		})
	}
}
