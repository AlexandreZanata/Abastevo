// Package enterprisesuite composes the private enterprise entries. Runtime
// credentials/grants, operator flags and legal approval remain independent.
package enterprisesuite

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	budgetpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/adapters"
	budgetweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/adapters/http"
	fiscalpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	fiscalbilling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/billing"
	fiscalweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/http"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/archive"
	supportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/adapters"
	supportweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/adapters/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"time"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	agreepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/agreement/adapters"
	agreeweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/agreement/adapters/http"
	agreeapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/agreement/application"
	companypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters"
	companyweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/application"
	documentpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/adapters"
	documentweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/adapters/http"
	documentapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/application"
	documentdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/domain"
	expensepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/adapters"
	expenseweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/adapters/http"
	fleetpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/adapters"
	fleetweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/adapters/http"
	fleetapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	meterdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	fuelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/adapters"
	fuelweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/adapters/http"
	heldpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/adapters"
	heldweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/adapters/http"
	heldapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/application"
	identitypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	proofauth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/auth"
	identityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/http"
	identity "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	intelweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters/http"
	intelapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	maintpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/adapters"
	maintweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/adapters/http"
	maintapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/application"
	member "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters"
	memberweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters/http"
	memberapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	accessweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	orgweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	billpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/adapters"
	billweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/adapters/http"
	cappg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/adapters"
	cap "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	connectorpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/adapters"
	connectorweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/adapters/http"
	datapg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/adapters"
	dataweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/adapters/http"
	datadomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/domain"
	eventpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/adapters"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	mediapg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgmedia/adapters"
	media "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgmedia/application"
	notifypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/adapters"
	notifyweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/adapters/http"
	notifyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/application"
	notify "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	syncpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/adapters"
	syncweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/adapters/http"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	reviewpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/adapters"
	reviewweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/adapters/http"
	reviewapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	trackingpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/adapters"
	trackingweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/adapters/http"
	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	trippg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/adapters"
	tripweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/adapters/http"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgquota"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Options struct {
	// Fiscal mounts the beta workspace and signed routes and announces them
	// to the panel (B-BR-FIS-190).
	Fiscal        bool
	FiscalBilling fiscal.Billing
	// FiscalArchiveMonths is the retention setting of stored documents. Zero
	// means that nobody approved a term (B-BR-FIS-252).
	FiscalArchiveMonths int
	Enabled             bool
	// PilotOnly refuses new demonstration organizations (see org.Onboarding).
	PilotOnly      bool
	BillingEnabled bool
	Origin         string
	CursorSecret   []byte
	Pool           *pgxpool.Pool
	Accounts       *account.Service
	DeviceLimit    int64
	// The synthetic runtime owns the immutable meter producer and its explicit
	// transport allowance. Additional owners supply their actual follow-up plans;
	// production measurement and Android producer activation remain separate.
	IntakeHandlers     []syncapp.Handler
	IntakeBudget       *orgquota.TransportDefinition
	IntakePlans        map[string]map[string][]string
	IntakeNoAsyncPlans map[syncapp.OperationKey]map[string]syncapp.FollowupMode
	IntakeConsumers    map[string]eventpg.Effect
	// NoticeKinds are source-owned notification kinds registered by actual
	// producers. None exists yet; the own inbox routes serve an empty catalog
	// and the notif.dispatch consumer is composed with the first producer.
	NoticeKinds []notify.Kind
	// DocumentStorage is the private organization bucket for synthetic
	// document originals. Nil keeps the routes mounted while bytes and content
	// are unavailable; provider qualification remains a separate gate.
	DocumentStorage *mediapg.StorageConfig
	// ExportStorage is the private bucket for export files; nil keeps every
	// export transfer unavailable (EMP-RPT-001).
	ExportStorage  *exportpg.StorageConfig
	AccountingKeys *os.Root
	// ExportFormats are additional admitted export formats. The suite always
	// composes the operational list kinds of EMP-RPT-002; tests may add
	// synthetic kinds.
	ExportFormats []exportapp.Format
	// MeterPlausibilityOff stores field readings VALID without flags (the
	// EMP-METER-003 rollback, EDR-185). The zero value validates.
	MeterPlausibilityOff bool
	// TrustedProxies is the parsed ANPFUEL_TRUSTED_PROXIES allowlist shared
	// with identity quotas (SEC02-B). Per-client network budgets bill the
	// address it resolves; empty trusts nothing and bills the socket peer.
	TrustedProxies []netip.Prefix
	// ScheduledWork offers the notice kinds of the unattended company work
	// (B-BR-EMP-850).
	ScheduledWork bool
}

// CapabilityCodes are the organization capabilities this composition
// registers; the operator tool validates against the same list (EDR-368).
func CapabilityCodes() []string { return []string{"organizations", "data", "integrations"} }

// Register performs no I/O or provisioning. The default mounts no private
// entry; enabled commands still require an ordinary role and current proof.
func Register(router chi.Router, o Options) error {
	if !o.Enabled {
		return nil
	}
	deviceLimit := o.DeviceLimit
	if deviceLimit == 0 {
		deviceLimit = 3
	}
	if deviceLimit < 1 || deviceLimit > 5 {
		return memberapp.ErrRegisterUnavailable
	}
	companyService := &company.Service{Enabled: true, Store: &companypg.Store{Pool: o.Pool}, Hasher: accountdomain.SHA256Hasher{}, Prove: companypg.AccountProof(o.Accounts), Now: time.Now, NewID: jobs.NewUUIDv4, NewSecret: accountdomain.GenerateToken}
	cookies, err := companyweb.New(companyService, o.Origin)
	if err != nil {
		return err
	}
	definitions := append(orgpg.OnboardingAuditDefinitions(), cappg.AuditDefinitions()...)
	definitions = append(definitions, orgpg.LegalAuditDefinitions()...)
	definitions = append(definitions, orgpg.UnitAuditDefinitions()...)
	definitions = append(definitions, fleetpg.AssetAuditDefinitions()...)
	definitions = append(definitions, fleetpg.MeterAuditDefinitions()...)
	definitions = append(definitions, fleetpg.MeterReviewAuditDefinitions()...)
	definitions = append(definitions, orgpg.CostCentreAuditDefinitions()...)
	definitions = append(definitions, orgpg.TeamAuditDefinitions()...)
	definitions = append(definitions, orgpg.SettingsAuditDefinitions()...)
	definitions = append(definitions, member.EmployeeAuditDefinitions()...)
	definitions = append(definitions, member.InvitationAuditDefinitions()...)
	definitions = append(definitions, member.RedemptionAuditDefinitions()...)
	definitions = append(definitions, member.MembershipAccessAuditDefinitions()...)
	definitions = append(definitions, member.OffboardingAuditDefinitions()...)
	definitions = append(definitions, member.RehireAuditDefinitions()...)
	definitions = append(definitions, member.EmployeeMergeAuditDefinitions()...)
	definitions = append(definitions, member.DeviceAuditDefinitions()...)
	definitions = append(definitions, accesspg.RoleAuditDefinitions()...)
	definitions = append(definitions, accesspg.DelegationAuditDefinitions()...)
	definitions = append(definitions, orgpg.OwnershipTransferAuditDefinitions()...)
	definitions = append(definitions, syncpg.AuditDefinitions()...)
	definitions = append(definitions, reviewpg.PeriodAuditDefinitions()...)
	definitions = append(definitions, reviewpg.ApprovalPolicyAuditDefinitions()...)
	definitions = append(definitions, maintpg.ChecklistAuditDefinitions()...)
	definitions = append(definitions, maintpg.IncidentAuditDefinitions()...)
	definitions = append(definitions, maintpg.RunAuditDefinitions()...)
	definitions = append(definitions, trippg.ReviewAuditDefinitions()...)
	definitions = append(definitions, fuelpg.ReviewAuditDefinitions()...)
	definitions = append(definitions, fuelpg.HistoryAuditDefinitions()...)
	definitions = append(definitions, expensepg.ReviewAuditDefinitions()...)
	definitions = append(definitions, expensepg.SplitAuditDefinitions()...)
	definitions = append(definitions, expensepg.CategoryAuditDefinitions()...)
	definitions = append(definitions, fiscalpg.Definitions()...)
	definitions = append(definitions, expensepg.ReimbursementAuditDefinitions()...)
	definitions = append(definitions, expensepg.AdvanceAuditDefinitions()...)
	definitions = append(definitions, expensepg.PayableAuditDefinitions()...)
	definitions = append(definitions, budgetpg.LineAudit, budgetpg.OverrunPolicyAudit)
	definitions = append(definitions, fleetpg.SupplierAuditDefinitions()...)
	definitions = append(definitions, supportpg.Definitions()...)
	definitions = append(definitions, trippg.ClosureAuditDefinitions()...)
	definitions = append(definitions, trippg.HandoverAuditDefinitions()...)
	definitions = append(definitions, trippg.MissionAuditDefinitions()...)
	definitions = append(definitions, documentpg.AuditDefinitions()...)
	definitions = append(definitions, mediapg.AuditDefinitions()...)
	definitions = append(definitions, exportpg.AuditDefinitions()...)
	definitions = append(definitions, trackingpg.AuditDefinitions()...)
	definitions = append(definitions, trackingpg.PolicyAuditDefinitions()...)
	definitions = append(definitions, trackingpg.GeofenceAuditDefinitions()...)
	definitions = append(definitions, trackingpg.RoutePlanAuditDefinitions()...)
	definitions = append(definitions, intelpg.AuditDefinitions()...)
	definitions = append(definitions, agreepg.AuditDefinitions()...)
	definitions = append(definitions, datapg.KeyAuditDefinitions()...)
	definitions = append(definitions, datapg.WatchAuditDefinitions()...)
	definitions = append(definitions, orgpg.ClosureReplayAuditDefinitions()...)
	definitions = append(definitions, orgpg.SuspensionAuditDefinitions()...)
	definitions = append(definitions, datapg.WatchReplayAuditDefinitions()...)
	definitions = append(definitions, billpg.VehicleSelectionAuditDefinitions()...)
	definitions = append(definitions, billpg.AdjustmentAuditDefinitions()...)
	definitions = append(definitions, billpg.StationPlanAuditDefinitions()...)
	definitions = append(definitions, connectorpg.AuditDefinitions()...)
	definitions = append(definitions, orgpg.OrganizationLifecycleAuditDefinitions()...)
	auditCatalog, err := audit.NewCatalog(definitions)
	if err != nil {
		return err
	}
	auditStore := auditpg.NewStore(o.Pool, auditCatalog)
	capabilities, err := cap.NewCatalog(CapabilityCodes())
	if err != nil {
		return err
	}
	flags := cappg.NewStore(o.Pool, capabilities, auditStore)
	roots := orgpg.NewStore(o.Pool)
	roles := accesspg.NewStore(o.Pool)
	memberStore := member.NewStore(o.Pool)
	store := &orgpg.OnboardingStore{Pool: o.Pool, Roots: roots, Memberships: memberStore, Roles: roles, Audit: auditStore, Capabilities: flags}
	allowance, err := identity.DefaultQuotaPolicy().Lookup(identity.OperationWrite)
	if err != nil {
		return err
	}
	admission, err := orgquota.New(o.Pool, o.CursorSecret, []orgquota.Definition{
		{Class: "integ.connection", Permissions: []string{"integ.connection.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Company connector configuration inherits the identity v1 write allowance. Reviewed connector payload and execution budgets are independent."},
		{Class: "import.batch", Permissions: []string{"import.batch.run"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Previews, confirmations and undoings of fuel card statements and of fueling history inherit the identity v1 write allowance. Each connection has a separate approved statement size, and a history sheet has at most 500 lines."},
		{Class: "data.key", Permissions: []string{"data.key.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Scoped key lifecycle inherits the identity v1 write allowance on each current organization/account/web axis; dataset request limits are independent."},
		{Class: "fiscal.ledger", Permissions: []string{"fiscal.ledger.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Beta ledger entries and draft preparation share the existing company write limit on all axes."},
		{Class: "fiscal.document", Permissions: []string{"fiscal.document.approve"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Legal holds on stored fiscal documents share the existing company write limit on all axes."},
		{Class: "org.setup", Permissions: []string{"org.settings.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic setup/settings only: share identity v1 write 200/hour on every axis; production measurement and cleanup activation remain mandatory."},
		{Class: "org.legal", Permissions: []string{"org.legal_entity.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic declarations only: inherit identity v1 write 200/hour on every axis; production measurement and cleanup activation remain mandatory."},
		{Class: "org.structure", Permissions: []string{"org.structure.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic structure only: inherit identity v1 write 200/hour on every axis; production measurement and cleanup activation remain mandatory."},
		{Class: "fleet.asset", Permissions: []string{"fleet.asset.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic fleet configuration inherits identity v1 write 200/hour on each current organization/account/web-or-device axis; production measurement and cleanup remain required."},
		{Class: "fleet.supplier", Permissions: []string{"fleet.supplier.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Supplier registry writes inherit the identity v1 write allowance on all three axes."},
		{Class: "fleet.assignment", Permissions: []string{"fleet.asset.assign"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic driver assignments inherit identity v1 write 200/hour on each current organization/account/web axis (a command names at most 100 employees); production measurement and cleanup remain required."},
		{Class: "fleet.reservation", Permissions: []string{"fleet.reservation.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic reservations and blocks inherit identity v1 write 200/hour on each current organization/account/web axis; production measurement and cleanup remain required."},
		{Class: "check.template", Permissions: []string{"check.template.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic checklist template and policy commands inherit identity v1 write 200/hour on each current organization/account/web axis; production measurement and cleanup remain required."},
		{Class: "check.incident", Permissions: []string{"check.incident.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic incident and damage handling steps inherit identity v1 write 200/hour on each current organization/account/web axis; production measurement and cleanup remain required."},
		{Class: "meter.review", Permissions: []string{"meter.reading.correct"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic held meter review decisions inherit identity v1 write200/hour on every current organization/account/web-or-device axis; production measurement and cleanup remain required."},
		{Class: "idn.invitation", Permissions: []string{"idn.invitation.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic invitation writes use the existing identity v1 write allowance on every axis; production measurement remains required."},
		{Class: "idn.membership", Permissions: []string{"idn.membership.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic membership lifecycle uses identity v1 write200/hour on every axis; production measurement remains required."},
		{Class: "idn.employee", Permissions: []string{"idn.employee.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic employee register only: inherit identity v1 write 200/hour on every axis; production measurement and cleanup activation remain mandatory."},
		{Class: "idn.device", Permissions: []string{"idn.credential.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic scoped device enrollment and revocation inherit identity v1 write200/hour on every axis; current source membership precedes admission and production measurement remains required."},
		{Class: "auth.delegation", Permissions: []string{"auth.delegation.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Temporary delegation of an own role inherits the identity v1 write allowance on every axis."},
		{Class: "auth.role", Permissions: []string{"auth.role.assign"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic role management only: inherit identity v1 write 200/hour on every axis; production measurement and cleanup activation remain mandatory."},
		{Class: "trip.mission", Permissions: []string{"trip.mission.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic mission create, assign and cancel commands inherit identity v1 write 200/hour on every organization/account/web axis; production measurement and cleanup remain required."},
		{Class: "trip.close", Permissions: []string{"trip.trip.close_for_other"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic supervisor trip closures and handovers (EMP-TRIP-012) inherit identity v1 write 200/hour on every organization/account/web axis; production measurement and cleanup remain required."},
		{Class: "trip.review", Permissions: []string{"trip.trip.review"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic trip review decisions inherit identity v1 write 200/hour on every organization/account/web axis; production measurement and cleanup remain required."},
		{Class: "support.consent", Permissions: []string{"back.support.approve"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic support consent inherits the identity v1 write allowance on each axis."},
		{Class: "budget.line", Permissions: []string{"budg.budget.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic budget line creation inherits the identity v1 write allowance on all three axes."},
		{Class: "expense.review", Permissions: []string{"exp.expense.review", "exp.expense.record"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Direct expense decisions and corrections inherit the synthetic identity v1 write allowance."},
		{Class: "fueling.review", Permissions: []string{"fuel.fueling.review", "fuel.fueling.amend"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Fueling review decisions inherit the existing synthetic identity v1 write allowance."},
		{Class: "fin.payment", Permissions: []string{"fin.payment.record"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Recorded reimbursements, advances, payments to suppliers and their reversals inherit the identity v1 write allowance on all three axes."},
		{Class: "fin.period", Permissions: []string{"fin.period.close", "fin.period.reopen"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic period lock, reopen and re-lock commands inherit identity v1 write 200/hour on every organization/account/web axis; production measurement and cleanup remain required."},
		{Class: "rpt.export", Permissions: []string{"rpt.export.run"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic export requests inherit identity v1 write 200/hour on every organization/account/web axis besides the three-open-job limit; production measurement and cleanup remain required."},
		{Class: "org.lifecycle", Permissions: []string{"org.lifecycle.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Reviewed owner-only lifecycle commands use the existing synthetic identity write allowance."},
		{Class: "org.ownership_transfer", Permissions: []string{"org.ownership.transfer", "org.ownership.respond"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic ownership transfer only: inherit identity v1 write 200/hour on every axis; production measurement and cleanup activation remain mandatory."},
		{Class: "subs.plan", Permissions: []string{"subs.plan.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic plan vehicle selection inherits the reviewed identity write ceiling on each axis."},
		{Class: "doc.document", Permissions: []string{"doc.document.attach", "doc.document.confer", "doc.document.allocate"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic document upload sessions inherit identity v1 write 200/hour on every axis; byte transfers keep the orgmedia slot limits and production measurement remains required."},
		{Class: "gps.geofence", Permissions: []string{"gps.geofence.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic geofence management inherits identity v1 write 200/hour on every organization/account/web axis; production measurement remains required."},
		{Class: "route.plan", Permissions: []string{"route.plan.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic route plan revisions inherit identity v1 write 200/hour on every organization/account/web axis; production measurement remains required."},
		{Class: "stock.tank", Permissions: []string{"stock.tank.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic fuel tank configuration inherits identity v1 write 200/hour on every axis; production measurement remains required."},
		{Class: "stock.movement", Permissions: []string{"stock.movement.record"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic internal stock movements inherit identity v1 write 200/hour on every axis; production measurement remains required."},
		{Class: "maint.plan", Permissions: []string{"maint.plan.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic preventive maintenance and compliance updates inherit identity v1 write 200/hour on every axis; production measurement remains required."},
		{Class: "maint.request", Permissions: []string{"maint.request.create"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Own trip reports use the existing synthetic 200/hour write limit on all axes. Production sizing requires measurement."},
		{Class: "trip.driver", Permissions: []string{"trip.trip.start"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Assigned driver reservation requests and cancellations use the synthetic 200/hour write limit on all axes. Production sizing requires measurement."},
		{Class: "maint.workorder", Permissions: []string{"maint.workorder.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic work order management inherits identity v1 write 200/hour on every axis; production measurement remains required."},
		{Class: "maint.review", Permissions: []string{"maint.workorder.review"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic work order review decisions inherit identity v1 write 200/hour on every axis; production measurement remains required."},
		{Class: "find.finding", Permissions: []string{"find.finding.resolve"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic finding review decisions and detection runs inherit identity v1 write 200/hour on every axis; production measurement remains required."},
		{Class: "org.group", Permissions: []string{"org.group.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic multi-CNPJ consolidation grant management inherits identity v1 write 200/hour on every axis; production measurement remains required."},
		{Class: "agree.agreement", Permissions: []string{"agree.agreement.manage"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic station agreement proposals and lifecycle commands inherit identity v1 write 200/hour on every axis; production measurement remains required."},
		{Class: "agree.authorization", Permissions: []string{"agree.authorization.issue"}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic bounded fueling authorization issuance and cancellation inherit identity v1 write 200/hour on every axis; production measurement remains required."},
	})
	if err != nil {
		return err
	}
	gateway := orgapi.Gateway{Pilot: orgpg.PilotLookup(o.Pool), Enabled: true, Origin: o.Origin, CursorSecret: o.CursorSecret, Now: time.Now, WriteAdmission: admission}
	entitlements := accesspg.PilotEntitlements{Enabled: true, Catalog: capabilities, States: flags}
	plans := billpg.EntitlementStore{Pool: o.Pool, Capabilities: capabilities, Now: time.Now}
	if o.BillingEnabled {
		entitlements.Plans = plans
		flags.PlanWrites = plans
	}
	authorization := access.Authorization{Source: roles, Capabilities: entitlements, Records: orgweb.SetupRecords{}, Now: time.Now}
	// The company lifecycle reads the same store with the routes closed.
	workspace := fiscalpg.Store{Reads: fiscalpg.NewReadSlots(), Periods: reviewpg.PeriodGate{}, Pool: o.Pool, Audit: auditStore, Billing: o.FiscalBilling, BetaWrites: !o.PilotOnly, Authority: orgpg.FiscalAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}}
	var features []string
	if o.Fiscal {
		workspace = workspace.WithStatementSecret(o.CursorSecret)
		features = append(features, "fiscal")
		if o.FiscalBilling != nil {
			if err := fiscalweb.RegisterMachine(router, workspace, gateway); err != nil {
				return err
			}
		}
		if err := fiscalweb.Register(router, workspace, cookies, gateway, authorization); err != nil {
			return err
		}
		files, err := fiscalArchiveFiles(o)
		if err != nil {
			return err
		}
		stored := fiscalpg.ArchiveStore{Store: workspace, Files: files, Term: archive.Term(o.FiscalArchiveMonths)}
		if err := fiscalweb.RegisterArchive(router, stored, cookies, gateway, authorization); err != nil {
			return err
		}
		if err := fiscalweb.RegisterAccountant(router, workspace, cookies, gateway, authorization); err != nil {
			return err
		}
	}
	billingOverview := billpg.OverviewStore{Pool: o.Pool, Capabilities: capabilities, BillingEnabled: o.BillingEnabled,
		Authority: orgpg.SubscriptionAuthority{Memberships: memberStore, Roles: roles}}
	if err := billweb.RegisterPlanOverview(router, billingOverview, cookies, gateway, authorization); err != nil {
		return err
	}
	keyVerifier, err := datadomain.NewKeyVerifier(o.CursorSecret)
	if err != nil {
		return err
	}
	dataAuthority := orgpg.DataKeyAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}
	keyStore := datapg.KeyStore{Pool: o.Pool, Audit: auditStore, Verifier: keyVerifier, Authority: dataAuthority}
	if err := dataweb.RegisterKeys(router, keyStore, cookies, gateway, authorization); err != nil {
		return err
	}
	usage := datapg.UsageStore{Pool: o.Pool, Plans: plans, Flags: flags, Authority: dataAuthority, Enabled: o.BillingEnabled}
	if err := dataweb.RegisterUsage(router, usage, cookies, gateway, authorization); err != nil {
		return err
	}
	watches := datapg.WatchStore{Pool: o.Pool, Plans: plans, Authority: dataAuthority, Audit: auditStore, Now: time.Now, Enabled: o.BillingEnabled}
	if err := dataweb.RegisterWatches(router, watches, cookies, gateway, authorization); err != nil {
		return err
	}
	if o.BillingEnabled {
		keyAccess := datapg.KeyAccess{Pool: o.Pool, Entitlements: flags, Verifier: keyVerifier}
		meter := datapg.UsageMeter{Keys: keyAccess, Plans: plans}
		dataweb.RegisterRegionalSeries(router, datapg.RegionalSeries{Meter: meter, CursorSecret: o.CursorSecret})
	}
	connections := connectorpg.Store{Pool: o.Pool, Audit: auditStore,
		Access:    connectorpg.Access{Pool: o.Pool, Flags: flags},
		Authority: orgpg.ConnectorAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}}
	if err := connectorweb.Register(router, connections, cookies, gateway, authorization); err != nil {
		return err
	}
	if err := connectorweb.RegisterStatements(router, connections, cookies, gateway, authorization); err != nil {
		return err
	}
	if err := orgweb.Register(router, org.Onboarding{Enabled: true, PilotOnly: o.PilotOnly, Repository: store, NewID: jobs.NewUUIDv4}, cookies, gateway, authorization, roots, creationAdmission(o)); err != nil {
		return err
	}
	if err := orgweb.RegisterCreatedSetups(router, true, store, cookies); err != nil {
		return err
	}
	legal := &orgpg.LegalStore{Pool: o.Pool, Memberships: store.Memberships, Roles: roles, Audit: auditStore, Capabilities: flags}
	legalAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: orgweb.LegalRecords{}, Now: time.Now}
	if err := orgweb.RegisterLegal(router, org.LegalService{Enabled: true, Repository: legal, NewID: jobs.NewUUIDv4}, cookies, gateway, legalAuthorization, roots, legal); err != nil {
		return err
	}
	units := &orgpg.UnitStore{Pool: o.Pool, Memberships: store.Memberships, Roles: roles, Audit: auditStore, Capabilities: flags}
	unitAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: orgweb.UnitRecords{}, Now: time.Now}
	if err := orgweb.RegisterUnits(router, org.UnitService{Enabled: true, Repository: units, NewID: jobs.NewUUIDv4}, cookies, gateway, unitAuthorization, roots, units); err != nil {
		return err
	}
	fleetAuthority := &orgpg.FleetAuthority{Memberships: store.Memberships, Roles: roles, Capabilities: flags}
	// BR-FLEET-010 (EDR-206): a trip in progress and a work order that did not
	// end are the open work of an asset.
	assets := &fleetpg.AssetStore{Pool: o.Pool, Authority: fleetAuthority, Audit: auditStore, NewID: jobs.NewUUIDv4, OpenWork: fleetapp.OpenWorkSources{trippg.OpenWork{}, maintpg.OpenWork{}}, ActiveUse: trippg.ActiveUse{}, MaintenanceHolds: maintpg.MaintenanceHolds{}, ChecklistBlocks: maintpg.ChecklistBlocks{}}
	if o.BillingEnabled {
		assets.VehicleSlots = plans
		assets.LifecycleJobs = connectorpg.FleetWebhooks{}
	}
	// EMP-AUTH-006: structural grants on an asset resolve its current
	// allocation through the FLEET-005 port, in Prepare and in the transaction.
	assetStructure := &orgpg.ResourceStructure{Kind: orgpg.AssetStructure, Pool: o.Pool, Allocations: assets}
	fleetAuthority.Structure = assetStructure
	// EMP-FLEET-006: SELF grants cover the assets assigned to the member,
	// through the same Fleet port in Prepare and in the transaction.
	assetAssignee := &orgpg.ResourceAssignee{Pool: o.Pool, Assignments: assets}
	fleetAuthority.Assignee = assetAssignee
	selections := billpg.VehicleSelectionStore{Enabled: o.BillingEnabled, Pool: o.Pool, Fleet: assets, Audit: auditStore, NewID: jobs.NewUUIDv4,
		Authority: orgpg.SubscriptionAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}}
	if err := billweb.RegisterVehicleSelection(router, selections, cookies, gateway, authorization); err != nil {
		return err
	}

	assetAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: fleetweb.FleetRecords{}, Structure: assetStructure, Assignee: assetAssignee, Now: time.Now}
	if err := fleetweb.RegisterAssets(router, fleetapp.AssetService{Enabled: true, Repository: assets, NewID: jobs.NewUUIDv4}, cookies, gateway, assetAuthorization); err != nil {
		return err
	}
	if err := fleetweb.RegisterAssetLifecycle(router, fleetapp.AssetLifecycleService{Enabled: true, Repository: assets}, cookies, gateway, assetAuthorization); err != nil {
		return err
	}
	// EMP-FLEET-005 history reads; the same store is the snapshot port that
	// record-creating modules call (no producer is wired before them).
	if err := fleetweb.RegisterAssetAllocations(router, fleetapp.AllocationHistoryService{Enabled: true, Repository: assets}, cookies, gateway, assetAuthorization); err != nil {
		return err
	}
	// EMP-FLEET-006 assignment commands and reads on the same store.
	if err := fleetweb.RegisterAssetAssignments(router, fleetapp.AssignmentService{Enabled: true, Repository: assets, NewID: jobs.NewUUIDv4}, cookies, gateway, assetAuthorization); err != nil {
		return err
	}
	// EMP-FLEET-011 implement attachments under fresh fleet.asset.manage.
	if err := fleetweb.RegisterAssetAttachments(router, fleetapp.AttachmentService{Enabled: true, Repository: assets, NewID: jobs.NewUUIDv4}, cookies, gateway, assetAuthorization); err != nil {
		return err
	}
	// EMP-FLEET-008 transfers between units and cost centres.
	if err := fleetweb.RegisterAssetTransfers(router, fleetapp.TransferService{Enabled: true, Repository: assets}, cookies, gateway, assetAuthorization); err != nil {
		return err
	}
	// EMP-FLEET-004 how each asset is held, from whom and until when.
	if err := fleetweb.RegisterAssetTenures(router, fleetapp.TenureService{Enabled: true, Repository: assets}, cookies, gateway, assetAuthorization); err != nil {
		return err
	}
	// EMP-FLEET-009 the organization's own suppliers.
	suppliers := fleetpg.SupplierStore{Pool: o.Pool, Audit: auditStore, Authority: orgpg.SupplierAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}}
	if err := fleetweb.RegisterSuppliers(router, suppliers, cookies, gateway, access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Now: time.Now}); err != nil {
		return err
	}
	// EMP-FLEET-007 reservations, blocks and the availability read.
	if err := fleetweb.RegisterAssetReservations(router, fleetapp.ReservationService{Enabled: true, Repository: assets, NewID: jobs.NewUUIDv4}, cookies, gateway, assetAuthorization); err != nil {
		return err
	}
	// EMP-CHECK-001 checklist templates (organization target) and the
	// applicable template of an asset (fleet.asset.read on the asset).
	checklists := &maintpg.ChecklistStore{Pool: o.Pool, Authority: &orgpg.ChecklistAuthority{Memberships: store.Memberships, Roles: roles, Capabilities: flags, Structure: assetStructure, Assignee: assetAssignee}, Audit: auditStore}
	templateAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: maintweb.ChecklistRecords{}, Now: time.Now}
	applicableAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: maintweb.ChecklistRecords{}, Structure: assetStructure, Assignee: assetAssignee, Now: time.Now}
	if err := maintweb.RegisterChecklists(router, maintapp.ChecklistService{Enabled: true, Repository: checklists, NewID: jobs.NewUUIDv4}, cookies, gateway, templateAuthorization, applicableAuthorization); err != nil {
		return err
	}
	// EMP-CHECK-003 (EDR-241): report handling and reads; structural grants
	// resolve through the report's stored asset, unit and cost centre.
	incidentStructure := &orgpg.ResourceStructure{Kind: orgpg.IncidentStructure, Pool: o.Pool}
	incidents := &maintpg.IncidentStore{WorkOrders: true, Pool: o.Pool, Authority: &orgpg.IncidentAuthority{Memberships: store.Memberships, Roles: roles, Capabilities: flags, Structure: incidentStructure}, Audit: auditStore}
	incidentQueue := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: maintweb.IncidentRecords{}, Now: time.Now}
	incidentReports := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: maintweb.IncidentRecords{}, Structure: incidentStructure, Now: time.Now}
	if err := maintweb.RegisterIncidents(router, maintapp.IncidentService{Enabled: true, Repository: incidents}, cookies, gateway, incidentQueue, incidentReports, incidentQueue); err != nil {
		return err
	}
	// EMP-CHECK-002 (EDR-285): a run is read on its asset with the applicable
	// read's authorization; a blocking run is released under fresh
	// check.incident.manage through the run's stored snapshot.
	runStructure := &orgpg.ResourceStructure{Kind: orgpg.ChecklistRunStructure, Pool: o.Pool}
	runs := &maintpg.RunStore{Pool: o.Pool, Authority: &orgpg.RunCompanyAuthority{Memberships: store.Memberships, Roles: roles, Capabilities: flags, AssetStructure: assetStructure, Assignee: assetAssignee, RunStructure: runStructure}, Audit: auditStore}
	runRelease := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: maintweb.IncidentRecords{}, Structure: runStructure, Now: time.Now}
	// EMP-CHECK-004 (EDR-328): the run queue under the incident queue's
	// authorization (check.incident.manage on the organization).
	if err := maintweb.RegisterRuns(router, maintapp.RunService{Enabled: true, Repository: runs}, cookies, gateway, applicableAuthorization, runRelease, incidentQueue); err != nil {
		return err
	}
	centres := &orgpg.CostCentreStore{Pool: o.Pool, Memberships: store.Memberships, Roles: roles, Audit: auditStore, Capabilities: flags}
	centreAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: orgweb.StructureRecords{}, Now: time.Now}
	if err := orgweb.RegisterCostCentres(router, org.CostCentreService{Enabled: true, Repository: centres, NewID: jobs.NewUUIDv4}, cookies, gateway, centreAuthorization, roots, centres); err != nil {
		return err
	}
	teams := &orgpg.TeamStore{Pool: o.Pool, Memberships: store.Memberships, Roles: roles, Audit: auditStore, Capabilities: flags}
	if err := orgweb.RegisterTeams(router, org.TeamService{Enabled: true, Repository: teams, NewID: jobs.NewUUIDv4}, cookies, gateway, centreAuthorization, roots, teams); err != nil {
		return err
	}

	settings := &orgpg.SettingsStore{Pool: o.Pool, Memberships: store.Memberships, Roles: roles, Audit: auditStore, Capabilities: flags}
	contexts := &orgpg.AccountContextStore{Pool: o.Pool, Memberships: store.Memberships, Roles: roles, Capabilities: flags, Settings: settings}
	if o.BillingEnabled {
		contexts.Plans = plans
	}
	if err := orgweb.RegisterAccountContexts(router, true, contexts, cookies, features...); err != nil {
		return err
	}
	settingsAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: orgweb.SettingsRecords{}, Now: time.Now}
	if err := orgweb.RegisterSettings(router, org.SettingsService{Enabled: true, Repository: settings}, cookies, gateway, settingsAuthorization, roots); err != nil {
		return err
	}

	employees := &member.EmployeeStore{Pool: o.Pool, Authority: &orgpg.EmployeeAuthority{Memberships: store.Memberships, Roles: roles, Capabilities: flags}, Audit: auditStore}
	employeeAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: memberweb.EmployeeRecords{}, Now: time.Now}
	if err := memberweb.RegisterEmployees(router, memberapp.EmployeeService{Enabled: true, Repository: employees, NewID: jobs.NewUUIDv4}, cookies, gateway, employeeAuthorization, roots, employees); err != nil {
		return err
	}
	// EMP-IDN-014 licence categories, last valid day and the derived answer.
	if err := memberweb.RegisterDriverProfiles(router, memberapp.DriverProfileService{Enabled: true, Repository: employees}, cookies, gateway, employeeAuthorization, employees); err != nil {
		return err
	}

	secretFactory, err := member.InvitationSecretFactory(o.CursorSecret)
	if err != nil {
		return err
	}
	invitations := &member.InvitationStore{Pool: o.Pool, Memberships: store.Memberships, Authority: &orgpg.InvitationAuthority{Memberships: store.Memberships, Roles: roles, Capabilities: flags, Settings: settings}, Audit: auditStore}
	invitationAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: memberweb.InvitationRecords{}, Now: time.Now}
	if err := memberweb.RegisterInvitations(router, memberapp.InvitationService{Enabled: true, Repository: invitations, NewID: jobs.NewUUIDv4, NewSecret: secretFactory}, cookies, gateway, invitationAuthorization, roots); err != nil {
		return err
	}

	redemption := &member.RedemptionStore{Pool: o.Pool, Authority: &orgpg.RedemptionAuthority{Roles: roles, Capabilities: flags, Settings: settings}, Managers: invitations.Authority, Memberships: memberStore, Roles: roles, Audit: auditStore, Secret: append([]byte(nil), o.CursorSecret...), NewID: jobs.NewUUIDv4}
	if e := memberweb.RegisterRedemption(router, true, redemption, cookies, gateway, invitationAuthorization, roots, failedInvitationAdmission(o), identityhttp.Resolver{TrustedProxies: o.TrustedProxies}.ClientIP); e != nil {
		return e
	}

	membershipAccess := &member.MembershipAccessStore{Pool: o.Pool, Authority: &orgpg.MembershipAccessAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}, Memberships: memberStore, Periods: roles, Audit: auditStore, Owners: roles}
	membershipAccessAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: memberweb.MembershipAccessRecords{}, Now: time.Now}
	if e := memberweb.RegisterMembershipAccess(router, memberapp.MembershipAccessService{Enabled: true, Repository: membershipAccess}, cookies, gateway, membershipAccessAuthorization, roots); e != nil {
		return e
	}

	// EMP-TRIP-018 (EDR-260): trips in progress are open responsibilities.
	openWork := memberapp.OpenWorks{trippg.MembershipOpenWork{}, fleetpg.MembershipOpenWork{}, fuelpg.MembershipOpenWork{}, expensepg.MembershipOpenWork{}, accesspg.MembershipOpenWork{}}
	offboarding := &member.OffboardingStore{Pool: o.Pool, Authority: &orgpg.OffboardingAuthority{MembershipAccessAuthority: orgpg.MembershipAccessAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}}, Memberships: memberStore, Audit: auditStore, Work: openWork, Owners: roles}
	if e := memberweb.RegisterOffboarding(router, memberapp.OffboardingService{Enabled: true, Repository: offboarding}, cookies, gateway, membershipAccessAuthorization, roots); e != nil {
		return e
	}

	rehire := &member.RehireStore{Pool: o.Pool, Employees: memberStore, Authority: &orgpg.RehireAuthority{MembershipAccessAuthority: orgpg.MembershipAccessAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}}, Audit: auditStore}
	if e := memberweb.RegisterRehire(router, memberapp.RehireService{Enabled: true, Repository: rehire}, cookies, gateway, membershipAccessAuthorization, roots); e != nil {
		return e
	}

	employeeMerge := &member.EmployeeMergeStore{Pool: o.Pool, Authority: &orgpg.EmployeeMergeAuthority{MembershipAccessAuthority: orgpg.MembershipAccessAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}}, Teams: orgpg.EmployeeMergeTeamProjector{NewID: jobs.NewUUIDv4}, Audit: auditStore}
	mergeAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: memberweb.EmployeeMergeRecords{}, Now: time.Now}
	if e := memberweb.RegisterEmployeeMerge(router, memberapp.EmployeeMergeService{Enabled: true, Repository: employeeMerge}, cookies, gateway, mergeAuthorization, roots); e != nil {
		return e
	}
	deviceStore := &member.DeviceStore{Pool: o.Pool, Authority: &orgpg.DeviceAuthority{OffboardingAuthority: orgpg.OffboardingAuthority{MembershipAccessAuthority: orgpg.MembershipAccessAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}}}, Audit: auditStore, Capabilities: flags, Limit: deviceLimit, NewID: jobs.NewUUIDv4}
	deviceAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: memberweb.DeviceRecords{}, Now: time.Now}
	origin, e := url.Parse(o.Origin)
	if e != nil {
		return memberapp.ErrRegisterUnavailable
	}
	if e := memberweb.RegisterDevices(router, true, deviceStore, cookies, gateway, deviceAuthorization, roots, o.Accounts, proofauth.Verifier{Pool: o.Pool, Authority: origin.Host, Now: time.Now}); e != nil {
		return e
	}
	meterAuthority := &orgpg.MeterAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Devices: deviceStore, Structure: assetStructure, Assignee: assetAssignee}
	// Held readings resolve their stored asset/unit snapshot (07-permissions example 3).
	heldStructure := &orgpg.ResourceStructure{Kind: orgpg.HeldMeterReadingStructure, Pool: o.Pool}
	var plausibility *meterdomain.Plausibility
	if !o.MeterPlausibilityOff {
		policy := meterdomain.DefaultPlausibility()
		plausibility = &policy
	}
	reviews := &fleetpg.MeterReviewStore{Pool: o.Pool, Plausibility: plausibility, Authority: &orgpg.MeterReviewAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Structure: heldStructure}, Audit: auditStore, NewID: jobs.NewUUIDv4,
		ConfirmSource: func(ctx context.Context, tx pgx.Tx, s syncapp.Source) (time.Time, error) {
			_, now, err := deviceStore.CheckCurrentDeviceTx(ctx, tx, s.Scope, s.Actor, s.MembershipID, s.EnrollmentID)
			return now, err
		},
	}
	// EMP-METER-004: the fueling and trip stores answer the approved-parent
	// port (EMP-TRIP-015, B-BR-EMP-368); no recalculation consumer exists, so
	// nothing is published (EDR-189).
	meters := &fleetpg.MeterStore{Pool: o.Pool, Authority: meterAuthority, Audit: auditStore, Reviews: reviews, Plausibility: plausibility,
		Parents: fleetpg.MeterParentSet{&fuelpg.Store{Allocations: assets}, &trippg.Store{}}}
	if err := fleetweb.RegisterMeters(router, fleetapp.MeterService{Enabled: true, Repository: meters, NewID: jobs.NewUUIDv4}, cookies, gateway, assetAuthorization); err != nil {
		return err
	}
	if err := fleetweb.RegisterMeterCorrections(router, fleetapp.MeterCorrectionService{Enabled: true, Repository: meters, NewID: jobs.NewUUIDv4}, cookies, gateway, assetAuthorization); err != nil {
		return err
	}
	reviewAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: fleetweb.MeterReviewRecords{}, Structure: heldStructure, Now: time.Now}
	if err := fleetweb.RegisterMeterReviews(router, fleetapp.MeterReviewService{Enabled: true, Repository: reviews}, cookies, gateway, reviewAuthorization); err != nil {
		return err
	}
	if err := registerIntake(router, o, deviceStore, meters, assets, incidents, auditStore, auditCatalog); err != nil {
		return err
	}

	periodAuthority := &orgpg.PeriodAuthority{Memberships: store.Memberships, Roles: roles, Capabilities: flags}
	periods := &reviewpg.PeriodStore{Pool: o.Pool, Authority: periodAuthority, Audit: auditStore}
	// EMP-APPR-002 the amounts from which a cost needs another approval.
	approvalLimits := reviewpg.PolicyStore{Pool: o.Pool, Authority: periodAuthority, Audit: auditStore}
	if err := reviewweb.RegisterApprovalPolicy(router, approvalLimits, cookies, gateway, access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Now: time.Now}); err != nil {
		return err
	}
	periodAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: reviewweb.PeriodRecords{}, Now: time.Now}
	if err := reviewweb.RegisterPeriods(router, reviewapp.PeriodService{Enabled: true, Repository: periods, NewID: jobs.NewUUIDv4}, cookies, gateway, periodAuthorization); err != nil {
		return err
	}

	noticeStore, err := registerNotices(router, o, cookies, gateway, roles, allowance)
	if err != nil {
		return err
	}
	redemption.Notices = noticeStore
	// B-BR-EMP-845: the author reads that a record was returned or rejected.
	decisions := reviewpg.DecisionNotices{Notices: noticeStore}
	returns := reviewpg.ReturnStore{Pool: o.Pool, Authority: periodAuthority}
	if err := reviewweb.RegisterReturns(router, returns, cookies, gateway, access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Now: time.Now}); err != nil {
		return err
	}

	// EMP-TRIP-004 (EDR-222): the reviewer read and decision on a stored
	// trip, structural grants through the trip's stored snapshot.
	tripStructure := &orgpg.ResourceStructure{Kind: orgpg.TripStructure, Pool: o.Pool}
	// EMP-TRIP-016 (EDR-232): decisions read the period of the stored start
	// reporting day through the APPR-006 gate.
	// EMP-TRIP-015 (EDR-236/237): the same authority proves amendments and the
	// meter store supersedes an approved amendment's readings.
	tripReviewAuthority := &orgpg.TripReviewAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Structure: tripStructure}
	tripReviews := &trippg.ReviewStore{Pool: o.Pool, Authority: tripReviewAuthority, Audit: auditStore, Periods: reviewpg.PeriodGate{}, Amenders: tripReviewAuthority, Readings: meters, Notices: decisions}
	tripReviewAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: tripweb.ReviewRecords{}, Structure: tripStructure, Now: time.Now}
	if err := tripweb.RegisterReview(router, tripapp.ReviewService{Enabled: true, Repository: tripReviews, NewID: jobs.NewUUIDv4}, cookies, gateway, tripReviewAuthorization); err != nil {
		return err
	}
	// EMP-TRIP-006 (EDR-419): the list of every trip and one trip's timeline
	// under trip.trip.read through the same trip structure.
	tripRecords := &trippg.RecordsStore{Pool: o.Pool, Authority: tripReviewAuthority, Reports: incidents, Implements: trippg.StartImplements{Trips: &trippg.Store{}, Attachments: assets}}
	tripRecordsAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: tripweb.TripRecords{}, Structure: tripStructure, Now: time.Now}
	if err := tripweb.RegisterRecords(router, tripapp.RecordsService{Enabled: true, Repository: tripRecords}, cookies, gateway, tripRecordsAuthorization); err != nil {
		return err
	}
	// EMP-TRIP-014 (EDR-259): the supervisor closure and the open-trip list
	// under trip.trip.close_for_other through the same trip structure.
	tripClosures := &trippg.ClosureStore{Pool: o.Pool, Authority: tripReviewAuthority, Audit: auditStore}
	tripClosureAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: tripweb.ClosureRecords{}, Structure: tripStructure, Now: time.Now}
	if err := tripweb.RegisterClosure(router, tripapp.ClosureService{Enabled: true, Repository: tripClosures}, cookies, gateway, tripClosureAuthorization); err != nil {
		return err
	}
	// EMP-TRIP-012 (EDR-255): the supervisor handover and the organization's
	// handover list under trip.trip.close_for_other through the same trip
	// structure; the receiver's own open trips under trip.trip.start.
	tripHandovers := &trippg.HandoverStore{Pool: o.Pool, Authority: &orgpg.TripHandoverAuthority{Review: tripReviewAuthority, Assignments: assets}, Audit: auditStore}
	tripHandoverAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: tripweb.HandoverRecords{}, Structure: tripStructure, Now: time.Now}
	if err := tripweb.RegisterHandover(router, tripapp.HandoverService{Enabled: true, Repository: tripHandovers}, cookies, gateway, tripHandoverAuthorization); err != nil {
		return err
	}
	if err := tripweb.RegisterOwnReview(router, tripapp.OwnReviewService{Enabled: true, Repository: tripHandovers}, cookies, gateway, tripHandoverAuthorization); err != nil {
		return err
	}
	// EMP-TRIP-010 (EDR-309): the member's planned-versus-observed read of an
	// own trip under the same own-trips policy and authority.
	tripStops := &trippg.StopsStore{Pool: o.Pool, Authority: tripHandovers.Authority}
	if err := tripweb.RegisterStops(router, tripapp.StopsService{Enabled: true, Repository: tripStops}, cookies, gateway, tripHandoverAuthorization); err != nil {
		return err
	}
	// EMP-TRIP-007 (EDR-263): held trip facts resolved once under
	// trip.trip.review; structure through the held fact (HeldTripStructure);
	// an accepted start's reading through the meter review store.
	heldTripStructure := &orgpg.ResourceStructure{Kind: orgpg.HeldTripStructure, Pool: o.Pool}
	conflicts := &trippg.ConflictStore{Pool: o.Pool, Authority: &orgpg.TripConflictAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Structure: heldTripStructure},
		Audit: auditStore, Allocations: assets, Readings: reviews}
	conflictAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: tripweb.ConflictRecords{}, Structure: heldTripStructure, Now: time.Now}
	if err := tripweb.RegisterConflicts(router, tripapp.ConflictService{Enabled: true, Repository: conflicts}, cookies, gateway, conflictAuthorization); err != nil {
		return err
	}
	// B-BR-EMP-637: held fuelings and direct expenses resolved once, each under
	// its own review permission; an accepted one uses the ordinary inserts.
	heldCostStructure := &orgpg.ResourceStructure{Kind: orgpg.HeldCostStructure, Pool: o.Pool}
	costStore := &expensepg.Store{Allocations: assets, NewID: jobs.NewUUIDv4}
	heldCosts := &heldpg.Store{Pool: o.Pool, Authority: orgpg.HeldCostAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Structure: heldCostStructure}, Audit: auditStore,
		Fuelings: fuelpg.HeldFuelings{Store: &fuelpg.Store{Allocations: assets, Prices: intelpg.PriceWriter{}}, Readings: meters, Reviewed: reviews, Costs: costStore},
		Expenses: expensepg.HeldExpenses{Store: costStore, Lifecycle: meters}}
	heldCostAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: heldweb.Records{}, Structure: heldCostStructure, Now: time.Now}
	if err := heldweb.Register(router, heldapp.Service{Enabled: true, Repository: heldCosts}, cookies, gateway, heldCostAuthorization); err != nil {
		return err
	}
	budgetAuthority := orgpg.BudgetAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}
	budgetLines := budgetpg.Store{Pool: o.Pool, Audit: auditStore, Authority: budgetAuthority}
	budgetAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Now: time.Now}
	support := supportpg.Store{Pool: o.Pool, Audit: auditStore, Authority: orgpg.SupportAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}}
	if err := supportweb.Register(router, support, cookies, gateway, budgetAuthorization); err != nil {
		return err
	}
	if err := budgetweb.Register(router, budgetLines, cookies, gateway, budgetAuthorization); err != nil {
		return err
	}
	// EMP-BUDG-004 the rule that lets an approval pass a line, and its uses.
	if err := budgetweb.RegisterOverruns(router, budgetLines, cookies, gateway, budgetAuthorization); err != nil {
		return err
	}
	budgetExceptions := budgetpg.Exceptions{Pool: o.Pool, Authority: budgetAuthority}
	expenseStructure := &orgpg.ResourceStructure{Kind: orgpg.ExpenseReviewStructure, Pool: o.Pool}
	costLinks := trippg.CostLinks{Store: &trippg.Store{}}
	expenseReviews := expensepg.ReviewStore{Pool: o.Pool, Notices: decisions, Budgets: budgetExceptions, Trips: costLinks, Audit: auditStore, Periods: reviewpg.PeriodGate{}, Levels: reviewpg.Levels{},
		Authority: orgpg.ExpenseReviewAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Structure: expenseStructure}}
	expenseAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Structure: expenseStructure, Now: time.Now}
	if err := expenseweb.RegisterReview(router, expenseReviews, cookies, gateway, expenseAuthorization); err != nil {
		return err
	}
	// EMP-EXP-006 one expense divided among cost centres or vehicles.
	if err := expenseweb.RegisterSplit(router, expenseReviews, cookies, gateway, budgetAuthorization); err != nil {
		return err
	}
	// EMP-EXP-003 the categories of the company and the one of each expense.
	if err := expenseweb.RegisterCategories(router, expenseReviews, cookies, gateway, budgetAuthorization, expenseAuthorization); err != nil {
		return err
	}
	fuelingStructure := &orgpg.ResourceStructure{Kind: orgpg.FuelingReviewStructure, Pool: o.Pool}
	fuelingAuthority := orgpg.FuelingReviewAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Structure: fuelingStructure}
	fuelingReviews := fuelpg.ReviewStore{Pool: o.Pool, Prices: intelpg.PriceWriter{}, Notices: decisions, Budgets: budgetExceptions, Trips: costLinks, Audit: auditStore, Periods: reviewpg.PeriodGate{}, Levels: reviewpg.Levels{}, Authority: fuelingAuthority}
	fuelingAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Structure: fuelingStructure, Now: time.Now}
	if err := fuelweb.RegisterReview(router, fuelingReviews, cookies, gateway, fuelingAuthorization); err != nil {
		return err
	}
	// EMP-FUEL-004 the supplier where a fueling happened.
	if err := fuelweb.RegisterPlace(router, fuelingReviews, cookies, gateway, access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Now: time.Now}); err != nil {
		return err
	}
	// EMP-IMPORT-004 fuelings the company declares from before Abastevo.
	histories := fuelpg.HistoryStore{Pool: o.Pool, Authority: fuelingAuthority, Audit: auditStore}
	if err := fuelweb.RegisterHistory(router, histories, cookies, gateway, access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Now: time.Now}); err != nil {
		return err
	}
	// EMP-GPS-012 (EDR-281/282): recorded tracks only under gps.track.read
	// through the trip's stored structure; every page is recorded in the
	// PRIV-005 access log before it is served.
	tracks := &trackingpg.TrackStore{Pool: o.Pool, Authority: &orgpg.TrackAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Structure: tripStructure},
		Access: auditpg.AccessLog{Runner: auditStore}, NewID: jobs.NewUUIDv4}
	trackAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: trackingweb.TrackRecords{}, Structure: tripStructure, Now: time.Now}
	if err := trackingweb.RegisterTrack(router, trackingapp.TrackService{Enabled: true, Repository: tracks}, cookies, gateway, trackAuthorization, tracks); err != nil {
		return err
	}
	// Tracking policy writer (EDR-302/303): fresh org.settings.manage and
	// org.settings.read over the organization itself.
	trackingPolicies := &trackingpg.PolicyStore{Pool: o.Pool, Authority: &orgpg.TrackingPolicyAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}, Audit: auditStore}
	policyAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: trackingweb.PolicyRecords{}, Now: time.Now}
	if err := trackingweb.RegisterPolicy(router, trackingapp.PolicyService{Enabled: true, Repository: trackingPolicies}, cookies, gateway, policyAuthorization); err != nil {
		return err
	}
	// EMP-GPS-007 / 009 / 013 / 014 / ROUTE-002..008 F5 live navigation & operations.
	livePositions := &trackingpg.LiveStore{Pool: o.Pool, Authority: &orgpg.LiveAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Structure: tripStructure},
		Access: auditpg.AccessLog{Runner: auditStore}, NewID: jobs.NewUUIDv4}
	liveAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: trackingweb.LiveRecords{}, Structure: tripStructure, Now: time.Now}
	if err := trackingweb.RegisterLive(router, trackingapp.LiveService{Enabled: true, Repository: livePositions}, cookies, gateway, liveAuthorization, tracks); err != nil {
		return err
	}
	replays := &trackingpg.ReplayStore{Pool: o.Pool, Authority: &orgpg.TrackAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Structure: tripStructure},
		Access: auditpg.AccessLog{Runner: auditStore}, NewID: jobs.NewUUIDv4}
	if err := trackingweb.RegisterReplay(router, trackingapp.ReplayService{Enabled: true, Repository: replays}, cookies, gateway, trackAuthorization, tracks); err != nil {
		return err
	}
	geofenceStructure := &orgpg.ResourceStructure{Kind: orgpg.GeofenceStructure, Pool: o.Pool}
	geofences := &trackingpg.GeofenceStore{Pool: o.Pool, Authority: &orgpg.GeofenceAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Structure: geofenceStructure},
		Audit: auditStore, NewID: jobs.NewUUIDv4}
	geofenceAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: trackingweb.GeofenceRecords{}, Structure: geofenceStructure, Now: time.Now}
	if err := trackingweb.RegisterGeofences(router, trackingapp.GeofenceService{Enabled: true, Repository: geofences}, cookies, gateway, geofenceAuthorization); err != nil {
		return err
	}
	if err := trackingweb.RegisterCases(router, geofences, cookies, gateway, geofenceAuthorization); err != nil {
		return err
	}
	routePlans := &trackingpg.RoutePlanStore{Pool: o.Pool, Authority: &orgpg.RoutePlanAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags},
		Audit: auditStore, NewID: jobs.NewUUIDv4}
	routeAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: trackingweb.RoutePlanRecords{}, Now: time.Now}
	if err := trackingweb.RegisterRoutes(router, trackingapp.RoutePlanService{Enabled: true, Repository: routePlans, Now: time.Now}, cookies, gateway, routeAuthorization); err != nil {
		return err
	}

	// EMP-TRIP-008 (EDR-231): mission planning under trip.mission.manage
	// (structure: the mission's stored unit and asset) and the assignee's own
	// list under trip.trip.start; the FLEET-007 start decision is a warning.
	missionStructure := &orgpg.ResourceStructure{Kind: orgpg.MissionStructure, Pool: o.Pool}
	missions := &trippg.MissionStore{Pool: o.Pool, Authority: &orgpg.MissionAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Structure: missionStructure}, Audit: auditStore, Availability: assets, Reservations: assets}
	missionAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: tripweb.MissionRecords{}, Structure: missionStructure, Now: time.Now}
	if err := tripweb.RegisterMissions(router, tripapp.MissionService{Enabled: true, Repository: missions, NewID: jobs.NewUUIDv4}, cookies, gateway, missionAuthorization); err != nil {
		return err
	}

	exportAuthority := &orgpg.ExportAuthority{Memberships: store.Memberships, Roles: roles, Capabilities: flags}
	if err := registerExports(router, o, cookies, gateway, exportAuthority, authorization.Capabilities, roles, auditStore, connections.Access, noticeStore); err != nil {
		return err
	}

	roleStore := accesspg.NewRoleStore(o.Pool, roles, auditStore, &orgpg.RoleAuthority{Memberships: store.Memberships, Roles: roles, Capabilities: flags})
	roleAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: accessweb.RoleRecords{}, Now: time.Now}
	if err := accessweb.RegisterRoles(router, access.RoleService{Enabled: true, Repository: roleStore, NewID: jobs.NewUUIDv4}, cookies, gateway, roleAuthorization, orgRootResolver{roots}, roles); err != nil {
		return err
	}

	transferStore := orgpg.NewOwnershipTransferStore(o.Pool, roles, auditStore)
	transferStore.Memberships, transferStore.Capabilities = store.Memberships, flags
	transferAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: orgweb.OwnershipTransferRecords{}, Now: time.Now}
	if err := orgweb.RegisterOwnershipTransfer(router, org.OwnershipTransferService{Enabled: true, Repository: transferStore, NewID: jobs.NewUUIDv4, Now: time.Now}, cookies, gateway, transferAuthorization, roots, memberStore); err != nil {
		return err
	}

	// B-BR-EMP-720..728: temporary delegation of an own role.
	delegationStore := &accesspg.DelegationStore{Pool: o.Pool, Audit: auditStore, Notices: noticeStore, Authority: &orgpg.DelegationAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags, Settings: settings}}
	delegationAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: accessweb.DelegationRecords{}, Now: time.Now}
	if err := accessweb.RegisterDelegations(router, access.DelegationService{Enabled: true, Repository: delegationStore}, cookies, gateway, delegationAuthorization); err != nil {
		return err
	}
	// B-BR-EMP-666..669: payments of approved employee-paid expenses.
	reimbursed := expensepg.ReimbursementStore{Pool: o.Pool, Audit: auditStore, Notices: noticeStore, Authority: orgpg.ReimbursementAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}}
	if err := expenseweb.RegisterReimbursements(router, reimbursed, cookies, gateway, budgetAuthorization); err != nil {
		return err
	}
	if err := expenseweb.RegisterAdvances(router, reimbursed, cookies, gateway, budgetAuthorization); err != nil {
		return err
	}
	if err := expenseweb.RegisterPayables(router, reimbursed, cookies, gateway, budgetAuthorization); err != nil {
		return err
	}
	lifecycle := orgpg.LifecycleStore{Fiscal: workspace, Renewals: fiscalbilling.Renewals{}, Pool: o.Pool, Roots: roots, Memberships: memberStore, Roles: roles, Capabilities: flags, Audit: auditStore, Notices: noticeStore}
	lifecycleAuth := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: orgweb.LifecycleRecords{}, Now: time.Now}
	if err := orgweb.RegisterLifecycle(router, lifecycle, cookies, gateway, lifecycleAuth, roots); err != nil {
		return err
	}

	var documentStorage documentpg.StorageReservations
	if o.BillingEnabled {
		documentStorage = billpg.DocumentQuota{Entitlements: plans, Flags: flags}
	}
	if err := registerDocuments(router, o, cookies, gateway, access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: documentweb.DocumentRecords{}, Now: time.Now}, roles, auditStore, deviceStore, documentStorage); err != nil {
		return err
	}
	intelStore := &intelpg.Store{Reports: maintpg.LinkedReports{Audit: auditStore}, ServiceMeter: meters, Usage: meters, Pool: o.Pool, Authority: &orgpg.ManagementAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}, Audit: auditStore, NewID: jobs.NewUUIDv4}
	intelAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: intelweb.ManagementRecords{}, Now: time.Now}
	if err := intelweb.RegisterManagement(router, intelapp.Service{Enabled: true, Repository: intelStore, Now: time.Now, NewID: jobs.NewUUIDv4}, cookies, gateway, intelAuthorization); err != nil {
		return err
	}

	if err := registerReportSchedules(router, o, cookies, gateway, intelStore, exportAuthority, auditStore, intelAuthorization); err != nil {
		return err
	}

	// EMP-AGREE-001..006 (Phase F7): station agreements, negotiated price
	// terms, bounded fueling authorizations and the station's once-only
	// redemption settlement reads under agree.agreement.manage and
	// agree.authorization.issue.
	agreementStore := &agreepg.Store{Pool: o.Pool, Authority: &orgpg.AgreementAuthority{Memberships: memberStore, Roles: roles, Capabilities: flags}, Audit: auditStore, NewID: jobs.NewUUIDv4}
	agreementAuthorization := access.Authorization{Source: roles, Capabilities: authorization.Capabilities, Records: agreeweb.AgreementRecords{}, Now: time.Now}
	if err := agreeweb.RegisterCompany(router, agreeapp.Service{Enabled: true, Repository: agreementStore, Now: time.Now, NewID: jobs.NewUUIDv4, NewCode: jobs.NewVoucherCode}, cookies, gateway, agreementAuthorization); err != nil {
		return err
	}

	cookies.RegisterRoutes(router)
	return nil
}

// registerNotices mounts the four own-inbox routes (EMP-NOTIF-001). Their
// writes use a dedicated route-class admission, not a catalog permission.
func registerNotices(router chi.Router, o Options, cookies companyweb.Handler, gateway orgapi.Gateway, roles *accesspg.Store, allowance identity.OperationQuota) (*notifypg.Store, error) {
	definitions := append(slices.Clone(o.NoticeKinds), orgpg.ClosureNoticeKind(), orgpg.SuspensionNoticeKind(), member.InvitationLockedNoticeKind(), orgpg.CompleteExportNoticeKind(), intelpg.FindingNoticeKind(), expensepg.ReimbursementNoticeKind(), expensepg.AdvanceNoticeKind(), accesspg.DelegationNoticeKind(), reviewpg.DecisionNoticeKind())
	definitions = append(definitions, intelpg.ServiceNoticeKinds()...)
	if o.ScheduledWork {
		definitions = append(definitions, intelpg.FindingOverdueNoticeKind(), intelpg.TenureEndNoticeKind())
		definitions = append(definitions, intelpg.ReportNoticeKinds()...)
	}
	if o.BillingEnabled {
		definitions = append(definitions, datapg.WatchNoticeKind())
	}
	kinds, err := notify.NewCatalog(definitions)
	if err != nil {
		return nil, err
	}
	admission, err := orgquota.New(o.Pool, o.CursorSecret, []orgquota.Definition{
		{Class: "notif.self", Permissions: []string{notifyweb.WriteClass}, Organization: allowance, Account: allowance, Device: allowance, Rationale: "Synthetic own read marks and notice preferences inherit identity v1 write200/hour on every axis after current own-membership proof; production measurement remains required."},
	})
	if err != nil {
		return nil, err
	}
	store := &notifypg.Store{Pool: o.Pool, Catalog: kinds, Authority: roles, NewID: jobs.NewUUIDv4}
	return store, notifyweb.Register(router, notifyweb.Options{Enabled: true, Service: notifyapp.Service{Enabled: true, Catalog: kinds, Repository: store}, Cookies: cookies, Gateway: gateway, Admission: admission})
}

// registerDocuments composes EMP-DOC-002 over the EMP-PLAT-006 private
// original service and the EMP-PRIV-005 access log. Without configured
// storage, declarations work while bytes and content stay unavailable.
func registerDocuments(router chi.Router, o Options, cookies companyweb.Handler, gateway orgapi.Gateway, authorization access.Authorization,
	roles *accesspg.Store, auditStore *auditpg.Store, devices *member.DeviceStore, storage documentpg.StorageReservations,
) error {
	authority := documentpg.CurrentAuthority{Source: roles, Now: time.Now}
	var objects documentObjects = documentpg.UnavailableObjects{}
	if o.DocumentStorage != nil {
		s3, err := mediapg.NewS3(*o.DocumentStorage)
		if err != nil {
			return err
		}
		objects = s3
	}
	mediaTokens, err := mediapg.NewTokens(o.Origin, o.CursorSecret)
	if err != nil {
		return err
	}
	originals, err := media.NewService(media.Config{Enabled: true, Authority: documentpg.MediaAuthority{Pool: o.Pool, Authority: authority}, Objects: objects,
		Inspector: mediapg.JPEGInspector{}, Tokens: mediaTokens, Audit: mediapg.AccessAudit{Runner: auditStore}, Now: time.Now, NewID: jobs.NewUUIDv4})
	if err != nil {
		return err
	}
	uploads, err := documentpg.NewUploadTokens(o.Origin, o.CursorSecret)
	if err != nil {
		return err
	}
	// EMP-DOC-003: the closed registry of linkable kinds, each resolved by
	// the module that owns the target record (EDR-162).
	targets := documentapp.Targets{documentdomain.Asset: fleetpg.DocumentTargets{}, documentdomain.MeterReading: fleetpg.DocumentTargets{},
		documentdomain.Employee: member.EmployeeDocumentTargets{}, documentdomain.Incident: maintpg.IncidentDocumentTargets{},
		documentdomain.ChecklistItem: maintpg.IncidentDocumentTargets{},
		documentdomain.Fueling:       fuelpg.FuelingDocumentTargets{}, documentdomain.Expense: expensepg.ExpenseDocumentTargets{}}
	store := &documentpg.Store{Pool: o.Pool, Authority: authority, Audit: auditStore, Targets: targets, Storage: storage}
	// EMP-DOC-014: the ingress runs the same safety check as the queued job,
	// over the same bucket and inspector, so STORED never skips it.
	checker := documentapp.Checker{Repository: store, Objects: objects, Inspector: mediapg.JPEGInspector{}, NewID: jobs.NewUUIDv4}
	service := documentapp.Service{Enabled: true, Repository: store, Links: store, Media: originals, Safety: checker, Tokens: uploads, Now: time.Now, NewID: jobs.NewUUIDv4}
	if err := documentweb.Register(router, service, cookies, gateway, authorization); err != nil {
		return err
	}
	// EMP-OFFL-005 (EDR-270): the signed device declares, links and receives
	// the upload capability of its own attachment; bytes use the ingress above.
	origin, err := url.Parse(o.Origin)
	if err != nil {
		return documentapp.ErrUnavailable
	}
	return syncweb.RegisterAttachments(router, syncweb.AttachmentOptions{Pilot: gateway.Pilot, Enabled: true, Origin: o.Origin, Accounts: o.Accounts,
		Verifier: proofauth.Verifier{Pool: o.Pool, Authority: origin.Host, Now: time.Now}, Devices: devices, Sessions: documentweb.DeviceSessions{Service: service}})
}

type orgRootResolver struct{ roots org.Repository }

func (r orgRootResolver) ResolveRoot(ctx context.Context, scope kernel.OrgScope) error {
	_, err := r.roots.Get(ctx, scope)
	return err
}

// creationAdmission spends the identity v1 write budget on a keyed account
// subject before an organization is created. It commits on its own, so a
// refused or rolled-back creation still counts; no raw account ID is stored.
func creationAdmission(o Options) orgweb.CreationAdmission {
	limiter := identitypg.NewLimiter(o.Pool, identity.DefaultQuotaPolicy())
	key := append([]byte(nil), o.CursorSecret...)
	return func(ctx context.Context, accountID string) error {
		mac := hmac.New(sha256.New, key)
		_, _ = mac.Write([]byte("orgcreate.v1:" + accountID))
		retry, err := limiter.Check(ctx, "orgcreate:v1:"+hex.EncodeToString(mac.Sum(nil)), identity.OperationWrite)
		if errors.Is(err, identity.ErrQuotaExceeded) && retry > 0 {
			return &orgapi.RateLimitError{RetryAfter: retry}
		}
		if err != nil {
			return orgapi.Unavailable
		}
		return nil
	}
}

// Unknown locators and wrong secrets spend the existing identity v1 registration
// allowance (10/hour) in distinct keyed account, browser-session and client-IP subjects.
// The client IP comes from the trusted-proxy resolver (BR-IDN-011), never the
// proxy socket that every request behind the edge shares. Each consumption
// commits independently of a refused business transaction.
func failedInvitationAdmission(o Options) memberweb.FailedInvitationAdmission {
	limiter := identitypg.NewLimiter(o.Pool, identity.DefaultQuotaPolicy())
	key := append([]byte(nil), o.CursorSecret...)
	return func(ctx context.Context, a memberapp.EmployeeActor, client string) error {
		ip, e := identity.HashIPSubject("invitation.v1."+time.Now().UTC().Format(time.DateOnly), key, client)
		if e != nil {
			return orgapi.Unavailable
		}
		subjects := []string{ip}
		for i, value := range []string{a.AccountID, a.SessionID} {
			mac := hmac.New(sha256.New, key)
			if i == 0 {
				mac.Write([]byte("invitation.unknown.account.v1:"))
			} else {
				mac.Write([]byte("invitation.unknown.browser.v1:"))
			}
			mac.Write([]byte(value))
			subjects = append(subjects, "invitation:unknown:v1:"+hex.EncodeToString(mac.Sum(nil)))
		}
		for _, subject := range subjects {
			retry, e := limiter.Check(ctx, subject, identity.OperationRegister)
			if errors.Is(e, identity.ErrQuotaExceeded) {
				return &orgapi.RateLimitError{RetryAfter: retry}
			}
			if e != nil {
				return orgapi.Unavailable
			}
		}
		return nil
	}
}
