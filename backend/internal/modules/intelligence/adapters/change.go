package adapters

import (
	"cmp"
	"context"
	"slices"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/jackc/pgx/v5"
)

// comparePrevious is IND-020: each indicator of the period against the same
// number of days right before it, in the same scope and by the same method.
func comparePrevious(ctx context.Context, tx pgx.Tx, q *intelligence.Queries, org string, w costWindow, includePending bool, fuelings []intelligence.FuelMeasurementsRow, values []app.KPIValueView, basis *app.KPIBasisView) (app.KPIValueView, error) {
	earlier, err := w.before()
	if err != nil {
		return app.KPIValueView{}, err
	}
	previous, err := periodValues(ctx, tx, q, org, earlier, includePending, fuelings)
	if err != nil {
		return app.KPIValueView{}, err
	}
	basis.PreviousStart, basis.PreviousEnd = earlier.start, earlier.end
	// One number cannot say the change of all of them, so only the list has it.
	out := app.KPIValueView{IndicatorID: "IND-020", NamePT: "Variação", Status: "INSUFFICIENT_DATA", InsufficiencyReason: string(intel.ReasonMethodUnsupported), Unit: "%", MethodVersion: intel.KPIVersion}
	for i, current := range values {
		out.Changes = append(out.Changes, changesOf(current, previous[i])...)
	}
	return out, nil
}

// changesOf compares one indicator, product by product once there are two of
// them, because two products never share a figure (BR-KPI-006), or when the
// figure does not say the volume of the only one.
func changesOf(current, previous app.KPIValueView) []app.KPIChangeView {
	now, then := linesByProduct(current), linesByProduct(previous)
	var products []string
	for _, lines := range []map[string]app.KPIProductView{now, then} {
		for product := range lines {
			if !slices.Contains(products, product) {
				products = append(products, product)
			}
		}
	}
	slices.Sort(products)
	if len(products) < 2 && !unsaidVolume(current) && !unsaidVolume(previous) {
		products = []string{""}
		now[""], then[""] = wholeLine(current), wholeLine(previous)
	}
	var out []app.KPIChangeView
	for _, product := range products {
		c, p := lineOf(now, product, current.IndicatorID), lineOf(then, product, current.IndicatorID)
		if c.Status != "COMPUTED" && p.Status != "COMPUTED" {
			continue
		}
		change := app.KPIChangeView{IndicatorID: current.IndicatorID, Product: product, Unit: cmp.Or(c.Unit, p.Unit), CurrentValue: c.DisplayValue, PreviousValue: p.DisplayValue, SampleSmall: c.SampleSmall || p.SampleSmall}
		switch {
		case c.Status != "COMPUTED":
			change.Status, change.InsufficiencyReason = "INSUFFICIENT_DATA", c.InsufficiencyReason
		case p.Status != "COMPUTED":
			change.Status, change.InsufficiencyReason = "INSUFFICIENT_DATA", p.InsufficiencyReason
		default:
			r := intel.ComputeVariation(p.Numerator, c.Numerator, p.Denominator, c.Denominator, previous.MethodVersion, current.MethodVersion)
			change.Status, change.InsufficiencyReason, change.Percent = r.Status, string(r.Reason), r.Percent1DP
		}
		out = append(out, change)
	}
	return out
}

// unsaidVolume says that the only product bought is not what the figure of the
// volume adds up: gas, electricity or the additive alone.
func unsaidVolume(v app.KPIValueView) bool {
	return v.IndicatorID == "IND-002" && len(v.Products) == 1 && (v.Status != "COMPUTED" || v.Numerator != v.Products[0].Numerator)
}

func linesByProduct(v app.KPIValueView) map[string]app.KPIProductView {
	out := map[string]app.KPIProductView{}
	for _, line := range v.Products {
		out[line.Product] = line
	}
	return out
}

func wholeLine(v app.KPIValueView) app.KPIProductView {
	return app.KPIProductView{Status: v.Status, InsufficiencyReason: v.InsufficiencyReason, DisplayValue: v.DisplayValue, Unit: v.Unit, Numerator: v.Numerator, Denominator: v.Denominator, SampleSmall: v.SampleSmall}
}

// lineOf gives the line of a product. One that was not bought in a period has
// a volume of zero and no consumption.
func lineOf(lines map[string]app.KPIProductView, product, indicator string) app.KPIProductView {
	line, found := lines[product]
	if !found && indicator == "IND-002" {
		return app.KPIProductView{Status: "COMPUTED", DisplayValue: "0", Denominator: 1}
	}
	if !found {
		return app.KPIProductView{Status: "INSUFFICIENT_DATA", InsufficiencyReason: string(intel.ReasonNoClosedInterval)}
	}
	return line
}
