package application_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp5Gate.lean: identifiers are numbers and instants nanoseconds.

type leanChecklistRun struct {
	ID, Asset, Author   int
	Context             string
	Completed, Validity int64
	Blocking, Linked    bool
}

func leanGateID(n *int) string {
	if n == nil {
		return ""
	}
	return fmt.Sprintf("9b000000-0000-4000-8000-%012d", *n)
}

func leanGateAt(nanos int64) time.Time { return time.Unix(1_800_000_000, nanos).UTC() }

func (r *leanChecklistRun) run() *app.ChecklistRun {
	if r == nil {
		return nil
	}
	return &app.ChecklistRun{ID: leanGateID(&r.ID), AssetID: leanGateID(&r.Asset), Context: r.Context,
		AuthorMembershipID: leanGateID(&r.Author),
		CompletedAt:        leanGateAt(r.Completed), BlockingAt: r.Blocking, ValiditySeconds: r.Validity, Linked: r.Linked}
}

func TestLeanEmp5DepartureGate(t *testing.T) {
	type in struct {
		Required      bool
		Named         *int
		Run           *leanChecklistRun
		Author, Asset int
		At            int64
	}
	leancontract.Replay(t, "emp5/departure-gate", func(c in) app.GateDecision {
		return app.DepartureGate(c.Required, leanGateID(c.Named), c.Run.run(), leanGateID(&c.Author),
			leanGateID(&c.Asset), leanGateAt(c.At))
	})
}

// The links are kept here as the trip store keeps them: one run opens one trip.
func TestLeanEmp5DepartureLinks(t *testing.T) {
	type in struct {
		Named []*int
		At    int64
	}
	one := 1
	leancontract.Replay(t, "emp5/departure-links", func(c in) [][2]int {
		links, used := [][2]int{}, map[int]bool{}
		for i, named := range c.Named {
			var run *app.ChecklistRun
			if named != nil {
				run = (&leanChecklistRun{ID: *named, Asset: 1, Author: 1, Context: app.ChecklistDeparture, Validity: 3600,
					Linked: used[*named]}).run()
			}
			if app.DepartureGate(true, leanGateID(named), run, leanGateID(&one), leanGateID(&one), leanGateAt(c.At)).Link {
				links, used[*named] = append(links, [2]int{i + 1, *named}), true
			}
		}
		return links
	})
}

func TestLeanEmp5ReturnRun(t *testing.T) {
	type in struct {
		Named             int
		Run               *leanChecklistRun
		Author, Asset     int
		Started, Finished int64
	}
	leancontract.Replay(t, "emp5/return-run", func(c in) bool {
		return app.ReturnLinkable(leanGateID(&c.Named), c.Run.run(), leanGateID(&c.Author), leanGateID(&c.Asset),
			leanGateAt(c.Started), leanGateAt(c.Finished))
	})
}

// The model is contracts/lean/Abastevo/Rules/Emp5Reference.lean.
func TestLeanEmp5TripReference(t *testing.T) {
	type in struct {
		Op   string
		Refs []struct {
			Kind string
			ID   int
		}
	}
	type out struct {
		Answer             string
		Checklist, Mission int
	}
	number := func(ref string) (n int) {
		if ref != "" {
			if _, err := fmt.Sscanf(ref[len(ref)-12:], "%d", &n); err != nil {
				t.Fatal(ref, err)
			}
		}
		return n
	}
	leancontract.Replay(t, "emp5/trip-reference", func(c in) out {
		refs := make([]any, 0, len(c.Refs))
		for _, r := range c.Refs {
			refs = append(refs, map[string]any{"type": r.Kind, "id": id(r.ID)})
		}
		name := func(e, _ map[string]any) { e["soft_references"] = refs }
		got, err := out{Answer: "KEPT"}, error(nil)
		switch c.Op {
		case "START":
			var command app.StartCommand
			if command, err = app.ParseStart(start(t, name)); err == nil {
				v, readErr := command.Snapshot()
				if readErr != nil {
					t.Fatal(readErr)
				}
				got.Checklist, got.Mission = number(v.DepartureRunID), number(v.MissionID)
			}
		case "FINISH":
			var command app.FinishCommand
			if command, err = app.ParseFinish(finish(t, name)); err == nil {
				v, readErr := command.Snapshot()
				if readErr != nil {
					t.Fatal(readErr)
				}
				got.Checklist = number(v.ReturnRunID)
			}
		case "EVENT":
			// One event of the logbook and the pause of the trip answer alike.
			_, err = app.ParseEvent(event(t, "ARRIVAL", "Synthetic arrival", name))
			_, paused := app.ParseTransition(lifecycleOp(t, app.PauseOperationType, 1, map[string]any{"reason": nil}, name))
			if !errors.Is(paused, err) {
				t.Fatalf("%+v: event %v, pause %v", c, err, paused)
			}
		case "SUBMIT":
			_, err = app.ParseSubmit(submission(t, name))
		default:
			t.Fatal("unknown operation", c.Op)
		}
		switch {
		case errors.Is(err, app.ErrUnsupported):
			got.Answer = "UNSUPPORTED"
		case errors.Is(err, app.ErrMalformed):
			got.Answer = "MALFORMED"
		case err != nil:
			t.Fatal(err)
		}
		return got
	})
}
