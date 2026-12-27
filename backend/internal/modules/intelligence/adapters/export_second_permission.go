package adapters

import (
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
)

var _ exportapp.FormatSecondPermission = f6ExportFormat{}

// SecondPermission keeps the complete company export with owners and
// administrators. Its read permission is the audit trail, which an auditor
// holds too, and the file holds every record of the company (BR-RPT-012).
func (f f6ExportFormat) SecondPermission() permissions.Permission {
	if f.spec.kind == FullOrganizationZIPKind {
		return "org.settings.manage"
	}
	return ""
}
