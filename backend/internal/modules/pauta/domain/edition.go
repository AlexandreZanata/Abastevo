// Package domain prepares a dated gasoline story from one verified survey.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const Source = "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/levantamento-de-precos-de-combustiveis-ultimas-semanas-pesquisadas"

var (
	ErrInvalid   = errors.New("invalid Pauta edition")
	ErrScope     = errors.New("pauta selection conflict")
	ErrInactive  = errors.New("pauta subscription inactive")
	brandPattern = regexp.MustCompile(`^[\p{L}0-9&.,'()-]+( [\p{L}0-9&.,'()-]+)*$`)
	word         = regexp.MustCompile(`[\p{L}0-9]`)
	ibge         = regexp.MustCompile(`^[0-9]{7}$`)
)

type City struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	UF       string `json:"uf"`
	URL      string `json:"url"`
	Start    string `json:"start"`
	End      string `json:"end"`
	Count    int    `json:"count"`
	Min      int64  `json:"min_milli"`
	Max      int64  `json:"max_milli"`
	Revision string `json:"revision"`
}
type Edition struct {
	City    City   `json:"city"`
	Brand   string `json:"brand"`
	Liters  int    `json:"liters"`
	Article string `json:"article"`
	Radio   string `json:"radio"`
	Caption string `json:"caption"`
}

func ValidBrand(s string) bool {
	n := utf8.RuneCountInString(s)
	return n >= 2 && n <= 40 && brandPattern.MatchString(s) && word.MatchString(s)
}
func (c City) Valid() bool {
	first, e1 := time.Parse(time.DateOnly, c.Start)
	last, e2 := time.Parse(time.DateOnly, c.End)
	return e1 == nil && e2 == nil && !first.After(last) && last.Sub(first) <= 6*24*time.Hour &&
		ibge.MatchString(c.ID) && c.Name != "" && len(c.UF) == 2 && c.Revision != "" && c.Count >= 5 &&
		c.Min > 0 && c.Max >= c.Min && c.Max <= 1_000_000 && strings.HasPrefix(c.URL, "https://abastevo.com.br/precos/gasolina-comum/")
}
func price(v int64) string {
	if v%10 == 0 {
		return money(v)
	}
	return fmt.Sprintf("R$ %d,%03d", v/1000, v%1000)
}

// Round each exact amount once, including the exact spread before rounding.
func money(v int64) string {
	cent := (v + 5) / 10
	return fmt.Sprintf("R$ %d,%02d", cent/100, cent%100)
}
func spoken(v int64) string {
	cent := (v + 5) / 10
	if cent == 0 {
		return "zero real"
	}
	parts := []string{}
	if cent >= 100 {
		if cent/100 == 1 {
			parts = append(parts, "um real")
		} else {
			parts = append(parts, fmt.Sprintf("%d reais", cent/100))
		}
	}
	if cent%100 == 1 {
		parts = append(parts, "um centavo")
	} else if cent%100 > 0 {
		parts = append(parts, fmt.Sprintf("%d centavos", cent%100))
	}
	return strings.Join(parts, " e ")
}
func Create(c City, brand string, liters int) (Edition, error) {
	if !c.Valid() || !ValidBrand(brand) || liters < 10 || liters > 100 {
		return Edition{}, ErrInvalid
	}
	start, _ := time.Parse(time.DateOnly, c.Start)
	end, _ := time.Parse(time.DateOnly, c.End)
	period := start.Format("02/01/2006") + " a " + end.Format("02/01/2006")
	n := int64(liters)
	delta := (c.Max - c.Min) * n
	title := fmt.Sprintf("Gasolina comum em %s: diferença de %s em %d litros", c.Name, money(delta), liters)
	lead := fmt.Sprintf("O litro custava de %s a %s nos %d postos pesquisados em %s (%s). Para %d litros, o custo iria de %s a %s.", price(c.Min), price(c.Max), c.Count, c.Name, c.UF, liters, money(c.Min*n), money(c.Max*n))
	voice := fmt.Sprintf("Em %s, a diferença para abastecer %d litros de gasolina comum chegou a %s.", c.Name, liters, spoken(delta))
	if delta == 0 {
		title = fmt.Sprintf("Gasolina comum em %s tem o mesmo preço nos %d postos pesquisados", c.Name, c.Count)
		lead = fmt.Sprintf("Com o litro a %s, %d litros custariam %s.", price(c.Min), liters, money(c.Min*n))
		voice = fmt.Sprintf("Em %s, os postos pesquisados tinham o mesmo preço para a gasolina comum. Abastecer %d litros custaria %s.", c.Name, liters, spoken(c.Min*n))
	}
	foot := "Fonte: ANP, pesquisa de " + period + ". Cálculo do Abastevo. Os preços podem mudar.\nConfira os postos: " + c.URL + "\nPesquisa: " + Source
	article := title + "\n\n" + lead + " O cálculo usa o último preço coletado por posto na semana e desconsidera o custo de deslocamento.\n\n" + foot
	caption := title + ".\n" + lead + "\n\n" + foot
	radio := fmt.Sprintf("%s O Abastevo fez a conta com a pesquisa da ANP de %s, em %d postos. Os preços podem mudar. Confira a lista no Abastevo ponto com ponto br.", voice, period, c.Count)
	return Edition{City: c, Brand: brand, Liters: liters, Article: article, Radio: radio, Caption: caption}, nil
}
