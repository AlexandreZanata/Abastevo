package adapters

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

// reportRows is how many records the logbook and the statement print. Their
// queries read one more, which only tells that older records exist.
const reportRows = 200

// A document holds only the fields the admitted export already reads. Fleet
// labels, plates, personnel, receipts and coordinates require other rights.
type reportPDF struct {
	kind, orgName, zone, exportID, requester string
	asOf                                     time.Time
	location                                 *time.Location
	title, basis, empty                      string
	cards                                    [3]reportMetric
	columns                                  [4]string
	rows                                     []reportEntry
	sourceNotes                              []string
	internal                                 int
	paid                                     int64
	index                                    bool
	partDigest                               string
	vehicleFilter                            string
	pendingDay                               bool
	// series holds every record of a period, which volumes divide later.
	series, older, invalid bool
}
type reportEntry struct {
	columns               [4]string
	detail, source, asset string
	amount                int64
	internal              bool
}
type reportMetric struct{ label, value string }

func newReport(kind, name, zone, id, requester string, asOf time.Time) reportPDF {
	location, err := time.LoadLocation(zone)
	if err != nil || zone == "" {
		location = time.UTC
		zone = "UTC"
	}
	r := reportPDF{kind: kind, orgName: name, zone: zone, exportID: id, requester: requester, asOf: asOf, location: location}
	switch kind {
	case TripLogbookPDFKind:
		r.title = "Diário de viagens"
		r.basis = "Até 200 viagens recentes concluídas e aprovadas"
		r.empty = "Nenhuma viagem concluída e aprovada."
		r.columns = [4]string{"Dia de referência", "Início local", "Veículo¹", "Situação"}
	case FuelingStatementPDFKind:
		r.title = "Extrato de abastecimentos"
		r.basis = "Até 200 abastecimentos recentes aprovados"
		r.empty = "Nenhum abastecimento aprovado."
		r.columns = [4]string{"Data e hora local", "Produto", "Quantidade", "Valor"}
	case PeriodSummaryPDFKind:
		r.title = "Resumo do período"
		r.empty = "Nenhum custo aprovado no período."
		r.columns = [4]string{"Categoria", "Aprovações", "Pendências", "Custo aprovado"}
	default:
		r.invalid = true
	}
	return r
}

func displayDay(day string) string {
	date, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	return date.Format("02/01/2006")
}
func displayNumber(value int64, digits int) string {
	s := strconv.FormatInt(value, 10)
	sign := ""
	if s[0] == '-' {
		sign = "-"
		s = s[1:]
	}
	if len(s) <= digits {
		s = strings.Repeat("0", digits-len(s)+1) + s
	}
	suffix := ""
	if digits > 0 {
		suffix = "," + s[len(s)-digits:]
		s = s[:len(s)-digits]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return sign + s + suffix
}
func amountBRL(value int64) string { return "R$ " + displayNumber(value, 2) }

// full notes a record that the document has no place for.
func (r *reportPDF) full() bool {
	if r.series || len(r.rows) < reportRows {
		return false
	}
	r.older = true
	return true
}

func (r *reportPDF) trip(id, asset, day string, at time.Time) {
	if !domain.ValidID(id) || !domain.ValidID(asset) || at.IsZero() {
		r.invalid = true
		return
	}
	if r.full() {
		return
	}
	r.rows = append(r.rows, reportEntry{asset: asset,
		columns: [4]string{displayDay(day), at.In(r.location).Format("02/01/2006 15:04"), strings.ToUpper(asset[:8]), "Aprovada"},
		detail:  "Veículo " + asset + "     /     Viagem " + id,
		source:  fmt.Sprintf("trip=%s asset=%s day=%s state=COMPLETED at=%s", id, asset, day, at.UTC().Format(time.RFC3339)),
	})
}

// reportProducts repeats the names of the company panel
// (business-web/src/format.ts).
var reportProducts = map[string]string{
	"DIESEL_S10": "Diesel S10", "DIESEL_S500": "Diesel S500",
	"ETHANOL": "Etanol", "CNG": "GNV", "ARLA_32": "ARLA 32",
	"GASOLINE_REGULAR": "Gasolina comum", "GASOLINE_ADDITIVED": "Gasolina aditivada",
	"GASOLINE_PREMIUM_GRADE": "Gasolina Podium",
	"ELECTRICITY":            "Energia elétrica",
	"ELECTRIC_AC":            "Energia elétrica (AC)", "ELECTRIC_DC": "Energia elétrica (DC)",
}

func (r *reportPDF) fueling(id, asset, product, unit string, quantity, cents int64, at time.Time, source, day string) {
	if !domain.ValidID(id) || !domain.ValidID(asset) || at.IsZero() || cents < 0 || quantity < 1 || math.MaxInt64-r.paid < cents {
		r.invalid = true
		return
	}
	if r.full() {
		return
	}
	r.paid += cents
	origin := "Externo"
	if source == "INTERNAL_TANK" {
		r.internal++
		origin = "Interno"
	}
	name := reportProducts[product]
	if name == "" {
		name = product
	}
	reference := "Dia pendente"
	if day != "" {
		reference = "Dia " + displayDay(day)
	} else {
		r.pendingDay = true
	}
	suffix := map[string]string{"L": "L", "M3": "m³", "KWH": "kWh"}[unit]
	if suffix == "" {
		suffix = unit
	}
	r.rows = append(r.rows, reportEntry{
		asset: asset, amount: cents, internal: source == "INTERNAL_TANK",
		columns: [4]string{at.In(r.location).Format("02/01/2006 15:04"), name, displayNumber(quantity, 3) + " " + suffix, amountBRL(cents)},
		detail:  origin + "  /  " + reference + "  /  Veículo " + asset + "  /  ID " + id,
		source:  fmt.Sprintf("id=%s src=%s asset=%s prod=%s qty=%d(%s) cents=%d at=%s day=%s", id, source, asset, product, quantity, unit, cents, at.UTC().Format(time.RFC3339), day),
	})
}

var reportCategory = map[string]string{
	"FUEL": "Combustível", "MAINTENANCE": "Manutenção",
	"TOLL": "Pedágio", "PARKING": "Estacionamento",
	"FINE": "Multa", "INSURANCE": "Seguro",
	"LEASE": "Locação", "OTHER": "Outros",
}

func (r *reportPDF) summary(totals map[string]expenseTotal, orders, findings int64, params map[string]any) {
	start, _ := params["period_start"].(string)
	end, _ := params["period_end"].(string)
	include, _ := params["include_pending"].(bool)
	period := "Todo o histórico"
	switch {
	case start != "" && end != "":
		period = displayDay(start) + " a " + displayDay(end)
	case start != "":
		period = "Desde " + displayDay(start)
	case end != "":
		period = "Até " + displayDay(end)
	}
	r.basis = period + "   /   Competência   /   kpi-v1"
	all := totals["ALL"]
	r.paid = all.amount
	r.cards = [3]reportMetric{{"Custos aprovados", amountBRL(all.amount)}, {"Ordens de serviço", strconv.FormatInt(orders, 10)}, {"Achados abertos", strconv.FormatInt(findings, 10)}}
	r.sourceNotes = []string{fmt.Sprintf("Approved operating cost: %d centavos", all.amount), fmt.Sprintf("Work Orders Count: %d", orders), fmt.Sprintf("Open Findings Count: %d", findings)}
	if include {
		r.sourceNotes = append(r.sourceNotes, fmt.Sprintf("Pending operating cost: %d centavos", all.pending))
		r.basis += "   /   Pendentes " + amountBRL(all.pending)
		r.empty = "Nenhum custo aprovado ou pendente no período."
	} else {
		r.basis += "   /   Somente aprovados"
		r.columns[2] = ""
	}
	var names []string
	for name, v := range totals {
		if name != "ALL" && (v.approvedCount != 0 || v.amount != 0 || include && (v.pendingCount != 0 || v.pending != 0)) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		v := totals[name]
		label := reportCategory[name]
		if label == "" {
			label = strings.ReplaceAll(name, "_", " ")
		}
		pending := ""
		if include {
			pending = amountBRL(v.pending)
		}
		r.rows = append(r.rows, reportEntry{amount: v.amount, columns: [4]string{label, strconv.Itoa(v.approvedCount), pending, amountBRL(v.amount)}, source: fmt.Sprintf("category=%s approved=%d", name, v.amount)})
	}
}
func (r reportPDF) prepare() reportPDF {
	if r.index {
		return r
	}
	switch r.kind {
	case TripLogbookPDFKind:
		if len(r.rows) == 0 {
			r.sourceNotes = []string{"No approved and completed trip."}
		}
		assets := map[string]bool{}
		for _, v := range r.rows {
			assets[v.asset] = true
		}
		r.cards = [3]reportMetric{{"Viagens exibidas", strconv.Itoa(len(r.rows))}, {"Veículos nestas viagens", strconv.Itoa(len(assets))}, {"Situação", "Aprovadas"}}
		if r.older {
			r.basis += "   /   Há viagens anteriores fora deste diário"
		}
	case FuelingStatementPDFKind:
		r.cards = [3]reportMetric{{"Total dos registros exibidos", amountBRL(r.paid)}, {"Tanque interno", strconv.Itoa(r.internal)}, {"Externos", strconv.Itoa(len(r.rows) - r.internal)}}
		if r.older {
			r.basis += "   /   Há registros anteriores fora deste extrato"
		}
	}
	return r
}
func (r reportPDF) write(ctx context.Context, sink *domain.Sink) error {
	for range r.rows {
		if err := sink.CountRow(); err != nil {
			return err
		}
	}
	return r.renderTo(ctx, sink)
}
