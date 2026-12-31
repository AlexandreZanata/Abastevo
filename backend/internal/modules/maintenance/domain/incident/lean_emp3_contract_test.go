package incident_test

import (
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/incident"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// emp3ID is an identity of the models: 0 is not a real one.
func emp3ID(n int) string { return fmt.Sprintf("%08x-0000-0000-0000-000000000000", n) }

func emp3Keys(list []int) []string {
	var out []string
	for _, n := range list {
		out = append(out, emp3ID(n))
	}
	return out
}

// B-BR-EMP-369: what a report may say.
func TestLeanContractEmp3IncidentReport(t *testing.T) {
	type in struct {
		Type, Kind, Description string
		Location                *string
	}
	leancontract.Replay(t, "emp3/incident-report", func(c in) bool {
		for _, blocks := range []bool{true, false} {
			got, err := incident.NewReport(incident.Draft{Type: incident.ReportType(c.Type), Kind: incident.Kind(c.Kind),
				Description: c.Description, Location: c.Location, BlocksUse: blocks})
			if err != nil {
				return false
			}
			if got.State != incident.Reported || got.Revision != 1 || got.BlocksUse != blocks || got.Description != c.Description ||
				string(got.Kind) != c.Kind || (got.Location == nil) != (c.Location == nil) {
				t.Errorf("%+v: the report is not what was sent", c)
			}
		}
		return true
	})
}

// B-BR-EMP-373: the handling of a report.
func TestLeanContractEmp3IncidentHandling(t *testing.T) {
	type in struct {
		State     string
		Revision  int64
		Blocks    bool
		Report    int
		Reporter  []int
		Action    string
		Expected  int64
		Note      *string
		Duplicate *int
		Handler   []int
	}
	type out struct {
		Refusal, State string
		Revision       int64
	}
	names := map[error]string{nil: "", incident.ErrInvalid: "INVALID", incident.ErrConflict: "CONFLICT",
		incident.ErrTransition: "TRANSITION", incident.ErrSelfApproval: "SELF_APPROVAL"}
	leancontract.Replay(t, "emp3/incident-handling", func(c in) out {
		command := incident.Command{Action: incident.Action(c.Action), ExpectedRevision: c.Expected, Note: c.Note, Handler: emp3Keys(c.Handler)}
		if c.Duplicate != nil {
			command.DuplicateOf = emp3ID(*c.Duplicate)
		}
		got, err := incident.Decide(incident.Current{State: incident.State(c.State), Revision: c.Revision, BlocksUse: c.Blocks,
			ReportID: emp3ID(c.Report), Reporter: emp3Keys(c.Reporter)}, command)
		name, ok := names[err]
		if !ok {
			t.Fatalf("a refusal that the model does not know: %v", err)
		}
		if err == nil && (string(got.From) != c.State || string(got.Action) != c.Action) {
			t.Errorf("%+v: the stored step is another one: %+v", c, got)
		}
		return out{Refusal: name, State: string(got.To), Revision: got.Revision}
	})
}
