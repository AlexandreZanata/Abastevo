//go:build integration

package adapters_test

import (
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"

	maintapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/incident"
	"github.com/jackc/pgx/v5"
)

// B-BR-EMP-372/700: a page costs the same number of queries regardless of
// length. The individual read remains the independent oracle for each row.
func TestIncidentReportPagesAreBoundedAndScoped(t *testing.T) {
	x := handlingFixture(t)
	owner := x.handlerFor(t, "OWNER", "ORG", "")
	reporter := reporterHandler(x.syncFixtureState)
	first := x.reported(t, damagePayload(x.vehicle.AssetID, nil))
	if _, _, err := x.decide(owner, first, 1, incident.Acknowledge, nil, "", onboardingID(t)); err != nil {
		t.Fatal(err)
	}
	payload := damagePayload(x.vehicle.AssetID, nil)
	payload["report_type"], payload["incident_kind"] = "INCIDENT", "BREAKDOWN"
	payload["description"], payload["location"], payload["blocks_use"] = "Synthetic breakdown", nil, true
	second := x.reported(t, payload)
	driver := x.driver(t)
	x.assignDriver(t, driver)
	third := x.reportedBy(t, driver, damagePayload(x.vehicle.AssetID, nil))
	x.foreignReport(t)

	var summaries []maintapp.ReportSummary
	var own []maintapp.OwnReport
	ids := []string{first, second, third}
	slices.Sort(ids)
	for _, id := range ids {
		view, err := x.company.ReadReport(t.Context(), x.scope, owner.actor, owner.member, id)
		if err != nil {
			t.Fatal(err)
		}
		summaries = append(summaries, view.Summary)
		if id != third {
			own = append(own, maintapp.OwnReport{Summary: view.Summary, Description: view.Description, Location: view.Location})
		}
	}

	counter := &queryCounter{}
	config := x.f.Runtime.Config()
	config.MaxConns = 2
	store := *x.company
	store.Pool = counter.pool(t, config)
	var listCost, ownCost int64
	for _, limit := range []int{1, maintapp.MaxReportPage} {
		filter := maintapp.ReportFilter{Limit: limit}
		start := counter.count.Load()
		page, err := store.ListReports(t.Context(), x.scope, owner.actor, owner.member, filter)
		cost := counter.count.Load() - start
		if err != nil || !slices.Equal(page.Items, summaries[:min(limit, len(summaries))]) {
			t.Fatal("scoped summary page", err)
		}
		start = counter.count.Load()
		mine, err := store.ListOwnReports(t.Context(), x.scope, reporter.actor, reporter.member, filter)
		personal := counter.count.Load() - start
		if err != nil || !reflect.DeepEqual(mine.Items, own[:min(limit, len(own))]) {
			t.Fatal("reporter page", err)
		}
		if limit == 1 {
			if page.NextID != summaries[0].ReportID || mine.NextID != own[0].Summary.ReportID {
				t.Fatal("cursor must identify the last returned report")
			}
			listCost, ownCost = cost, personal
			continue
		}
		if page.NextID != "" || mine.NextID != "" {
			t.Fatal("cursor after the last report")
		}
		if listCost != cost || ownCost != personal || cost == 0 || personal == 0 {
			t.Errorf("queries for one vs all reports: queue %d vs %d, own %d vs %d", listCost, cost, ownCost, personal)
		}
	}

	// Both readers can page concurrently. An exact fit needs no next cursor.
	var readers sync.WaitGroup
	readers.Go(func() {
		page, err := store.ListReports(t.Context(), x.scope, owner.actor, owner.member, maintapp.ReportFilter{AfterID: summaries[0].ReportID, Limit: 2})
		if err != nil || page.NextID != "" || !slices.Equal(page.Items, summaries[1:]) {
			t.Error("queue continuation", err)
		}
	})
	readers.Go(func() {
		page, err := store.ListOwnReports(t.Context(), x.scope, reporter.actor, reporter.member, maintapp.ReportFilter{AfterID: own[0].Summary.ReportID, Limit: 1})
		if err != nil || page.NextID != "" || !reflect.DeepEqual(page.Items, own[1:]) {
			t.Error("own continuation", err)
		}
	})
	readers.Wait()

	filter := maintapp.ReportFilter{Limit: 1}
	other := x.otherScope(t)
	if page, err := store.ListReports(t.Context(), other, owner.actor, owner.member, filter); err == nil || len(page.Items) != 0 || page.NextID != "" {
		t.Fatal("foreign queue accepted")
	}
	if mine, err := store.ListOwnReports(t.Context(), other, reporter.actor, reporter.member, filter); err == nil || len(mine.Items) != 0 || mine.NextID != "" {
		t.Fatal("foreign own list accepted")
	}

	if _, err := x.f.Admin.Exec(t.Context(), "REVOKE SELECT ON org_incident_reports FROM "+pgx.Identifier{config.ConnConfig.User}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	if page, err := store.ListReports(t.Context(), x.scope, owner.actor, owner.member, filter); !errors.Is(err, maintapp.ErrUnavailable) || len(page.Items) != 0 || page.NextID != "" {
		t.Fatal("queue on failed read", err)
	}
	if mine, err := store.ListOwnReports(t.Context(), x.scope, reporter.actor, reporter.member, filter); !errors.Is(err, maintapp.ErrUnavailable) || len(mine.Items) != 0 || mine.NextID != "" {
		t.Fatal("own list on failed read", err)
	}
}
