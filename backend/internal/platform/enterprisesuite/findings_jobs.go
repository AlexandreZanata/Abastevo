package enterprisesuite

import (
	"time"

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
	kinds, err := notify.NewCatalog([]notify.Kind{intelpg.FindingNoticeKind()})
	if err != nil {
		return nil, err
	}
	definitions, err := audit.NewCatalog(intelpg.AuditDefinitions())
	if err != nil {
		return nil, err
	}
	catalog := access.SystemCatalog()
	var roles []string
	for _, role := range catalog.Roles() {
		rule, err := catalog.Lookup(role.Key, access.Permission(intelpg.FindingNoticeKind().Permission))
		if err != nil {
			return nil, err
		}
		if rule.Coverage() == access.AssignedScope {
			roles = append(roles, string(role.Key))
		}
	}
	inbox := &notifypg.Store{Pool: o.Pool, Catalog: kinds, Authority: accesspg.NewStore(o.Pool), NewID: jobs.NewUUIDv4}
	return []jobs.Handler{intelpg.FindingDetector{Pool: o.Pool, Audit: auditpg.NewStore(o.Pool, definitions), Notices: inbox, Roles: roles, NewID: jobs.NewUUIDv4, Now: time.Now}}, nil
}
