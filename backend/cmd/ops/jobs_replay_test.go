package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const (
	replayOrg      = "0e6c1a52-6f0e-4a3b-9a1f-2f4a3f6b7c11"
	replayOperator = "5d0f7b0a-1c1e-4c56-8a0b-6a4f2b9d8e22"
)

func TestParseReplayDeadArgs(t *testing.T) {
	good := []string{"--org", replayOrg, "--operator", replayOperator, "--reason", "cause_fixed", deadA}
	a, err := parseReplayDeadArgs(good, getenvOperator)
	if err != nil {
		t.Fatalf("parse = %v", err)
	}
	if a.JobID != deadA || a.OperatorID != replayOperator || a.Reason != "cause_fixed" || a.Scope.OrgID().String() != replayOrg {
		t.Errorf("args = %+v", a)
	}
	for name, args := range map[string][]string{
		"no company":       {"--operator", replayOperator, "--reason", "cause_fixed", deadA},
		"no reason":        {"--org", replayOrg, "--operator", replayOperator, deadA},
		"free text reason": {"--org", replayOrg, "--operator", replayOperator, "--reason", "maria asked", deadA},
		"named operator":   {"--org", replayOrg, "--reason", "cause_fixed", deadA}, // environment holds no UUID
		"no job":           {"--org", replayOrg, "--operator", replayOperator, "--reason", "cause_fixed"},
		"two jobs":         {"--org", replayOrg, "--operator", replayOperator, "--reason", "cause_fixed", deadA, deadB},
		"bad job":          {"--org", replayOrg, "--operator", replayOperator, "--reason", "cause_fixed", "all"},
	} {
		if _, err := parseReplayDeadArgs(args, getenvOperator); err == nil {
			t.Errorf("%s: accepted %v", name, args)
		}
	}
}

func TestDeadListingNamesTheCompanyLast(t *testing.T) {
	var out bytes.Buffer
	store := &fakeDeadStore{rows: []platformjobs.DeadJob{{
		ID: deadA, Kind: "org.lifecycle.close", Attempts: 5, CreatedAt: time.Unix(0, 0), LastError: "boom", OrgID: replayOrg,
	}}}
	if err := printDeadJobs(t.Context(), &out, store, 10); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "last_error\torg_id\n") || !strings.Contains(out.String(), "boom\t"+replayOrg+"\n") {
		t.Errorf("listing = %q", out.String())
	}
}

func TestReplayErrorNamesEachClosureRefusal(t *testing.T) {
	for _, refusal := range []error{orgpg.ErrClosureReplayMoot, orgpg.ErrClosureReplayNotDue, orgpg.ErrClosureReplayOpenItems, orgpg.ErrClosureReplayFiscal} {
		if got := replayError(refusal); !errors.Is(got, refusal) {
			t.Errorf("%v became %v", refusal, got)
		}
	}
	if got := replayError(errors.New("private detail")); got.Error() != "job replay unavailable" {
		t.Error("an unknown failure was shown")
	}
}
