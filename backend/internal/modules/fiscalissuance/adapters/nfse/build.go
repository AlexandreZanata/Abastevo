package nfse

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
)

const dpsStart = `<DPS xmlns="` + namespace + `" versao="1.02">`

// Single-line character data for this profile has no CR, tabs or newlines.
// Only the generated ID appears in attributes. Never tokenize user input.
var escapeText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func decimal2(n int64) string { return fmt.Sprintf("%d.%02d", n/100, n%100) }

// PrepareDPS returns sensitive, unsigned review bytes. A valid representation
// is not a reservation, classification check, or permission to sign.
func PrepareDPS(s dps.Snapshot) ([]byte, error) {
	id := s.ID()
	if id == "" {
		return nil, ErrInvalid
	}
	return unsigned(id, dps.Variant{Service: s}), nil
}

// PrepareVariant returns the same kind of bytes for a wider service preview
// (B-BR-FIS-264). SignDPS takes a Snapshot, so these can never be signed.
func PrepareVariant(v dps.Variant) ([]byte, error) {
	id := v.ID()
	if id == "" {
		return nil, ErrInvalid
	}
	return unsigned(id, v), nil
}

func unsigned(id string, v dps.Variant) []byte {
	return []byte(dpsStart + `<infDPS Id="` + id + `">` + dpsFields(v) + `</infDPS></DPS>`)
}

// dpsFields emits only the reviewed 1.02 sequence for B-BR-FIS-NFS-004. The
// regime constants belong to the profiles that Snapshot and Variant accept.
// A variant with only a service writes the bytes of the ordinary profile.
func dpsFields(v dps.Variant) string {
	s := v.Service
	var b strings.Builder
	b.Grow(1152 + len(s.Description))
	field := func(tag, value string) {
		if value != "" {
			b.WriteString("<" + tag + ">" + escapeText.Replace(value) + "</" + tag + ">")
		}
	}
	field("tpAmb", "2")
	field("dhEmi", s.IssuedAt.Format(time.RFC3339))
	field("verAplic", "AbastevoBeta1")
	field("serie", strconv.Itoa(s.Series))
	field("nDPS", strconv.FormatInt(s.Number, 10))
	field("dCompet", s.Facts.Competence)
	field("tpEmit", "1")
	field("finNFSe", "0")
	field("cLocEmi", s.IssueCity)
	b.WriteString("<prest>")
	field("CNPJ", s.ProviderCNPJ)
	field("IM", s.ProviderIM)
	b.WriteString("<regTrib><opSimpNac>3</opSimpNac><regApTribSN>1</regApTribSN><regEspTrib>0</regEspTrib></regTrib></prest>")
	buyer := s.Buyer
	b.WriteString("<toma>")
	field("CNPJ", buyer.CNPJ)
	field("CPF", v.BuyerCPF)
	field("xNome", buyer.Name)
	b.WriteString("<end><endNac>")
	field("cMun", buyer.City)
	field("CEP", buyer.PostalCode)
	b.WriteString("</endNac>")
	field("xLgr", buyer.Street)
	field("nro", buyer.Number)
	field("xBairro", buyer.District)
	b.WriteString("</end></toma><indDest>0</indDest><serv><locPrest>")
	field("cLocPrestacao", s.Facts.ServiceCity)
	b.WriteString("</locPrest><cServ>")
	field("cTribNac", s.Facts.ServiceCode)
	field("cTribMun", s.MunicipalCode)
	field("cNBS", s.NBS)
	field("xDescServ", s.Description)
	b.WriteString("</cServ></serv><valores><vServPrest>")
	field("vServ", decimal2(s.GrossCentavos))
	b.WriteString("</vServPrest>")
	if v.DiscountCentavos != 0 {
		b.WriteString("<vDescCondIncond>")
		field("vDescIncond", decimal2(v.DiscountCentavos))
		b.WriteString("</vDescCondIncond>")
	}
	b.WriteString("<trib><tribMun><tribISSQN>1</tribISSQN>")
	if v.WithheldBasisPoints == 0 {
		field("tpRetISSQN", "1")
	} else {
		field("tpRetISSQN", "2")
		field("pAliq", decimal2(int64(v.WithheldBasisPoints)))
	}
	b.WriteString("</tribMun><totTrib>")
	field("pTotTribSN", decimal2(int64(*s.SimplesBasisPoints)))
	b.WriteString("</totTrib></trib></valores>")
	if r := s.RTC; r != nil {
		b.WriteString("<IBSCBS><indFinal>0</indFinal>")
		field("cIndOp", r.Operation)
		b.WriteString("<valores><trib>")
		field("CST", r.CST)
		field("cClassTrib", r.Classification)
		b.WriteString("</trib></valores></IBSCBS>")
	}
	return b.String()
}
