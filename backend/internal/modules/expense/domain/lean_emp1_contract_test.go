package domain_test

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Expense.lean. Organization 1
// of the model is the scope of every request.

func leanExpenseCode(t *testing.T, err error) string {
	t.Helper()
	for known, code := range map[error]string{expense.ErrInvalid: "INVALID", expense.ErrScope: "SCOPE",
		expense.ErrNotCostOrigin: "NOT_COST_ORIGIN", expense.ErrCompanyExceedsPaid: "COMPANY_EXCEEDS_PAID",
		expense.ErrDuplicateCost: "DUPLICATE_COST", expense.ErrOutOfPeriod: "OUT_OF_PERIOD"} {
		if errors.Is(err, known) {
			return code
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return ""
}

// leanSource is a source of an organization, or nothing when both are zero.
func leanSource(t *testing.T, org, id int) *expense.SourceRef {
	t.Helper()
	if org == 0 {
		return nil
	}
	ref, err := expense.NewSourceRef(scope(t, org), uuid(id))
	if err != nil {
		t.Fatal(err)
	}
	return &ref
}

func leanExpense(t *testing.T, s kernel.OrgScope, id int, origin expense.Origin, company string,
	at time.Time) expense.Expense {
	t.Helper()
	in := input(t, s, id, company)
	in.Origin, in.Competence.OccurredAt = origin, at
	return build(t, s, in)
}

func TestLeanEmp1ExpenseOrigin(t *testing.T) {
	type in struct {
		Kind              string
		SourceOrg, Source int
	}
	type out struct{ Error, Value string }
	s := scope(t, 1)
	leancontract.Replay(t, "emp1/expense-origin", func(c in) out {
		origin, err := expense.NewOrigin(s, expense.OriginKind(c.Kind), leanSource(t, c.SourceOrg, c.Source))
		if err != nil {
			if _, parsed := expense.ParseOriginKind(c.Kind); parsed != nil && !errors.Is(parsed, err) {
				t.Errorf("%+v: the kind is read as %v and the origin as %v", c, parsed, err)
			}
			return out{Error: leanExpenseCode(t, err)}
		}
		key := leanExpense(t, s, 7, origin, "1", time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)).OriginKey()
		if key.OrganizationID() != s.OrgID() {
			t.Errorf("%+v: the key is of another organization", c)
		}
		source, err := strconv.Atoi(strings.TrimPrefix(key.Source(), "9e000000-0000-4000-8000-"))
		if err != nil {
			t.Fatal(err)
		}
		return out{Value: fmt.Sprintf("%s %d", key.Kind(), source)}
	})
}

func TestLeanEmp1ExpenseAmounts(t *testing.T) {
	type in struct{ Paid, Company *string }
	type out struct{ Error, Value string }
	leancontract.Replay(t, "emp1/expense-amounts", func(c in) out {
		a, err := expense.NewAmounts(c.Paid, c.Company)
		if err != nil {
			return out{Error: leanExpenseCode(t, err)}
		}
		return out{Value: fmt.Sprintf("%d %d", a.PaidCentavos(), a.CompanyCentavos())}
	})
}

func TestLeanEmp1ExpenseCategory(t *testing.T) {
	type in struct{ Text string }
	leancontract.Replay(t, "emp1/expense-category", func(c in) bool {
		category, err := expense.ParseCategory(c.Text)
		if err == nil && category.Code() != c.Text {
			t.Errorf("%q was changed to %q", c.Text, category.Code())
		}
		return err == nil
	})
}

func TestLeanEmp1ExpenseDay(t *testing.T) {
	type in struct {
		Organization, Entry string
		Unit                *string
		At                  int64
	}
	s := scope(t, 1)
	leancontract.Replay(t, "emp1/expense-day", func(c in) int64 {
		in := input(t, s, 1, "1")
		in.Competence = &orgtime.Declaration{OccurredAt: time.Unix(c.At, 0).UTC(), EntryZone: c.Entry}
		in.Zones = orgtime.ReportingZones{Organization: c.Organization, Unit: c.Unit}
		day, err := time.Parse(time.DateOnly, build(t, s, in).Reporting().Day)
		if err != nil {
			t.Fatal(err)
		}
		return day.Unix() / 86400
	})
}

func TestLeanEmp1ExpenseTotals(t *testing.T) {
	type entry struct {
		ID, Org, Source, Day int
		Company              int64
		Kind                 expense.OriginKind
		State                expense.ReviewState
	}
	type in struct {
		Start, Stop int
		Entries     []entry
	}
	type total struct {
		Approved, Pending, Both                    string
		ApprovedCount, PendingCount, ExcludedCount int
	}
	type out struct {
		Error string
		Value *total
	}
	// Noon in the zone of the operation, so the day of the model is the reporting day.
	noon := func(day int) time.Time { return time.Date(2026, 10, 31+day, 15, 0, 0, 0, time.UTC) }
	leancontract.Replay(t, "emp1/expense-totals", func(c in) out {
		var entries []expense.Entry
		for _, e := range c.Entries {
			s := scope(t, e.Org)
			var source *expense.SourceRef
			if e.Kind != expense.KindDirect {
				source = leanSource(t, e.Org, e.Source)
			}
			origin, err := expense.NewOrigin(s, e.Kind, source)
			if err != nil {
				t.Fatal(err)
			}
			entries = append(entries, expense.Entry{State: e.State,
				Expense: leanExpense(t, s, e.ID, origin, strconv.FormatInt(e.Company, 10), noon(e.Day))})
		}
		period, err := expense.NewReportingPeriod(noon(c.Start).Format(time.DateOnly), noon(c.Stop).Format(time.DateOnly))
		if err != nil {
			return out{Error: leanExpenseCode(t, err)}
		}
		got, err := expense.Totals(scope(t, 1), period, expense.BasisApproved, entries)
		if err != nil {
			return out{Error: leanExpenseCode(t, err)}
		}
		both, err := expense.Totals(scope(t, 1), period, expense.BasisIncludesPending, entries)
		if err != nil {
			t.Fatal(err)
		}
		if got.IncludesPending() || !both.IncludesPending() || got.ApprovedCentavos().Cmp(got.FigureCentavos()) != 0 {
			t.Errorf("%+v: the figure does not say what it has", c)
		}
		return out{Value: &total{Approved: got.FigureCentavos().String(), Pending: got.PendingCentavos().String(),
			Both:          both.FigureCentavos().String(),
			ApprovedCount: got.ApprovedCount(), PendingCount: got.PendingCount(), ExcludedCount: got.ExcludedCount()}}
	})
}
