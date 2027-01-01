package party

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func sample() Party {
	return Party{Role: Customer, Name: "Ana Fictícia", Document: "52998224725", Indicator: NotContributor, Street: "Rua Sintética", StreetNumber: "1",
		District: "Centro", PostalCode: "78890000", City: "5107925"}
}

func TestPartyShape(t *testing.T) {
	if !sample().Valid() || !(Party{Role: Supplier, Name: "Só o nome", Indicator: Exempt}).Valid() {
		t.Fatal("valid party refused")
	}
	for name, edit := range map[string]func(*Party){
		"alphanumeric CNPJ": func(p *Party) { p.Document = "ZZBUYER0000140" },
		"contributor":       func(p *Party) { p.Indicator, p.StateRegistration = Contributor, "01" },
		"holds a number":    func(p *Party) { p.StateRegistration = "12345678901234" },
		"city alone":        func(p *Party) { *p = Party{Role: Both, Name: "Empresa", Indicator: "9", City: "5107925"} },
		"complement":        func(p *Party) { p.Complement = "A" },
		"longest name":      func(p *Party) { p.Name = strings.Repeat("Ç", 160) },
		"linked supplier":   func(p *Party) { p.Role, p.SupplierID = Both, "id" },
	} {
		p := sample()
		if edit(&p); !p.Valid() {
			t.Error("refused", name)
		}
	}
	for name, edit := range map[string]func(*Party){
		"no role":                    func(p *Party) { p.Role = "" },
		"lower role":                 func(p *Party) { p.Role = "customer" },
		"no name":                    func(p *Party) { p.Name = "" },
		"one letter":                 func(p *Party) { p.Name = "A" },
		"outer space":                func(p *Party) { p.Name = " Ana" },
		"control":                    func(p *Party) { p.Name = "Ana\nMaria" },
		"soft hyphen":                func(p *Party) { p.Name = "Ana\u00adMaria" },
		"outside Latin-1":            func(p *Party) { p.Name = "東京" },
		"long name":                  func(p *Party) { p.Name = strings.Repeat("a", 161) },
		"wrong CPF":                  func(p *Party) { p.Document = "52998224724" },
		"equal digits":               func(p *Party) { p.Document = "11111111111" },
		"formatted CPF":              func(p *Party) { p.Document = "529.982.247-25" },
		"lower CNPJ":                 func(p *Party) { p.Document = "zzbuyer0000140" },
		"zero CNPJ":                  func(p *Party) { p.Document = "00000000000000" },
		"no indicator":               func(p *Party) { p.Indicator = "" },
		"indicator 3":                func(p *Party) { p.Indicator = "3" },
		"contributor without number": func(p *Party) { p.Indicator = Contributor },
		"exempt with number":         func(p *Party) { p.Indicator, p.StateRegistration = Exempt, "123" },
		"short registration":         func(p *Party) { p.StateRegistration = "1" },
		"long registration":          func(p *Party) { p.StateRegistration = strings.Repeat("1", 15) },
		"lettered registration":      func(p *Party) { p.StateRegistration = "ISENTO" },
		"street without city":        func(p *Party) { p.City = "" },
		"street without number":      func(p *Party) { p.StreetNumber = "" },
		"street without district":    func(p *Party) { p.District = "" },
		"zero postal code":           func(p *Party) { p.PostalCode = "00000000" },
		"number without street":      func(p *Party) { p.Street = "" },
		"unknown state":              func(p *Party) { p.City = "5407925" },
		"short city":                 func(p *Party) { p.City = "510792" },
		"customer linked":            func(p *Party) { p.SupplierID = "id" },
	} {
		p := sample()
		if edit(&p); p.Valid() {
			t.Error("accepted", name)
		}
	}
}

// B-BR-FIS-235. No diagnostic prints the person and a list hides the CPF.
func TestPartyStaysPrivate(t *testing.T) {
	p := sample()
	for _, text := range []string{fmt.Sprint(p), fmt.Sprintf("%+v %#v %s", p, p, p), fmt.Sprint(&p), p.LogValue().String(), slog.AnyValue(p).Resolve().String()} {
		if strings.Contains(text, "Ana") || strings.Contains(text, "529") {
			t.Fatal("printed a person")
		}
	}
	if got := Mask(p.Document); got != "***.***.***-25" {
		t.Fatal(got)
	}
	if Mask("ZZBUYER0000140") != "ZZBUYER0000140" || Mask("") != "" {
		t.Fatal("company document changed")
	}
}
