package enterprisesuite

import (
	"time"

	fleetpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/adapters"
	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	intelapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	notifypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/adapters"
	notify "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// FindingHandlers composes the detection of operational findings
// (B-BR-EMP-661) over the ordinary runtime pool. It never acts for a session.
func FindingHandlers(o Options) ([]jobs.Handler, error) {
	if !o.Enabled {
		return nil, nil
	}
	if o.Pool == nil {
		return nil, intelapp.ErrUnavailable
	}
	roles, err := rolesWith(intelpg.FindingNoticeKind().Permission)
	if err != nil {
		return nil, err
	}
	inbox, trail, err := findingPorts(o, intelpg.FindingNoticeKind())
	if err != nil {
		return nil, err
	}
	return []jobs.Handler{intelpg.FindingDetector{Pool: o.Pool, Audit: trail, Notices: inbox, Roles: roles, NewID: jobs.NewUUIDv4, Now: time.Now}}, nil
}

// rolesWith are the roles that hold a permission in the scope of their
// assignment.
func rolesWith(permission string) ([]string, error) {
	catalog := access.SystemCatalog()
	var roles []string
	for _, role := range catalog.Roles() {
		rule, err := catalog.Lookup(role.Key, access.Permission(permission))
		if err != nil {
			return nil, err
		}
		if rule.Coverage() == access.AssignedScope {
			roles = append(roles, string(role.Key))
		}
	}
	return roles, nil
}

// MaintenanceHandlers composes the evaluation of the preventive services
// (UC-MAINT-02, UC-MAINT-07). It reads the meters of the fleet through the same
// port as the panel and never acts for a session.
func MaintenanceHandlers(o Options) ([]jobs.Handler, error) {
	if !o.Enabled {
		return nil, nil
	}
	if o.Pool == nil {
		return nil, intelapp.ErrUnavailable
	}
	kinds := intelpg.ServiceNoticeKinds()
	roles, err := rolesWith(kinds[0].Permission)
	if err != nil {
		return nil, err
	}
	inbox, trail, err := findingPorts(o, kinds...)
	if err != nil {
		return nil, err
	}
	store := &intelpg.Store{Pool: o.Pool, Usage: &fleetpg.MeterStore{Pool: o.Pool}, NewID: jobs.NewUUIDv4}
	return []jobs.Handler{intelpg.ServiceEvaluator{Store: store, Audit: trail, Notices: inbox, Roles: roles}}, nil
}

// FindingEscalationHandlers composes the daily escalation of the findings that
// nobody took, told to the owner and the administrators (B-BR-EMP-852). The
// schedule, not the handler, follows the unattended-work switch.
func FindingEscalationHandlers(o Options) ([]jobs.Handler, error) {
	if !o.Enabled {
		return nil, nil
	}
	if o.Pool == nil {
		return nil, intelapp.ErrUnavailable
	}
	inbox, trail, err := findingPorts(o, intelpg.FindingOverdueNoticeKind())
	if err != nil {
		return nil, err
	}
	roles := []string{string(access.Owner), string(access.Admin)}
	return []jobs.Handler{intelpg.FindingEscalator{Pool: o.Pool, Audit: trail, Notices: inbox, Roles: roles, NewID: jobs.NewUUIDv4, Now: time.Now}}, nil
}

// TenureEndHandlers composes the daily notice of the expected ends that were
// reached, told to who may change how an asset is held (B-BR-EMP-684). The
// schedule, not the handler, follows the unattended-work switch.
func TenureEndHandlers(o Options) ([]jobs.Handler, error) {
	if !o.Enabled {
		return nil, nil
	}
	if o.Pool == nil {
		return nil, intelapp.ErrUnavailable
	}
	roles, err := rolesWith(intelpg.TenureEndNoticeKind().Permission)
	if err != nil {
		return nil, err
	}
	inbox, trail, err := findingPorts(o, intelpg.TenureEndNoticeKind())
	if err != nil {
		return nil, err
	}
	return []jobs.Handler{intelpg.TenureEndTeller{Pool: o.Pool, Audit: trail, Notices: inbox, Roles: roles, NewID: jobs.NewUUIDv4, Now: time.Now}}, nil
}

// findingPorts is the inbox of some notice kinds and the audit of this module.
func findingPorts(o Options, known ...notify.Kind) (*notifypg.Store, *auditpg.Store, error) {
	kinds, err := notify.NewCatalog(known)
	if err != nil {
		return nil, nil, err
	}
	definitions, err := audit.NewCatalog(intelpg.AuditDefinitions())
	if err != nil {
		return nil, nil, err
	}
	inbox := &notifypg.Store{Pool: o.Pool, Catalog: kinds, Authority: accesspg.NewStore(o.Pool), NewID: jobs.NewUUIDv4}
	return inbox, auditpg.NewStore(o.Pool, definitions), nil
}
