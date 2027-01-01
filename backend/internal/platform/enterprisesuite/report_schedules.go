package enterprisesuite

import (
	"context"
	"errors"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	companyweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	intelweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters/http"
	intelapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	member "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	billpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/adapters"
	cappg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/adapters"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	exportdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	notifypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/adapters"
	notify "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

// scheduledRetention keeps a scheduled file within the one day of the storage
// rule for organization objects (EDR-453).
const scheduledRetention = 24 * time.Hour

// reportExports is the export module as report schedules use it (EDR-453).
type reportExports struct {
	store     *exportpg.Store
	authority *orgpg.ExportAuthority
	formats   exportapp.Registry
	company   *cappg.Store
}

var _ intelapp.ReportExports = reportExports{}

func requesterOf(m intelapp.ReportMember) exportapp.Requester {
	return exportapp.Requester{AccountID: m.AccountID, MembershipID: m.MembershipID}
}

func reportError(err error) error {
	switch {
	case errors.Is(err, exportapp.ErrRightsLost):
		return intelapp.ErrReportRights
	case errors.Is(err, exportapp.ErrQueueFull):
		return intelapp.ErrReportQueueFull
	}
	return err
}

func (e reportExports) CheckCompanyTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope) error {
	err := e.company.GuardScheduledExport(ctx, tx, scope, exportapp.Policy(exportapp.ActionRequest).Capability)
	if errors.Is(err, capability.ErrEntitlementRequired) {
		return intelapp.ErrReportCompanyOff
	}
	return err
}

func (e reportExports) CheckRightsTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, m intelapp.ReportMember, r intel.Report) error {
	return reportError(e.authority.CheckRequesterTx(ctx, tx, scope, requesterOf(m), r.Kind, permissions.Permission(r.Read)))
}

func (e reportExports) QueueTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, m intelapp.ReportMember, r intel.Report, params []byte) (string, error) {
	exportID, err := jobs.NewUUIDv4()
	if err != nil {
		return "", exportapp.ErrUnavailable
	}
	operation, err := jobs.NewUUIDv4()
	if err != nil {
		return "", exportapp.ErrUnavailable
	}
	command, err := exportapp.NewCommand(scope, e.formats, exportapp.CommandInput{OperationID: operation, Kind: r.Kind, Parameters: params})
	if err != nil {
		return "", err
	}
	if command, err = command.Retaining(scheduledRetention); err != nil {
		return "", err
	}
	if err := e.store.QueueTx(ctx, tx, scope, requesterOf(m), exportID, command); err != nil {
		return "", reportError(err)
	}
	return exportID, nil
}

func (e reportExports) StateTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, membership, exportID string) (intelapp.ReportFile, error) {
	file, err := e.store.StateTx(ctx, tx, scope, membership, exportID)
	if err != nil {
		return intelapp.ReportFile{}, err
	}
	out := intelapp.ReportFile{}
	switch file.State {
	case exportdomain.Ready:
		out.Ready, out.Expired = file.Live, !file.Live
	case exportdomain.Expired:
		out.Expired = true
	case exportdomain.Failed:
		out.RightsLost, out.Failure = file.Failure == exportdomain.RightsLost, string(file.Failure)
	}
	return out, nil
}

func newReportExports(o Options, authority *orgpg.ExportAuthority, trail *auditpg.Store) (reportExports, error) {
	formats, _, err := exportParts(o, authority, false)
	if err != nil {
		return reportExports{}, err
	}
	codes, err := capability.NewCatalog(CapabilityCodes())
	if err != nil {
		return reportExports{}, err
	}
	flags := cappg.NewStore(o.Pool, codes, nil)
	if o.BillingEnabled {
		flags.PlanWrites = billpg.EntitlementStore{Pool: o.Pool, Capabilities: codes, Now: time.Now}
	}
	return reportExports{store: &exportpg.Store{Pool: o.Pool, Authority: authority, Audit: trail}, authority: authority, formats: formats, company: flags}, nil
}

// reportGrants maps each role to what it gives for the whole company: the
// export right and the schedulable kinds whose data it reads. The two may come
// from different roles of one member.
func reportGrants() map[string]intelpg.ScheduleGrant {
	catalog := permissions.SystemCatalog()
	covers := func(role permissions.Role, permission string) bool {
		rule, err := catalog.Lookup(role, permissions.Permission(permission))
		return err == nil && rule.Coverage() == permissions.AssignedScope
	}
	out := map[string]intelpg.ScheduleGrant{}
	for _, role := range catalog.Roles() {
		grant := intelpg.ScheduleGrant{Export: covers(role.Key, exportdomain.Permission)}
		for _, report := range intel.Reports() {
			if covers(role.Key, report.Read) {
				grant.Kinds = append(grant.Kinds, report.Kind)
			}
		}
		if grant.Export || len(grant.Kinds) > 0 {
			out[string(role.Key)] = grant
		}
	}
	return out
}

var reportAdmins = []string{string(permissions.Owner), string(permissions.Admin)}

// registerReportSchedules mounts the schedule routes (B-BR-EMP-858). With the
// switch off or without storage they only list, pause and end.
func registerReportSchedules(router chi.Router, o Options, cookies companyweb.Handler, gateway orgapi.Gateway, store *intelpg.Store, authority *orgpg.ExportAuthority, trail *auditpg.Store, authorization access.Authorization) error {
	exports, err := newReportExports(o, authority, trail)
	if err != nil {
		return err
	}
	schedules := &intelpg.ScheduleStore{Store: store, Exports: exports, Enabled: o.ScheduledWork && o.ExportStorage != nil,
		Grants: reportGrants(), Admins: reportAdmins, Now: time.Now}
	return intelweb.RegisterSchedules(router, schedules, cookies, gateway, authorization)
}

// ReportScheduleHandlers composes the runner of report schedules
// (B-BR-EMP-859). The schedule, not the handler, follows the switch.
func ReportScheduleHandlers(o Options) ([]jobs.Handler, error) {
	if !o.Enabled {
		return nil, nil
	}
	if o.Pool == nil {
		return nil, intelapp.ErrUnavailable
	}
	kinds, err := notify.NewCatalog(intelpg.ReportNoticeKinds())
	if err != nil {
		return nil, err
	}
	definitions, err := audit.NewCatalog(append(intelpg.AuditDefinitions(), exportpg.AuditDefinitions()...))
	if err != nil {
		return nil, err
	}
	trail := auditpg.NewStore(o.Pool, definitions)
	authority := &orgpg.ExportAuthority{Memberships: member.NewStore(o.Pool), Roles: accesspg.NewStore(o.Pool)}
	exports, err := newReportExports(o, authority, trail)
	if err != nil {
		return nil, err
	}
	inbox := &notifypg.Store{Pool: o.Pool, Catalog: kinds, Authority: accesspg.NewStore(o.Pool), NewID: jobs.NewUUIDv4}
	return []jobs.Handler{intelpg.ReportScheduler{Pool: o.Pool, Audit: trail, Notices: inbox, Exports: exports, Admins: reportAdmins, NewID: jobs.NewUUIDv4, Now: time.Now}}, nil
}
