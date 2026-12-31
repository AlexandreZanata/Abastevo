package application_test

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func emp3Second(s *int64) *time.Time {
	if s == nil {
		return nil
	}
	at := time.Unix(1_700_000_000+*s, 0).UTC()
	return &at
}

// B-BR-EMP-303 and 311: work that arrives after the end of an access.
func TestLeanContractEmp3LateIntake(t *testing.T) {
	type in struct {
		End               string
		EndedAt, Received int64
		Days              int
		Revision          int64
		Declared, Claimed *int64
	}
	type out struct{ Disposition, Result, Code string }
	leancontract.Replay(t, "emp3/late-intake", func(c in) out {
		got, err := app.DecideLate(
			app.LateEvidence{LateAccess: app.LateAccess{End: app.LateEnd(c.End), EndedAt: *emp3Second(&c.EndedAt)}, WindowDays: c.Days, SettingsRevision: c.Revision},
			app.LateFacts{Declared: emp3Second(c.Declared), Claimed: emp3Second(c.Claimed), Received: *emp3Second(&c.Received)})
		if (err != nil) != (got.Disposition == "") {
			t.Errorf("%+v: %v with %+v", c, err, got)
		}
		if got.Holds() != (got.Result == "ACCEPTED_FOR_REVIEW") {
			t.Errorf("%+v: held %t with %+v", c, got.Holds(), got)
		}
		return out{Disposition: string(got.Disposition), Result: got.Result, Code: got.Code}
	})
}

// B-BR-EMP-309 and 311: work that arrives after a change of the plan.
func TestLeanContractEmp3PlanIntake(t *testing.T) {
	type in struct {
		State               string
		Revision            int64
		ChangedAt, Declared *int64
		Received            int64
	}
	leancontract.Replay(t, "emp3/plan-intake", func(c in) string {
		state := app.PlanState{State: c.State, Revision: c.Revision}
		if c.ChangedAt != nil {
			state.ChangedAt = *emp3Second(c.ChangedAt)
		}
		got, err := app.DecidePlan(state, emp3Second(c.Declared), *emp3Second(&c.Received))
		if (err != nil) != (got == "") {
			t.Errorf("%+v: %v with %q", c, err, got)
		}
		return got
	})
}

// B-BR-EMP-339: what one pull writes in the feed of a member.
func TestLeanContractEmp3ReferenceChanges(t *testing.T) {
	type fact struct {
		Vehicle int
		Content *int
	}
	type in struct{ Last, Current []fact }
	name := func(n int) string { return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n) }
	number := func(raw string) int {
		n, err := strconv.Atoi(raw[max(0, len(raw)-12):])
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	leancontract.Replay(t, "emp3/reference-changes", func(c in) []fact {
		last, current := map[string]app.ReferenceEntry{}, map[string]string{}
		for i, f := range c.Last {
			entry := app.ReferenceEntry{Revision: int64(i + 1), EntityType: app.ReferenceEntityAsset, EntityID: name(f.Vehicle), Op: app.ReferenceDelete}
			if f.Content != nil {
				entry.Op, entry.Digest = app.ReferenceUpsert, name(*f.Content)
			}
			last[entry.EntityID] = entry
		}
		for _, f := range c.Current {
			current[name(f.Vehicle)] = name(*f.Content)
		}
		out := []fact{}
		for _, change := range app.DiffReference(last, current) {
			one := fact{Vehicle: number(change.EntityID)}
			if change.EntityType != app.ReferenceEntityAsset || (change.Op == app.ReferenceUpsert) != (change.Digest != "") {
				t.Errorf("%+v: a wrong change %+v", c, change)
			}
			if change.Op == app.ReferenceUpsert {
				content := number(change.Digest)
				one.Content = &content
			}
			out = append(out, one)
		}
		return out
	})
}
