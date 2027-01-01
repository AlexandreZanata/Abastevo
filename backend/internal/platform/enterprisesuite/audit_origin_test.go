package enterprisesuite

import (
	"slices"
	"testing"

	fiscalbilling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/billing"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/adapters"
	cappg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/adapters"
	data "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/adapters"
	support "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/adapters"
)

// B-BR-EMP-868: every action of the catalogues only an operator writes reads
// as the platform's, so a new one is never shown as a person of the company.
// Of the support catalogue, the answers belong to the company.
func TestAuditOriginCoversOperatorCatalogues(t *testing.T) {
	definitions := slices.Concat(billing.TrialAuditDefinitions(), billing.AdjustmentAuditDefinitions(), billing.StationPlanAuditDefinitions(),
		cappg.AuditDefinitions(), orgpg.ClosureReplayAuditDefinitions(), orgpg.SuspensionAuditDefinitions(), data.WatchReplayAuditDefinitions(),
		fiscalbilling.ResolutionAuditDefinitions())
	answers := []string{"support.import.approved", "support.import.denied", "support.import.ended"}
	for _, definition := range support.Definitions() {
		if !slices.Contains(answers, definition.Action) {
			definitions = append(definitions, definition)
		}
	}
	for _, definition := range definitions {
		if got := audit.OriginOf(definition.Action, ""); got != audit.PlatformOrigin {
			t.Errorf("%s reads as %s", definition.Action, got)
		}
	}
	for _, action := range answers {
		if got := audit.OriginOf(action, ""); got != audit.PersonOrigin {
			t.Errorf("%s reads as %s", action, got)
		}
	}
}
