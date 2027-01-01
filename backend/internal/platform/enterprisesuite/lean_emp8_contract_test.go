package enterprisesuite

import (
	"encoding/json"
	"testing"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// B-BR-EMP-862: an operator replays two kinds of job and no other, and the company of a job comes from its own payload,
// never from the request.
func TestEmp8OnlyTwoKindsOfJobAreReplayed(t *testing.T) {
	const org, other = "7b0e2a54-0000-4000-8000-000000000001", "7b0e2a54-0000-4000-8000-000000000002"
	for _, c := range []struct{ kind, payload, company string }{
		{"org.lifecycle.close", `{"org_id":"` + org + `"}`, org},
		{"org_data_watch", `{"organization_id":"` + org + `"}`, org},
		// Each kind has its own field, and a payload that is not readable names no company.
		{"org.lifecycle.close", `{"organization_id":"` + org + `"}`, ""},
		{"org_data_watch", `{"org_id":"` + other + `","organization_id":"` + org + `"}`, org},
		{"org_data_watch", `{"organization_id":7}`, ""},
		{"org.lifecycle.close", `[]`, ""},
	} {
		company, known := jobCompany(jobs.Job{Kind: c.kind, Payload: json.RawMessage(c.payload)})
		if !known || company != c.company {
			t.Error(c.kind, c.payload, known, company)
		}
	}
	named := json.RawMessage(`{"org_id":"` + org + `","organization_id":"` + org + `"}`)
	for _, kind := range []string{"", "anp-import", "org.lifecycle.closed", "org_data_watch ", "ORG_DATA_WATCH",
		"account-export-build", exportpg.BuildKind, intelpg.ReportScheduleKind, intelpg.FindingDetectionKind,
		intelpg.FindingEscalationKind, intelpg.TenureEndKind, intelpg.ServiceEvaluationKind} {
		if company, known := jobCompany(jobs.Job{Kind: kind, Payload: named}); known || company != "" {
			t.Error("replayed", kind, company)
		}
	}
}
