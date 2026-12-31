package application_test

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// emp4Facts is what a fueling and its cost have in common. An identity is a
// number; 0 is one that is not canonical.
type emp4Facts struct {
	Operation, Digest, Asset, Author, Employee, Enrollment int
	Payer                                                  string
	Minute                                                 int64
	Zone                                                   int
	Offset                                                 int64
	Unit, Centre                                           *int
	Submitted                                              bool
}

type emp4Record struct {
	emp4Facts
	ID             int
	Origin         string
	Source         int
	Fueling        int
	SourceRevision int64
	Category       string
	Paid, Company  int64
	Day            int
	Revision       int64
}

func emp4ID(n int) string {
	if n == 0 {
		return "FR-001"
	}
	return id(n)
}

func emp4Optional(n *int) string {
	if n == nil {
		return ""
	}
	return emp4ID(*n)
}

func emp4Digest(n int) string {
	if n == 0 {
		return "sha256:x"
	}
	return "sha256:" + strings.Repeat(strconv.Itoa(n), 64)
}

func emp4State(submitted bool) string {
	if submitted {
		return app.Submitted
	}
	return "APPROVED"
}

var emp4Start = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func (f emp4Facts) declared() orgtime.Declaration {
	zone := "America/Cuiaba"
	if f.Zone == 2 {
		zone = "America/Manaus"
	}
	return orgtime.Declaration{OccurredAt: emp4Start.Add(time.Duration(f.Minute) * time.Minute), EntryZone: zone, DeviceOffsetSeconds: f.Offset}
}

func (r emp4Record) stored() app.Record {
	day := fmt.Sprintf("2026-12-%02d", r.Day)
	reporting := orgtime.ReportingAttribution{Day: day, Zone: "America/Sao_Paulo", Source: "organization"}
	if r.Unit != nil {
		reporting = orgtime.ReportingAttribution{Day: day, Zone: "America/Cuiaba", Source: "unit"}
	}
	fueling := ""
	if r.Fueling != 0 {
		fueling = id(r.Fueling)
	}
	return app.Record{ID: emp4ID(r.ID), OriginKind: r.Origin, SourceID: emp4ID(r.Source), FuelingID: fueling, SourceRevision: r.SourceRevision,
		OperationID: emp4ID(r.Operation), PayloadDigest: emp4Digest(r.Digest), AssetID: emp4ID(r.Asset), AuthorMembershipID: emp4ID(r.Author),
		AuthorEmployeeID: emp4ID(r.Employee), EnrollmentID: emp4ID(r.Enrollment), Category: r.Category, Payer: r.Payer, Paid: r.Paid, Company: r.Company,
		Declared: r.declared(), Reporting: reporting, UnitID: emp4Optional(r.Unit), CostCentreID: emp4Optional(r.Centre), ReviewState: emp4State(r.Submitted), Revision: r.Revision}
}

// B-BR-EMP-445: the expense that a stored fueling makes. The answer is
// compared as the whole stored record, so a field that is copied wrong fails.
func TestLeanContractEmp4ExpenseProject(t *testing.T) {
	type in struct {
		emp4Facts
		Expense, ID    int
		Zoned          bool
		Revision, Paid int64
	}
	leancontract.Replay(t, "emp4/expense-project", func(c in) *emp4Record {
		given := orgtime.ReportingZones{Organization: "America/Sao_Paulo"}
		if c.Zoned {
			given = zones("America/Cuiaba")
		}
		got, err := app.ProjectFueling(scope(t, 65), emp4ID(c.Expense), app.FuelingSource{ID: emp4ID(c.ID), OperationID: emp4ID(c.Operation), PayloadDigest: emp4Digest(c.Digest),
			Revision: c.Revision, AssetID: emp4ID(c.Asset), AuthorMembershipID: emp4ID(c.Author), AuthorEmployeeID: emp4ID(c.Employee), EnrollmentID: emp4ID(c.Enrollment),
			Declared: c.declared(), Paid: c.Paid, Payer: c.Payer, UnitID: emp4Optional(c.Unit), CostCentreID: emp4Optional(c.Centre), ReviewState: emp4State(c.Submitted)}, given)
		if err != nil {
			if !errors.Is(err, app.ErrUnavailable) || got != (app.Record{}) {
				t.Errorf("%+v: %v", c, err)
			}
			return nil
		}
		number := func(raw string) int {
			n, err := strconv.Atoi(raw[len(raw)-12:])
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		answer := emp4Record{emp4Facts: c.emp4Facts, ID: number(got.ID), Origin: got.OriginKind, Source: number(got.SourceID), Fueling: number(got.FuelingID),
			SourceRevision: got.SourceRevision, Category: got.Category, Paid: got.Paid, Company: got.Company, Day: 1, Revision: got.Revision}
		if whole := answer.stored(); got != whole {
			t.Errorf("%+v: a fact of the fueling changed", c)
		}
		return &answer
	})
}

// B-BR-EMP-446: what a projection does when a cost is stored already.
func TestLeanContractEmp4ExpenseDecide(t *testing.T) {
	type in struct {
		Requested emp4Record
		Stored    *emp4Record
	}
	leancontract.Replay(t, "emp4/expense-decide", func(c in) string {
		var stored *app.Record
		if c.Stored != nil {
			r := c.Stored.stored()
			r.ReceivedAt = emp4Start.Add(time.Hour)
			stored = &r
		}
		decision, err := app.DecideProjection(c.Requested.stored(), stored)
		switch {
		case errors.Is(err, app.ErrStale):
			return "STALE"
		case errors.Is(err, app.ErrUnavailable):
			return "UNAVAILABLE"
		case err != nil:
			t.Fatal(err)
		case decision == app.Insert:
			return "INSERT"
		case decision == app.Unchanged:
			return "UNCHANGED"
		}
		t.Fatal(decision)
		return ""
	})
}

// B-BR-EMP-444: which stored records are a cost.
func TestLeanContractEmp4ExpenseStored(t *testing.T) {
	leancontract.Replay(t, "emp4/expense-stored", func(c emp4Record) bool {
		value, err := c.stored().Expense(scope(t, 65))
		if err != nil {
			if !errors.Is(err, app.ErrUnavailable) {
				t.Fatal(err)
			}
			return false
		}
		if value.Amounts().PaidCentavos() != c.Paid || value.Amounts().CompanyCentavos() != c.Company {
			t.Errorf("%+v: the amounts changed", c)
		}
		return true
	})
}

// B-BR-EMP-447: the expense that a driver sends.
func TestLeanContractEmp4ExpenseSubmit(t *testing.T) {
	type in struct {
		Entity               bool
		Keys                 string
		Asset                bool
		Category             string
		Paid, Company        *int64
		Payer, Trip          string
		Attachments, Depends bool
		Soft                 string
		WithTrips            bool
	}
	centavos := func(value *int64) string {
		if value == nil {
			return "01"
		}
		return strconv.FormatInt(*value, 10)
	}
	leancontract.Replay(t, "emp4/expense-submit", func(c in) string {
		op := operation(t, func(envelope, payload map[string]any) {
			payload["category"], payload["payer"] = c.Category, c.Payer
			payload["paid_total"], payload["company_amount"] = centavos(c.Paid), centavos(c.Company)
			if !c.Entity {
				envelope["entity"] = map[string]any{"type": app.EntityType, "id": id(40), "expected_revision": 1}
			}
			if !c.Asset {
				payload["asset_id"] = "FR-001"
			}
			switch c.Trip {
			case "VALID":
				payload["trip_id"] = id(31)
			case "WRONG":
				payload["trip_id"] = "trip"
			}
			switch c.Keys {
			case "MISSING":
				delete(payload, "trip_id")
			case "EXTRA":
				payload["note"] = "x"
			}
			if c.Attachments {
				envelope["attachments"] = attachments()
			}
			if c.Depends {
				envelope["depends_on"] = []any{id(19)}
			}
			switch c.Soft {
			case "VALID":
				envelope["soft_references"] = []any{map[string]any{"type": "trip", "id": id(31)}}
			case "WRONG":
				envelope["soft_references"] = []any{map[string]any{"type": "mission", "id": id(31)}}
			}
		})
		read := app.ParseOperation
		if c.WithTrips {
			read = app.ParseOperationWithTrip
		}
		command, err := read(op)
		switch {
		case errors.Is(err, app.ErrMalformed):
			return "MALFORMED"
		case errors.Is(err, app.ErrUnsupported):
			return "UNSUPPORTED"
		case err != nil:
			t.Fatal(err)
		}
		v, err := command.Snapshot()
		if err != nil || v.Category != c.Category || v.Payer != c.Payer || v.Paid != *c.Paid || v.Company != *c.Company || !slices.Contains(app.DirectCategories(), v.Category) {
			t.Errorf("%+v: a value changed: %v", c, err)
		}
		return "ACCEPTED"
	})
}
