package dps

import "strings"

// DomesticSimplesV1 names the first widened service preview (B-BR-FIS-264).
// Snapshot.Valid refuses it, so nothing that signs or keeps a DPS accepts it.
const DomesticSimplesV1 = "DOMESTIC_SIMPLES_SERVICE_V1"

// maxWithheld is the 5% cap of ISS (LC 116/2003, art. 8). There is no floor
// at 2%, because the effective ISS share of a Simples company can be lower.
const maxWithheld = 500

// Variant is one service preview outside the corporate buyer in Sorriso.
// Service keeps the reviewed facts under the DomesticSimplesV1 profile.
type Variant struct {
	private
	Service  Snapshot
	BuyerCPF string // Set instead of Service.Buyer.CNPJ.
	// WithheldBasisPoints is the declared rate that the buyer withholds.
	WithheldBasisPoints int
	DiscountCentavos    int64 // Unconditional.
}

// Valid accepts one representation per service. A variant that changes
// nothing is refused, because the ordinary profile already covers it.
func (v Variant) Valid() bool {
	s := v.Service
	if s.Profile != DomesticSimplesV1 || !s.service() || v.DiscountCentavos < 0 || v.DiscountCentavos >= s.GrossCentavos {
		return false
	}
	person, away, withheld := v.BuyerCPF != "", s.Buyer.City != sorriso, v.WithheldBasisPoints != 0
	switch {
	case !person && !away && !withheld && v.DiscountCentavos == 0,
		person && (s.Buyer.CNPJ != "" || !cpf(v.BuyerCPF)),
		!person && !s.corporateBuyer(),
		away && buyerDecidesPlace(s.Facts.ServiceCode),
		// B-BR-FIS-267: a company in the city of incidence, at a stated rate.
		withheld && (person || away || v.WithheldBasisPoints < 0 || v.WithheldBasisPoints > maxWithheld):
		return false
	}
	return true
}

// ID returns the infDPS identifier of a valid variant or an empty string.
func (v Variant) ID() string {
	if !v.Valid() {
		return ""
	}
	return v.Service.identifier()
}

// BaseCentavos is the ISS base in this profile, which admits no deduction or
// benefit. The amount of ISS is not calculated here (B-BR-FIS-268).
func (v Variant) BaseCentavos() int64 { return v.Service.GrossCentavos - v.DiscountCentavos }

// buyerDecidesPlace lists the subitems whose ISS place follows the buyer in
// LC 116/2003, art. 3, XX and XXIII to XXV. Sorriso cannot be assumed there.
func buyerDecidesPlace(service string) bool {
	switch service[:4] {
	case "0422", "0423", "0509", "1501", "1509", "1705":
		return true
	}
	return false
}

// cpf checks an unformatted number by modulo 11 with descending weights.
// Eleven equal digits pass the sum but identify nobody.
func cpf(v string) bool {
	if !code(v, 11) || strings.Count(v, v[:1]) == 11 {
		return false
	}
	for end := 9; end < 11; end++ {
		sum := 0
		for i := range end {
			sum += int(v[i]-'0') * (end + 1 - i)
		}
		want := 0
		if rest := sum % 11; rest >= 2 {
			want = 11 - rest
		}
		if int(v[end]-'0') != want {
			return false
		}
	}
	return true
}
