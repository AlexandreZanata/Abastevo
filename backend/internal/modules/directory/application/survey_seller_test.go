package application

import "testing"

func TestSurveySellerNameHasNoCPF(t *testing.T) {
	const cnpj = "91000000000066"
	for name, tc := range map[string]struct{ legal, trade, want string }{
		"trade name first":         {"GAS UM LTDA", "GAS DO CENTRO", "GAS DO CENTRO"},
		"legal name":               {"GAS UM LTDA", "", "GAS UM LTDA"},
		"placeholder":              {"GAS UM LTDA", ".", "GAS UM LTDA"},
		"number as the trade name": {"GAS UM LTDA", "999", "GAS UM LTDA"},
		"plain CPF":                {"PESSOA INVENTADA 12345678909", "", "PESSOA INVENTADA"},
		"formatted CPF":            {"PESSOA 123.456.789-09 GAS", "", "PESSOA GAS"},
		"last separator only":      {"PESSOA INVENTADA 123456789-09", "", "PESSOA INVENTADA"},
		"a digit lost":             {"PESSOA INVENTADA 1234567890", "", "PESSOA INVENTADA"},
		"twice":                    {"PESSOA 123456789-09 123456789-09", "", "PESSOA"},
		"CPF as the trade name":    {"GAS UM LTDA", "123456789-09", "GAS UM LTDA"},
		"CPF in the trade name":    {"GAS UM LTDA", "GAS 12345678909", "GAS"},
		"only a CPF":               {"12345678909", "123456789-09", ""},
		"nothing":                  {"", " ", ""},
		"CNPJ as the trade name":   {"GAS UM LTDA", cnpj, "GAS UM LTDA"},
		"numbers that are no CPF":  {"GAS KM 12345 CNPJ 91000000000066 FONE 99999-9999", "", "GAS KM 12345 CNPJ 91000000000066 FONE 99999-9999"},
	} {
		if got := (SurveySeller{CNPJ: cnpj, LegalName: tc.legal, TradeName: tc.trade}).Name(); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
