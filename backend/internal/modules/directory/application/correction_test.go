package application

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestNormalizeCorrectionLocationBounds(t *testing.T) {
	good := json.RawMessage(`{"latitude":-3.119,"longitude":-60.0217}`)
	if _, _, err := NormalizeCorrection(CorrectionFieldLocation, good, ""); err != nil {
		t.Fatalf("valid point: %v", err)
	}
	for _, raw := range []string{
		`{"latitude":0,"longitude":0}`,
		`{"latitude":91,"longitude":-60}`,
		`{"latitude":-3,"longitude":10}`,
		`{"latitude":-3,"longitude":-60,"extra":1}`,
		`{"latitude":"-3","longitude":-60}`,
	} {
		if _, _, err := NormalizeCorrection(CorrectionFieldLocation, json.RawMessage(raw), ""); err == nil {
			t.Fatalf("accepted invalid location %s", raw)
		}
	}
}

func TestNormalizeCorrectionTextAndAddress(t *testing.T) {
	if _, _, err := NormalizeCorrection(CorrectionFieldDisplayName, json.RawMessage(`{"value":"  Posto Alfa  "}`), ""); err != nil {
		t.Fatalf("valid name: %v", err)
	}
	if _, _, err := NormalizeCorrection(CorrectionFieldDisplayName, json.RawMessage(`{"value":"<script>"}`), ""); err == nil {
		t.Fatal("HTML in a text field must fail")
	}
	addr := json.RawMessage(`{"street":"Rua A","number":"100","district":"Centro","postal_code":"69980000","municipality_code":"3550308","state":"SP"}`)
	value, _, err := NormalizeCorrection(CorrectionFieldAddress, addr, "")
	if err != nil || value.PostalCode != "69980000" || value.State != "SP" {
		t.Fatalf("address = %+v, err = %v", value, err)
	}
	if _, _, err := NormalizeCorrection(CorrectionFieldAddress, json.RawMessage(`{"street":"Rua A","postal_code":"123"}`), ""); err == nil {
		t.Fatal("short postal code must fail")
	}
	// COR-04: a code is made of digits and a state exists. A number with a sign is neither.
	for _, member := range []string{
		`"postal_code":"+9980000"`, `"postal_code":"-9980000"`, `"municipality_code":"+550308"`, `"municipality_code":"-550308"`,
		`"state":"ZZ"`, `"state":"BR"`, `"state":"S1"`,
	} {
		raw := json.RawMessage(`{"street":"Rua A",` + member + `}`)
		if got, _, err := NormalizeCorrection(CorrectionFieldAddress, raw, ""); !errors.Is(err, ErrCorrectionInvalid) {
			t.Errorf("accepted %s as %+v", member, got)
		}
	}
}

func TestNormalizeCorrectionRejectsPIIAndUnknownFields(t *testing.T) {
	good := json.RawMessage(`{"value":"Posto Alfa"}`)
	for _, note := range []string{
		"meu email a@b.com",
		"veja https://example.test",
		"CPF 123.456.789-09",
		strings.Repeat("a", MaxCorrectionNote+1),
	} {
		if _, _, err := NormalizeCorrection(CorrectionFieldDisplayName, good, note); err == nil {
			t.Fatalf("accepted PII/oversize note %q", note)
		}
	}
	// Synthetic numbers in the shapes people write (COR-04).
	for _, note := range []string{
		"ligue (11) 98765-4321", "zap 11 98765 4321", "11987654321", "tel. +55 (65) 3544-1234", "65 3544.1234",
		"98765-4321", "987654321", "fone 3544-1234", "(65) 35441234",
		"CNPJ 12.345.678/0001-95", "12345678/0001-95", "12345678000195", "CNPJ 12.ABC.345/01DE-35",
		"CPF 123456789-09", "123 456 789 09", "123.456.789/09", "CPF:12345678909",
	} {
		if _, _, err := NormalizeCorrection(CorrectionFieldDisplayName, good, note); err == nil {
			t.Errorf("accepted personal data in the note %q", note)
		}
	}
	for _, note := range []string{
		"fechado de 2019-2023", "abriu em 12/05/2026 as 14:30", "BR-163 km 745, CEP 78890-000", "diesel S10 a R$ 6,19",
		"troca de bandeira em 2025", "posto 24h, 12 bicos, 4 ilhas", "Avenida Brasil 1234, loja 5678", "ao lado do posto 3544",
	} {
		if _, got, err := NormalizeCorrection(CorrectionFieldDisplayName, good, note); err != nil || got != note {
			t.Errorf("refused an ordinary note %q: %v", note, err)
		}
	}
	if _, _, err := NormalizeCorrection(CorrectionFieldOperatingStatus, json.RawMessage(`{"status":"deleted"}`), ""); err == nil {
		t.Fatal("unknown operating status must fail")
	}
	if _, _, err := NormalizeCorrection("unknown", good, ""); err == nil {
		t.Fatal("unknown field must fail")
	}
}
