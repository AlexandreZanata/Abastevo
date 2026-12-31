package application_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func emp4Minute(n int64) time.Time { return conflictAt.Add(time.Duration(n) * time.Minute) }

// emp4ID keeps an absent identity of the models absent.
func emp4ID(n int) string {
	if n == 0 {
		return ""
	}
	return id(n)
}

func emp4IDs(numbers []int) []string {
	out := make([]string, len(numbers))
	for i, n := range numbers {
		out[i] = emp4ID(n)
	}
	return out
}

// B-BR-EMP-408, 409 and 410: the command is read and then decided, as the store does.
func TestLeanContractEmp4ConflictDecision(t *testing.T) {
	type stored struct {
		ID    int
		Start int64
		Stop  *int64
	}
	type in struct {
		Kind                                     string
		Revision                                 int64
		Resolved                                 bool
		Trip                                     int
		Declared                                 int64
		AssetActive, AuthorCurrent, DriverActive bool
		Disposed                                 *int64
		Trips                                    []stored
		Choice                                   app.ConflictDecisionKind
		Expected                                 int64
		Reason                                   string
		Same                                     bool
	}
	leancontract.Replay(t, "emp4/conflict-decision", func(c in) string {
		view := heldStartView()
		view.OperationType, view.Revision = c.Kind, c.Revision
		view.Fact.TripID, view.Fact.Start.TripID = id(c.Trip), id(c.Trip)
		view.Fact.Start.Declared.OccurredAt = emp4Minute(c.Declared)
		if c.Kind != app.StartOperationType {
			view.Fact.Start = nil
		}
		if c.Resolved {
			view.Resolution = &protocol.ReviewResolution{}
		}
		for _, s := range c.Trips {
			other := app.ConflictTrip{TripID: id(s.ID), State: trip.InProgress, StartedAt: emp4Minute(s.Start)}
			if s.Stop != nil {
				other = finished(id(s.ID), emp4Minute(s.Start), emp4Minute(*s.Stop))
			}
			view.Trips = append(view.Trips, other)
		}
		facts := app.ConflictFacts{AssetActive: c.AssetActive, AuthorCurrent: c.AuthorCurrent, DriverActive: c.DriverActive}
		if c.Disposed != nil {
			facts.DisposedAt = ptr(emp4Minute(*c.Disposed))
		}
		order := app.ConflictDecisionInput{OperationID: id(90), ReviewItemID: view.ReviewItemID, ExpectedRevision: c.Expected, Decision: c.Choice}
		if !c.Same {
			order.ReviewItemID = id(99)
		}
		switch c.Reason {
		case "":
		case "BLANK":
			order.Reason = "  "
		case "CONTROL":
			order.Reason = "one\ntwo"
		default:
			letters, err := strconv.Atoi(c.Reason)
			if err != nil {
				t.Fatal(err)
			}
			order.Reason = strings.Repeat("é", letters)
		}
		command, err := app.NewConflictDecision(order)
		if err == nil {
			order, err = command.Snapshot()
		}
		if err == nil {
			err = app.DecideConflict(view, order, facts)
		}
		switch {
		case err == nil:
			return ""
		case errors.Is(err, app.ErrConflictUnacceptable):
			return "UNACCEPTABLE"
		case errors.Is(err, review.ErrConflict):
			return "CONFLICT"
		case errors.Is(err, review.ErrReasonRequired):
			return "REASON_REQUIRED"
		case errors.Is(err, review.ErrInvalid):
			return "INVALID"
		}
		return err.Error()
	})
}

// B-BR-EMP-410: who decides shares no identity with the author nor the driver.
func TestLeanContractEmp4ConflictSelf(t *testing.T) {
	type person struct {
		Account, Membership int
		Employees           []int
	}
	read := func(p person) app.ConflictParty {
		return app.ConflictParty{AccountID: emp4ID(p.Account), MembershipID: emp4ID(p.Membership), Employees: emp4IDs(p.Employees)}
	}
	type in struct {
		Reviewer person
		Parties  []person
	}
	leancontract.Replay(t, "emp4/conflict-self", func(c in) bool {
		parties := make([]app.ConflictParty, len(c.Parties))
		for i, p := range c.Parties {
			parties[i] = read(p)
		}
		return app.SelfReview(read(c.Reviewer), parties...)
	})
}

// B-BR-EMP-412: which mission a start may name.
func TestLeanContractEmp4MissionNamed(t *testing.T) {
	type in struct {
		State                             trip.MissionState
		Linked                            bool
		Member, Employee, Vehicle, Author int
		Driver, Used                      int
	}
	leancontract.Replay(t, "emp4/mission-named", func(c in) bool {
		named := app.MissionStart{State: c.State, Linked: c.Linked, AssigneeMembershipID: emp4ID(c.Member),
			AssigneeEmployeeID: emp4ID(c.Employee), AssetID: emp4ID(c.Vehicle)}
		return app.MissionEligible(named, emp4ID(c.Author), emp4ID(c.Driver), emp4ID(c.Used))
	})
}
