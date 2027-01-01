//go:build integration

package adapters_test

import (
	"strings"
	"testing"

	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	notifypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/adapters"
	notify "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
)

// memberInbox is the real inbox of the members, with its grants.
func memberInbox(t *testing.T, f *orgtest.Fixture, kinds ...notify.Kind) *notifypg.Store {
	t.Helper()
	catalog, err := notify.NewCatalog(kinds)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Admin.Exec(t.Context(), strings.ReplaceAll(`DO $do$BEGIN
 IF to_regclass('org_notification_notices') IS NOT NULL THEN
  GRANT SELECT,INSERT ON org_notification_recipients,org_notification_notices,org_notification_deliveries TO "r";
  GRANT SELECT,INSERT,UPDATE ON org_notification_requests,org_notification_budgets TO "r";
  GRANT SELECT ON org_notification_preferences TO "r";
  GRANT USAGE ON SEQUENCE org_notification_notices_position_seq TO "r";
 END IF;
END$do$`, `"r"`, pgx.Identifier{f.RuntimeRole}.Sanitize())); err != nil {
		t.Fatal(err)
	}
	return &notifypg.Store{Pool: f.Runtime, Catalog: catalog, Authority: accesspg.NewStore(f.Runtime), NewID: jobs.NewUUIDv4}
}

// suspensionTrail is the trail of the company for the two platform commands.
func suspensionTrail(t *testing.T, f *orgtest.Fixture) *auditpg.Store {
	t.Helper()
	catalog, err := audit.NewCatalog(adapters.SuspensionAuditDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	return auditpg.NewStore(f.Runtime, catalog)
}

// inboxOf are the kind and the values of each notice of a member, in order.
func inboxOf(t *testing.T, f *orgtest.Fixture, member string) []string {
	t.Helper()
	rows, err := f.Admin.Query(t.Context(), `SELECT r.kind||' '||r.params::text FROM org_notification_notices n JOIN org_notification_requests r ON (r.org_id,r.id)=(n.org_id,n.request_id) WHERE n.membership_id=$1 ORDER BY n.position`, member)
	if err != nil {
		t.Fatal(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return found
}
