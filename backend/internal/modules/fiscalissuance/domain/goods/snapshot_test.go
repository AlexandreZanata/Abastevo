package goods

import (
	"encoding/json"
	"fmt"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	"math/big"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func known() Snapshot {
	addr := Address{PostalCode: "78890000", Street: "Rua sintética", Number: "1", District: "Centro"}
	return Snapshot{Scenario: Scenario, Model: "55", Series: 1, Number: 7, NumericCode: "48261537",
		IssuedAt:   time.Date(2026, 12, 31, 23, 59, 59, 0, time.FixedZone("MT", -4*3600)),
		IssuerName: "Emissor de teste", IssuerCNPJ: "ZZTEST00000101", IssuerIE: "000000001", IssuerAddress: addr, BuyerCNPJ: "ZZBUYER0000140", BuyerAddress: addr,
		SKU: "MESA-01", Unit: "UN", QuantityMilli: 3000, AmountCentavos: 1000,
		Profile: product.Profile{Description: "Móvel & mesa", Origin: "0", GTIN: "SEM GTIN", NCM: "94033000"}}
}

func TestGoodsKeyAndPrice(t *testing.T) {
	s := known()
	if !s.Valid() || s.UnitPrice() != "3.3333333333" || s.AccessKey() != "512612ZZTEST00000101550010000000071482615377" {
		t.Fatal("55 or local month, check digit or division")
	}
	s.Model = "65"
	if s.Valid() {
		t.Fatal("65 with the address of a company buyer")
	}
	s.BuyerCNPJ, s.BuyerAddress = "", Address{}
	if !s.Valid() || s.AccessKey() != "512612ZZTEST00000101650010000000071482615370" {
		t.Fatal("65 or digit")
	}
	s.AmountCentavos = 99_999
	if !s.Valid() {
		t.Fatal("below boundary")
	}
	s.AmountCentavos++
	if s.Valid() {
		t.Fatal("anonymous high value")
	}
	s = known()
	s.QuantityMilli, s.AmountCentavos = 1, 9999999999
	if s.UnitPrice() != "99999999990.0000000000" || !s.Valid() {
		t.Fatal("last unit value")
	}
	s.AmountCentavos++
	if s.Valid() || s.UnitPrice() != "" {
		t.Fatal("unit overflow")
	}
	s.QuantityMilli, s.AmountCentavos = 4096, 1
	if s.UnitPrice() != "0.0024414063" {
		t.Fatal("decimal tie")
	}
}

func TestGoodsReplayGuards(t *testing.T) {
	for _, edit := range []func(*Snapshot){
		func(s *Snapshot) { s.IssuerName = " invalid" }, func(s *Snapshot) { s.IssuerCNPJ = "ZZTEST00000100" }, func(s *Snapshot) { s.BuyerCNPJ = s.IssuerCNPJ },
		func(s *Snapshot) { s.BuyerCNPJ = "" }, func(s *Snapshot) { s.BuyerAddress.District = "a" }, func(s *Snapshot) { s.IssuerAddress.PostalCode = "00000000" },
		func(s *Snapshot) { s.BuyerAddress.Number = "a\nb" }, func(s *Snapshot) { s.IssuerAddress.Street = "🔒" }, func(s *Snapshot) { s.IssuerIE = "000000000" },
		func(s *Snapshot) { s.NumericCode = "00000007" }, func(s *Snapshot) { s.NumericCode = "22222222" }, func(s *Snapshot) { s.NumericCode = "90123456" },
		func(s *Snapshot) { s.NumericCode = "1234567x" }, func(s *Snapshot) { s.Series = 890 }, func(s *Snapshot) { s.Number = 1000000000 }, func(s *Snapshot) { s.Number = -1 },
		func(s *Snapshot) { s.Scenario = "" }, func(s *Snapshot) { s.Model = "NFSE" }, func(s *Snapshot) { s.IssuedAt = s.IssuedAt.UTC() },
		func(s *Snapshot) { s.IssuedAt = s.IssuedAt.Add(time.Second) }, func(s *Snapshot) { s.IssuedAt = s.IssuedAt.Add(time.Nanosecond) },
		func(s *Snapshot) { s.SKU = "a" }, func(s *Snapshot) { s.Unit = "x" }, func(s *Snapshot) { s.Profile.Origin = "3" },
		func(s *Snapshot) { s.Profile.CEST = "0100100" }, func(s *Snapshot) { s.Profile.NCM = "27101259" }, func(s *Snapshot) { s.Profile.Description = "" },
		func(s *Snapshot) { s.QuantityMilli = 0 }, func(s *Snapshot) { s.AmountCentavos = -1 }, func(s *Snapshot) { s.QuantityMilli = 1000000001 }, func(s *Snapshot) { s.AmountCentavos = 1000000000001 },
	} {
		s := known()
		edit(&s)
		if s.Valid() || s.AccessKey() != "" {
			t.Fatal("unsupported rehearsal")
		}
	}
	s := known()
	for _, value := range []any{s, s.BuyerAddress, &s} {
		b, err := json.Marshal(value)
		if err != nil || strings.Contains(string(b)+fmt.Sprintf("%+v%#v", value, value), "sintética") {
			t.Fatal("private value disclosed")
		}
	}
}

// Independent integer oracle. The unit price is BRL at ten decimals.
func TestGoodsLineCentavos(t *testing.T) {
	rng := rand.New(rand.NewPCG(117, 31))
	for n := 0; n < 10000; n++ {
		s := known()
		s.QuantityMilli = 1 + rng.Int64N(1000000000)
		s.AmountCentavos = 1 + rng.Int64N(1000000000000)
		if n == 0 {
			s.QuantityMilli, s.AmountCentavos = 1000000000, 999999999999
		}
		if n == 1 {
			s.QuantityMilli, s.AmountCentavos = 1000000000, 1
		}
		scaled := new(big.Int).Mul(big.NewInt(s.AmountCentavos), big.NewInt(100000000000))
		scaled.Add(scaled, big.NewInt(s.QuantityMilli/2))
		scaled.Quo(scaled, big.NewInt(s.QuantityMilli))
		digits := fmt.Sprintf("%011d", scaled)
		pos := len(digits) - 10
		if pos > 11 {
			if s.Valid() {
				t.Fatal("unit width")
			}
			continue
		}
		if !s.Valid() || s.UnitPrice() != digits[:pos]+"."+digits[pos:] {
			t.Fatal("unit rounding", n)
		}
		scaled.Mul(scaled, big.NewInt(s.QuantityMilli))
		scaled.Add(scaled, big.NewInt(50000000000))
		if scaled.Quo(scaled, big.NewInt(100000000000)).Int64() != s.AmountCentavos {
			t.Fatal("lost centavo")
		}
	}
}
