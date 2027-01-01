package enterprisesuite

import (
	adminpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	orgweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	cappg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/adapters"
	cap "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	notifypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/adapters"
	notify "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	supportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/adapters"
	supportweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/go-chi/chi/v5"
)

// RegisterAdmin adds the operator lifecycle and scoped import support surfaces. The admin credential
// plane and enterprise flag must both be enabled; company roles are unrelated.
func RegisterAdmin(router chi.Router, o Options, admin *adminhttp.Handler) error {
	if !o.Enabled || admin == nil || admin.Service == nil || !admin.Service.Enabled() {
		return nil
	}
	if o.Pool == nil {
		return org.ErrUnavailable
	}
	runner, ok := admin.Service.Store.(*adminpg.Store)
	if !ok || runner.Pool != o.Pool {
		return org.ErrUnavailable
	}
	kinds, err := notify.NewCatalog([]notify.Kind{orgpg.SuspensionNoticeKind()})
	if err != nil {
		return err
	}
	inbox := &notifypg.Store{Pool: o.Pool, Catalog: kinds, Authority: accesspg.NewStore(o.Pool), NewID: jobs.NewUUIDv4}
	trail, err := audit.NewCatalog(orgpg.SuspensionAuditDefinitions())
	if err != nil {
		return err
	}
	store := &orgpg.SuspensionStore{Roots: orgpg.NewStore(o.Pool), Proof: runner, Audit: auditing.NewStore(o.Pool, trail), NewID: jobs.NewUUIDv4, Notices: inbox}
	handler := orgweb.SuspensionAdmin{Service: org.SuspensionService{Enabled: true, Runner: runner, Repository: store}, Admin: admin}
	catalog, err := audit.NewCatalog(supportpg.Definitions())
	if err != nil {
		return err
	}
	support := supportweb.AdminHandler{Admin: admin, Service: supportpg.OperatorStore{Pool: o.Pool, Runner: runner, Audit: auditing.NewStore(o.Pool, catalog)}}
	pilots, err := pilotAdmin(o, runner, admin)
	if err != nil {
		return err
	}
	router.Group(func(g chi.Router) {
		g.Use(admin.AdminMiddleware()...)
		handler.RegisterRoutes(g)
		support.RegisterRoutes(g)
		pilots.RegisterRoutes(g)
	})
	return nil
}

func pilotAdmin(o Options, runner *adminpg.Store, admin *adminhttp.Handler) (orgweb.PilotAdmin, error) {
	capabilities, err := cap.NewCatalog(CapabilityCodes())
	if err != nil {
		return orgweb.PilotAdmin{}, err
	}
	catalog, err := audit.NewCatalog(cappg.AuditDefinitions())
	if err != nil {
		return orgweb.PilotAdmin{}, err
	}
	events := auditing.NewStore(o.Pool, catalog)
	store := &orgpg.PilotApprovalStore{Pool: o.Pool, Audit: events, Switch: cappg.NewStore(o.Pool, capabilities, events)}
	return orgweb.PilotAdmin{Admin: admin, Service: org.PilotApprovalService{Enabled: true, Runner: runner, Repository: store}}, nil
}
