package application

import (
	"context"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
)

// Account contexts are current source metadata, never a cached authority grant.
// State and SuspensionReason carry the SCR-ORG-12 notice for readable
// SUSPENDED/ARCHIVED organizations (BR-ORG-030/033); CLOSED is never a context.
type AccountContext struct {
	privateOnboarding
	ID, Name, MembershipID, DataMode string
	State, SuspensionReason          string
}
type AccountContextPage struct {
	privateOnboarding
	Organizations  []AccountContext
	NextAfterOrgID string
	// SuspendedNames are the companies that suspended this account's
	// membership; the first page carries them and nothing else about them.
	SuspendedNames []string
}
type AccountContextView struct {
	privateOnboarding
	Organization AccountContext
	// EmployeeID is the requesting membership's own employee record, immutable
	// for that membership (EDR-054); only the read names it (EDR-244).
	EmployeeID string
	// FieldGPSUntil is a bounded lease for the selected membership, never a substitute for device or trip authority.
	FieldGPSUntil string
	// TimeZone decides which day is today for the company (B-BR-EMP-846).
	TimeZone string
	// ConsumptionDisplay is the unit that the company chose for its screens
	// (BR-ORG-039).
	ConsumptionDisplay        string
	Permissions               []permissions.Permission
	FiscalDocumentPreparation bool
	// ScopedPermissions are held only over a unit, cost centre, team or asset
	// (B-BR-EMP-701); Permissions are held organization-wide.
	ScopedPermissions      []permissions.Permission
	InvitationGrants       []permissions.ContextGrant
	InvitationValidityDays int
}
type AccountContextReader interface {
	ListAccountContexts(context.Context, CompanyActor, int, string) (AccountContextPage, error)
	ReadAccountContext(context.Context, CompanyActor, kernel.OrgScope, string) (AccountContextView, error)
}
