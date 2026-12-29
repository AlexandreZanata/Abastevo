package goods

import (
	"testing"
	"time"
)

var mt = time.FixedZone("MT", -4*3600)

// B-BR-FIS-100. The first and last second of each period, in local time.
func TestScenarioPeriods(t *testing.T) {
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{time.Date(2025, 12, 31, 23, 59, 59, 0, mt), ""},
		{time.Date(2026, 1, 1, 0, 0, 0, 0, mt), Scenario},
		{time.Date(2026, 12, 31, 23, 59, 59, 0, mt), Scenario},
		{time.Date(2027, 1, 1, 0, 0, 0, 0, mt), ScenarioPreRTC},
		{time.Date(2027, 2, 28, 23, 59, 59, 0, mt), ScenarioPreRTC},
		{time.Date(2027, 3, 1, 0, 0, 0, 0, mt), ""},
		{time.Date(2028, 1, 15, 12, 0, 0, 0, mt), ""},
	} {
		if got := ScenarioAt(tc.at); got != tc.want {
			t.Fatal(tc.at, got)
		}
		for _, id := range []string{Scenario, ScenarioPreRTC, "SIMPLES_RESALE_CASH_2027", ""} {
			s := known()
			s.IssuedAt, s.Scenario = tc.at, id
			if s.Valid() != (id != "" && id == tc.want) {
				t.Fatal("scenario applied outside its own period", tc.at, id)
			}
		}
	}
	// Periods are contiguous, ordered and never overlap.
	for i, v := range scenarios {
		if v.id == "" || v.from > v.until {
			t.Fatal("bad period", v.id)
		}
		if i > 0 {
			last, err := time.Parse(time.DateOnly, scenarios[i-1].until)
			if err != nil || last.AddDate(0, 0, 1).Format(time.DateOnly) != v.from {
				t.Fatal("gap or overlap", v.id)
			}
		}
	}
	s := known()
	s.IssuedAt, s.Scenario = time.Date(2027, 1, 1, 0, 0, 0, 0, mt), ScenarioPreRTC
	if key := s.AccessKey(); len(key) != 44 || key[2:6] != "2701" {
		t.Fatal("local month of the key", key)
	}
}

// B-BR-FIS-101. MT requires CPF or CNPJ from BRL 1,000.00.
func TestConsumerIdentification(t *testing.T) {
	base := known()
	base.Model, base.BuyerCNPJ, base.BuyerAddress = "65", "", Address{}
	for _, tc := range []struct {
		name, cpf, cnpj string
		amount          int64
		valid, required bool
	}{
		{"anonymous below", "", "", 99_999, true, false},
		{"anonymous at the limit", "", "", 100_000, false, true},
		{"anonymous above", "", "", 999_999, false, true},
		{"cpf below", "52998224725", "", 1, true, false},
		{"cpf at the limit", "52998224725", "", 100_000, true, false},
		{"cpf last value", "52998224725", "", 999_999, true, false},
		{"cpf with national address duty", "52998224725", "", 1_000_000, false, false},
		{"cnpj at the limit", "", "ZZBUYER0000140", 100_000, true, false},
		{"both documents", "52998224725", "ZZBUYER0000140", 100_000, false, false},
		{"first cpf digit", "52998224735", "", 1, false, false},
		{"second cpf digit", "52998224724", "", 1, false, false},
		{"repeated cpf", "11111111111", "", 1, false, false},
		{"zero cpf", "00000000000", "", 1, false, false},
		{"short cpf", "5299822472", "", 1, false, false},
		{"letter in cpf", "5299822472A", "", 1, false, false},
		{"full width cpf", "５２９９８２２４７２５", "", 1, false, false},
		{"bad cnpj digit", "", "ZZBUYER0000141", 1, false, false},
		{"issuer as consumer", "", "ZZTEST00000101", 1, false, false},
	} {
		s := base
		s.BuyerCPF, s.BuyerCNPJ, s.AmountCentavos = tc.cpf, tc.cnpj, tc.amount
		if s.Valid() != tc.valid || s.ConsumerRequired() != tc.required {
			t.Fatal(tc.name)
		}
	}
	s := base
	s.BuyerCPF, s.AmountCentavos, s.BuyerAddress = "52998224725", 100, known().BuyerAddress
	if s.Valid() {
		t.Fatal("address outside the consumer scenario")
	}
	s = known()
	if s.ConsumerRequired() {
		t.Fatal("model 55 has its own buyer rule")
	}
	s.BuyerCPF = "52998224725"
	if s.Valid() {
		t.Fatal("model 55 accepted a CPF")
	}
	// A leading zero check digit: both digits come from the "rest below two" branch.
	if !cpf("00000000191") || cpf("00000000190") {
		t.Fatal("check digit with leading zeros")
	}
}
