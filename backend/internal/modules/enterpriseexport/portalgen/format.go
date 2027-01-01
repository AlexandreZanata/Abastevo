package portalgen

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func brl(milli int64) string {
	sign := ""
	if milli < 0 {
		sign = "-"
		milli = -milli
	}
	return fmt.Sprintf("R$ %s%s,%03d", sign, groupThousands(milli/1000), milli%1000)
}

func plural(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

func brlPtr(milli *int64) string {
	if milli == nil {
		return "—"
	}
	return brl(*milli)
}

func groupThousands(value int64) string {
	raw := strconv.FormatInt(value, 10)
	if len(raw) <= 3 {
		return raw
	}
	var out strings.Builder
	first := len(raw) % 3
	if first > 0 {
		out.WriteString(raw[:first])
	}
	for i := first; i < len(raw); i += 3 {
		if out.Len() > 0 {
			out.WriteByte('.')
		}
		out.WriteString(raw[i : i+3])
	}
	return out.String()
}

func dateBR(value string) string {
	day, err := time.Parse("2006-01-02", value)
	if err != nil {
		return value
	}
	return day.Format("02/01/2006")
}

func periodLabel(start, end string) string {
	if start == "" || end == "" {
		return "período não informado"
	}
	return dateBR(start) + " a " + dateBR(end)
}

// publicationLayout names the zone, because a reader in Brazil would take a
// bare time as local.
const publicationLayout = "02/01/2006 15:04 UTC"

func publicationLabel(value string) string {
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return value
	}
	return at.UTC().Format(publicationLayout)
}

func cnpjBR(value string) string {
	if value == "" {
		return "CNPJ não informado"
	}
	clean := strings.ToUpper(strings.TrimSpace(value))
	if len(clean) != 14 {
		return value
	}
	return clean[0:2] + "." + clean[2:5] + "." + clean[5:8] + "/" + clean[8:12] + "-" + clean[12:14]
}

// unitShort names a canonical unit where a page shows it beside a fuel or in
// a table cell; unknown units pass through unchanged.
func unitShort(unit string) string {
	switch unit {
	case "L":
		return "litro"
	case "M3":
		return "m³"
	case "KG_13":
		return "botijão de 13 kg"
	default:
		return unit
	}
}

func fuelLabel(value string) string {
	switch value {
	case "GASOLINE_REGULAR":
		return "Gasolina comum"
	case "GASOLINE_ADDITIVED":
		return "Gasolina aditivada"
	case "GASOLINE_PREMIUM_GRADE":
		return "Gasolina Podium"
	case "ETHANOL":
		return "Etanol hidratado"
	case "DIESEL_S500":
		return "Diesel S500"
	case "DIESEL_S10":
		return "Diesel S10"
	case "CNG":
		return "GNV"
	case "LPG_P13":
		return "GLP"
	default:
		return value
	}
}

func statusLabel(value string) string {
	switch value {
	case "active":
		return "Ativo (informado pela fonte)"
	case "suspended":
		return "Suspenso (informado pela fonte)"
	case "revoked":
		return "Revogado (informado pela fonte)"
	default:
		return value + " (informado pela fonte)"
	}
}

func locationLabel(value string) string {
	switch value {
	case "reviewed":
		return "Localização revisada"
	case "city-centroid":
		return "Localização aproximada por município"
	case "unknown", "":
		return "Localização não informada"
	default:
		return value
	}
}

var ufNames = map[string]string{
	"AC": "Acre", "AL": "Alagoas", "AP": "Amapá", "AM": "Amazonas",
	"BA": "Bahia", "CE": "Ceará", "DF": "Distrito Federal", "ES": "Espírito Santo",
	"GO": "Goiás", "MA": "Maranhão", "MT": "Mato Grosso", "MS": "Mato Grosso do Sul",
	"MG": "Minas Gerais", "PA": "Pará", "PB": "Paraíba", "PR": "Paraná",
	"PE": "Pernambuco", "PI": "Piauí", "RJ": "Rio de Janeiro", "RN": "Rio Grande do Norte",
	"RS": "Rio Grande do Sul", "RO": "Rondônia", "RR": "Roraima", "SC": "Santa Catarina",
	"SP": "São Paulo", "SE": "Sergipe", "TO": "Tocantins",
}

func ufName(value string) string {
	if name, ok := ufNames[value]; ok {
		return name
	}
	return value
}

var (
	addressCoordinateLabels = regexp.MustCompile(`(?i)\b(?:lat(?:itude)?|lon(?:gitude)?|lng|gps|geo)\b`)
	addressCoordinatePair   = regexp.MustCompile(`^[-+]?\d{1,3}(?:[.,]\d+)?\s*[,;/]\s*[-+]?\d{1,3}(?:[.,]\d+)?$`)
	addressMunicipalityCode = regexp.MustCompile(`(?i)^\d{7}(?:\s*/\s*[a-z]{2})?$`)
)

func addressComponent(value string) string {
	value = strings.TrimSpace(value)
	unlabelled := addressCoordinateLabels.ReplaceAllString(value, "")
	if strings.ContainsFunc(value, unicode.IsControl) || addressCoordinatePair.MatchString(value) ||
		(unlabelled != value && strings.ContainsFunc(unlabelled, unicode.IsDigit) && !strings.ContainsFunc(unlabelled, unicode.IsLetter)) {
		return ""
	}
	return value
}

func addressLine(address map[string]string) string {
	parts := make([]string, 0, 5)
	street := addressComponent(address["street"])
	if strings.ContainsFunc(street, unicode.IsLetter) && !addressMunicipalityCode.MatchString(street) {
		if number := addressComponent(address["number"]); number != "" {
			street += ", " + number
		}
		parts = append(parts, street)
	}
	for _, key := range []string{"complement", "district", "postal_code"} {
		if value := addressComponent(address[key]); value != "" {
			parts = append(parts, value)
		}
	}
	municipality := addressComponent(address["municipio"])
	if strings.ContainsFunc(municipality, unicode.IsLetter) && !addressMunicipalityCode.MatchString(municipality) {
		uf := strings.ToUpper(strings.TrimSpace(address["uf"]))
		if ufName(uf) != uf {
			municipality += "/" + uf
		}
		parts = append(parts, municipality)
	}
	return strings.Join(parts, " · ")
}

func isUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, r := range value {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if r != '-' {
				return false
			}
			continue
		}
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			return false
		}
	}
	return true
}

// Keep extraction precision distinct from the day on which a link was checked.
func sourceDate(value, precision string) string {
	if value == "" {
		return "Não informada"
	}
	switch precision {
	case "MONTH":
		if d, err := time.Parse("2006-01", value); err == nil {
			month := monthNames[d.Month()-1]
			return strings.ToUpper(month[:1]) + month[1:] + " de " + strconv.Itoa(d.Year())
		}
	case "DAY":
		if d, err := time.Parse("2006-01-02", value); err == nil {
			return fmt.Sprintf("%d de %s de %d", d.Day(), monthNames[d.Month()-1], d.Year())
		}
	case "":
		return value
	}
	return value + " (" + precision + ")"
}

func calendarDate(value string) bool {
	for _, layout := range []string{"2006", "2006-01", "2006-01-02"} {
		if _, err := time.Parse(layout, value); err == nil {
			return true
		}
	}
	return false
}
