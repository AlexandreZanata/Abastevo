package adapters

import (
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

// accountingManifestSchema versions the manifest that accompanies the
// accounting tables (BR-RPT-007).
const accountingManifestSchema = "orgexport.accounting.v1"

// wholeHistory explains a manifest whose filters name no period.
const wholeHistory = " A period that the filters do not name has no limit before as_of."

// accountingColumns is the layout of both accounting tables.
var accountingColumns = []domain.Column{
	{Name: "entry_id", Type: domain.TextColumn},
	{Name: "basis", Type: domain.TextColumn, Note: "COMPETENCE follows the reporting day of the cost; CASH follows the settlement"},
	{Name: "origin_kind", Type: domain.TextColumn},
	{Name: "category", Type: domain.TextColumn},
	{Name: "asset_id", Type: domain.TextColumn, Note: "Empty when the record names no vehicle"},
	{Name: "reporting_day", Type: domain.TextColumn, Note: "YYYY-MM-DD"},
	{Name: "occurred_at", Type: domain.InstantColumn},
	{Name: "paid_centavos", Type: domain.IntegerColumn, Unit: "centavos"},
	{Name: "company_centavos", Type: domain.IntegerColumn, Unit: "centavos"},
	{Name: "review_state", Type: domain.TextColumn},
}

func accountingColumnNames() []string {
	names := make([]string, len(accountingColumns))
	for i, c := range accountingColumns {
		names[i] = c.Name
	}
	return names
}

// accountingSpec states what one accounting table contains. Settled statements
// have no approval flow, and no indicator adds them up.
func accountingSpec(kind, permission string) (domain.ListSpec, []domain.IndicatorMethod) {
	spec := domain.ListSpec{Kind: kind, File: "accounting_competence.csv", ReadPermission: permission, Columns: accountingColumns,
		Review: domain.ApprovedOnly, ReviewLabel: "somente aprovados",
		ContentBasis: "Approved costs of the company by reporting day, as stored at as_of." + wholeHistory,
		Ordering:     []string{"reporting_day", "occurred_at", "entry_id"}}
	if kind == AccountingCashCSVKind {
		spec.File, spec.Review, spec.ReviewLabel = "accounting_cash.csv", domain.NotApplicable, "somente faturas liquidadas"
		spec.ContentBasis = "Settled statements by the day they were opened, in the time zone of the company, as stored at as_of." + wholeHistory
		spec.Ordering = []string{"occurred_at", "entry_id"}
		return spec, nil
	}
	return spec, []domain.IndicatorMethod{{Indicator: "IND-008", MethodVersion: intel.KPIVersion}}
}

// accompanyAccounting attaches the manifest to the finished table.
func accompanyAccounting(sink *domain.Sink, kind, permission string, basis domain.ListBasis) error {
	spec, methods := accountingSpec(kind, permission)
	raw, err := domain.TableManifest(accountingManifestSchema, spec, basis, sink.Describe(spec.File), methods)
	if err != nil {
		return err
	}
	return sink.Accompany(raw)
}
