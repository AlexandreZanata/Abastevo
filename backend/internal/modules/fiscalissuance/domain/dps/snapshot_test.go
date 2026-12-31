package dps

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/review"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// The ZZ prefixes and addresses are synthetic. Resolve the check digits
// with the shared parser rather than introducing a second CNPJ algorithm.
func syntheticCNPJ(prefix string) string {
	for n := range 100 {
		value := fmt.Sprintf("%s%02d", prefix, n)
		if _, err := kernel.ParseCNPJ(value); err == nil {
			return value
		}
	}
	panic("invalid synthetic prefix")
}

func sample() Snapshot {
	points := 0
	return Snapshot{
		Profile: "DOMESTIC_B2B_SIMPLIFIED",
		Facts: review.Facts{Competence: "2026-11-01", Regime: "SIMPLES_ME_EPP",
			ProviderCity: "5107925", ServiceCity: "5107925", ServiceCode: "010101"},
		IssuedAt: time.Date(2026, 11, 1, 23, 59, 59, 0, time.FixedZone("local", -4*3600)),
		Series:   1, Number: 7, GrossCentavos: 12345,
		ProviderCNPJ: syntheticCNPJ("ZZTEST000001"), IssueCity: "5107925",
		Description: "Teste <serviço> & \"simulação\" 'A'", SimplesBasisPoints: &points,
		Buyer: Buyer{CNPJ: syntheticCNPJ("ZZBUYER00001"), Name: "Teste & Cia",
			City: "5107925", PostalCode: "12345678", Street: "Rua Sintética",
			Number: "S/N", District: "Ficção"},
	}
}

func reject(t *testing.T, s Snapshot) {
	t.Helper()
	if s.Valid() || s.ID() != "" {
		t.Fatal("an unsupported snapshot was accepted or returned a DPS identifier")
	}
}

// B-BR-FIS-NFS-004. The ID binds a supplied series and number to the
// approved emitting establishment. It is not an authority-issued key.
func TestIdentifierAndLimits(t *testing.T) {
	s := sample()
	if !s.Valid() || s.ID() != "DPS51079252ZZTEST0000010100001000000000000007" {
		t.Fatal("invalid local-day candidate or wrong padding")
	}
	s.ProviderCNPJ, s.Buyer.CNPJ = s.Buyer.CNPJ, s.ProviderCNPJ
	s.Series, s.Number = 49999, 999999999999999
	s.GrossCentavos = ledger.MaxValueCentavos
	*s.SimplesBasisPoints = 9999
	s.Description = strings.Repeat("ç", 2000)
	s.Buyer.Name = strings.Repeat("ã", 300)
	s.Buyer.Street = strings.Repeat("á", 255)
	s.Buyer.Number = strings.Repeat("á", 60)
	s.Buyer.District = strings.Repeat("á", 60)
	s.ProviderIM = strings.Repeat("X", 15)
	s.MunicipalCode, s.NBS = "001", "012345678"
	s.RTC = &RTC{Operation: "000001", CST: "000", Classification: "000001"}
	if !s.Valid() || s.ID() != "DPS51079252ZZBUYER000014049999999999999999999" {
		t.Fatal("invalid maximum candidate or identifier")
	}
	s.GrossCentavos = 1
	if !s.Valid() {
		t.Fatal("one cent was rejected")
	}
	reject(t, Snapshot{})
}

func TestOutOfProfile(t *testing.T) {
	for name, mutate := range map[string]func(*Snapshot){
		"missing profile":       func(s *Snapshot) { s.Profile = "" },
		"other profile":         func(s *Snapshot) { s.Profile = "DOMESTIC_B2B" },
		"other regime":          func(s *Snapshot) { s.Facts.Regime = "MEI" },
		"history":               func(s *Snapshot) { s.Facts.Competence = "2026-10-31" },
		"tomorrow locally":      func(s *Snapshot) { s.Facts.Competence = "2026-11-02" },
		"impossible day":        func(s *Snapshot) { s.Facts.Competence = "2026-11-31" },
		"missing time":          func(s *Snapshot) { s.IssuedAt = time.Time{} },
		"wrong offset":          func(s *Snapshot) { s.IssuedAt = s.IssuedAt.UTC() },
		"fraction":              func(s *Snapshot) { s.IssuedAt = s.IssuedAt.Add(time.Nanosecond) },
		"year 2100":             func(s *Snapshot) { s.IssuedAt = s.IssuedAt.AddDate(74, 0, 0) },
		"wrong emitter city":    func(s *Snapshot) { s.IssueCity = "0000000" },
		"wrong provider city":   func(s *Snapshot) { s.Facts.ProviderCity = "5107924" },
		"wrong service city":    func(s *Snapshot) { s.Facts.ServiceCity = "5107924" },
		"buyer city":            func(s *Snapshot) { s.Buyer.City = "5107924" },
		"service code":          func(s *Snapshot) { s.Facts.ServiceCode = "000000" },
		"non-taxable group 99":  func(s *Snapshot) { s.Facts.ServiceCode = "990301" },
		"municipal zero":        func(s *Snapshot) { s.MunicipalCode = "000" },
		"municipal width":       func(s *Snapshot) { s.MunicipalCode = "1234" },
		"municipal malformed":   func(s *Snapshot) { s.MunicipalCode = "01x" },
		"NBS zero":              func(s *Snapshot) { s.NBS = "000000000" },
		"NBS width":             func(s *Snapshot) { s.NBS = "12345678" },
		"series zero":           func(s *Snapshot) { s.Series = 0 },
		"wrong series":          func(s *Snapshot) { s.Series = 50000 },
		"missing number":        func(s *Snapshot) { s.Number = 0 },
		"large number":          func(s *Snapshot) { s.Number = 1000000000000000 },
		"gross zero":            func(s *Snapshot) { s.GrossCentavos = 0 },
		"negative gross":        func(s *Snapshot) { s.GrossCentavos = -1 },
		"gross overflow":        func(s *Snapshot) { s.GrossCentavos = ledger.MaxValueCentavos + 1 },
		"absent points":         func(s *Snapshot) { s.SimplesBasisPoints = nil },
		"negative points":       func(s *Snapshot) { *s.SimplesBasisPoints = -1 },
		"points overflow":       func(s *Snapshot) { *s.SimplesBasisPoints = 10000 },
		"issuer lowercase":      func(s *Snapshot) { s.ProviderCNPJ = strings.ToLower(s.ProviderCNPJ) },
		"issuer check digits":   func(s *Snapshot) { s.ProviderCNPJ = "ZZTEST00000100" },
		"issuer empty digits":   func(s *Snapshot) { s.ProviderCNPJ = "00000000000000" },
		"same taxpayer":         func(s *Snapshot) { s.Buyer.CNPJ = s.ProviderCNPJ },
		"buyer check digits":    func(s *Snapshot) { s.Buyer.CNPJ = "ZZBUYER0000141" },
		"buyer formatted":       func(s *Snapshot) { s.Buyer.CNPJ = " " + s.Buyer.CNPJ },
		"buyer missing":         func(s *Snapshot) { s.Buyer = Buyer{} },
		"IM size":               func(s *Snapshot) { s.ProviderIM = strings.Repeat("a", 16) },
		"IM hidden":             func(s *Snapshot) { s.ProviderIM = "ab\u200c" },
		"postal code":           func(s *Snapshot) { s.Buyer.PostalCode = "12345-678" },
		"postal zero":           func(s *Snapshot) { s.Buyer.PostalCode = "00000000" },
		"name":                  func(s *Snapshot) { s.Buyer.Name = "" },
		"name size":             func(s *Snapshot) { s.Buyer.Name = strings.Repeat("ã", 301) },
		"street":                func(s *Snapshot) { s.Buyer.Street = "" },
		"street size":           func(s *Snapshot) { s.Buyer.Street = strings.Repeat("a", 256) },
		"address type TSString": func(s *Snapshot) { s.Buyer.Street = "Via Ω" },
		"number":                func(s *Snapshot) { s.Buyer.Number = " " },
		"number size":           func(s *Snapshot) { s.Buyer.Number = strings.Repeat("a", 61) },
		"district":              func(s *Snapshot) { s.Buyer.District = " \t" },
		"district size":         func(s *Snapshot) { s.Buyer.District = strings.Repeat("a", 61) },
	} {
		t.Run(name, func(t *testing.T) { s := sample(); mutate(&s); reject(t, s) })
	}
}

func TestOneLineXMLText(t *testing.T) {
	for _, bad := range []string{
		"", " x", "x ", "x\xa0y", "x\u00a0y", "x\ny", "x\ry", "x\ty", "a\x00", "a\u007f",
		"x\u2028y", "x\u202ey", "x\u200by", "x\u00ady", "x\ufeffy", "x\ufe0fy", "a\uffff",
		"a\ufffd", "x\u034fy", "x\u2800y", strings.Repeat("ç", 2001),
	} {
		s := sample()
		s.Description = bad
		reject(t, s)
		s = sample()
		s.Buyer.Name = bad
		reject(t, s)
	}
}

func TestSharedReadOnlyInputs(t *testing.T) {
	s := sample()
	s.NBS = "123456789"
	s.RTC = &RTC{Operation: "010101", CST: "000", Classification: "000001"}
	for number := range 8 {
		t.Run(fmt.Sprint(number), func(t *testing.T) {
			t.Parallel()
			local := s
			local.Number = int64(number + 1)
			if local.ID() != fmt.Sprintf("DPS51079252ZZTEST0000010100001%015d", local.Number) {
				t.Fatal("inconsistent identity for a shared read-only profile")
			}
		})
	}
}

func TestClassificationAtCompetence(t *testing.T) {
	s := sample()
	s.IssuedAt = s.IssuedAt.AddDate(1, 0, 0)
	if !s.Valid() {
		t.Fatal("retroactive 2026 competence used the issuance year")
	}
	// B-BR-FIS-104. Joint Act 27/2026 starts the duty of pure Simples on 1 March.
	for _, day := range []string{"2026-12-31", "2027-01-01", "2027-02-28"} {
		s.Facts.Competence = day
		if !s.Valid() {
			t.Fatal("optional group refused", day)
		}
		// All four codes or none: the service code alone is not an answer.
		alone := s
		alone.NBS = "123456789"
		reject(t, alone)
		alone.RTC = &RTC{Operation: "010101", CST: "000", Classification: "000001"}
		if !alone.Valid() {
			t.Fatal("complete group refused", day)
		}
	}
	s.Facts.Competence = "2027-03-01"
	reject(t, s)
	s.RTC = &RTC{Operation: "010101", CST: "000", Classification: "000001"}
	reject(t, s)
	s.NBS = "123456789"
	if !s.Valid() {
		t.Fatal("complete classification rejected")
	}
	for _, rtc := range []RTC{
		{}, {Operation: "000000", CST: "000", Classification: "000001"},
		{Operation: "10101", CST: "000", Classification: "000001"},
		{Operation: "010101", CST: "000", Classification: "000000"},
		{Operation: "010101", CST: "001", Classification: "000001"},
		{Operation: "010101", CST: "00x", Classification: "00x001"},
		{Operation: "010101", CST: "000", Classification: "00001"},
	} {
		s.RTC = &rtc
		reject(t, s)
	}
	s = sample()
	s.RTC = &RTC{Operation: "010101", CST: "000", Classification: "000001"}
	reject(t, s)
}

// B-BR-FIS-104. The refusal says which codes are missing, in the order of the
// request, and an absent group is complete only before the duty.
func TestMissingRTCNamesEachCode(t *testing.T) {
	for _, c := range []struct {
		day   string
		codes [4]string
		want  string
	}{
		{"2027-02-28", [4]string{}, ""},
		{"2027-03-01", [4]string{}, "nbs operation cst classification"},
		{"2027-02-28", [4]string{"1", "1", "1", "1"}, ""},
		{"2027-03-01", [4]string{"1", "1", "1", "1"}, ""},
		{"2026-11-01", [4]string{0: "1"}, "operation cst classification"},
		{"2027-02-28", [4]string{1: "1"}, "nbs cst classification"},
		{"2027-03-01", [4]string{2: "1", 3: "1"}, "nbs operation"},
	} {
		got := MissingRTC(c.day, c.codes[0], c.codes[1], c.codes[2], c.codes[3])
		if strings.Join(got, " ") != c.want {
			t.Error(c.day, c.codes, got)
		}
	}
}

func TestNoPrivateFormatting(t *testing.T) {
	s := sample()
	s.RTC = &RTC{Operation: "010101", CST: "000", Classification: "000001"}
	for _, value := range []any{s, &s, s.Buyer, &s.Buyer, s.RTC, *s.RTC} {
		for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
			if rendered := fmt.Sprintf(format, value); rendered != "DPS(redacted)" {
				t.Fatal("unsafe formatting")
			}
		}
		rendered, err := json.Marshal(value)
		if err != nil || string(rendered) != "\"DPS(redacted)\"" {
			t.Fatal("unsafe JSON")
		}
		var logs bytes.Buffer
		slog.New(slog.NewJSONHandler(&logs, nil)).Info("test", "private", value)
		if !strings.Contains(logs.String(), "\"private\":\"DPS(redacted)\"") {
			t.Fatal("unsafe log")
		}
	}
}
