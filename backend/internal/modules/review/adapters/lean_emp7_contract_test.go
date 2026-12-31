package adapters

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/review"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	permission "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// The model is contracts/lean/Abastevo/Rules/Emp7Approval.lean. The queries
// are answered from the case, so these tests hold what the code decides from
// their answers; the queries themselves have integration tests.

func emp7ID(n int) string { return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n) }

type emp7Standing struct {
	Required       int32
	Earlier        []int
	Given          int32
	Lowest         int64
	Member, Giver  int
	Right          string
	Submitted      int64
	Approved       int64
	Pending        bool
	recorded, told []any
}

// emp7Tx answers the queries of the approvals and keeps what was written.
type emp7Tx struct {
	pgx.Tx
	t *testing.T
	c *emp7Standing
}

func (tx emp7Tx) about(args []any, n int) {
	if want := []any{emp7ID(901), app.ExpenseApproval, emp7ID(500)}; !slices.Equal(args[:3], want) || len(args) != n {
		tx.t.Errorf("a query about another cost: %v", args)
	}
}

func (tx emp7Tx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	if !strings.Contains(sql, "name: ApprovalStanding :one") {
		tx.t.Fatal("unexpected query", sql)
	}
	tx.about(args, 6)
	tx.c.told = args[3:]
	return emp7Rows{rows: [][]any{{tx.c.Required, tx.c.Given, slices.Contains(tx.c.Earlier, tx.c.Member), tx.c.Lowest}}}.first()
}

func (tx emp7Tx) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	tx.about(args, 4)
	rows := &emp7Rows{at: -1}
	switch {
	case strings.Contains(sql, "name: EarlierApprovers :many"):
		for _, person := range tx.c.Earlier {
			rows.rows = append(rows.rows, []any{emp7ID(person)})
		}
	case strings.Contains(sql, "name: ApprovalSteps :many"):
		for range tx.c.Given {
			rows.rows = append(rows.rows, []any{pgtype.Timestamptz{Time: time.Unix(1_000_000, 0), Valid: true}, "synthetic", []byte(`{}`), ""})
		}
	default:
		tx.t.Fatal("unexpected query", sql)
	}
	return rows, nil
}

func (tx emp7Tx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if !strings.Contains(sql, "name: RecordApprovalStep :exec") || tx.c.recorded != nil {
		tx.t.Fatal("unexpected change", sql)
	}
	tx.about(args, 11)
	tx.c.recorded = args
	return pgconn.CommandTag{}, nil
}

type emp7Rows struct {
	pgx.Rows
	rows [][]any
	at   int
}

func (r emp7Rows) first() *emp7Rows { return &r }
func (r *emp7Rows) Next() bool      { r.at++; return r.at < len(r.rows) }
func (r *emp7Rows) Close()          {}
func (r *emp7Rows) Err() error      { return nil }
func (r *emp7Rows) Scan(into ...any) error {
	for i, value := range r.rows[r.at] {
		switch target := into[i].(type) {
		case *int32:
			*target = value.(int32)
		case *int64:
			*target = value.(int64)
		case *bool:
			*target = value.(bool)
		case *string:
			*target = value.(string)
		case *[]byte:
			*target = value.([]byte)
		case *pgtype.Timestamptz:
			*target = value.(pgtype.Timestamptz)
		default:
			return fmt.Errorf("no answer for %T", target)
		}
	}
	return nil
}

func emp7Scope(t *testing.T) kernel.OrgScope {
	t.Helper()
	id, err := kernel.ParseOrgID(emp7ID(901))
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

// later is the answer of the authority: the right over the whole company, or
// one that somebody outside the earlier approvals passed.
func (c *emp7Standing) later(t *testing.T) app.LaterApproval {
	return func(people []string) (bool, error) {
		if len(people) != len(c.Earlier) {
			t.Errorf("the authority was asked about %v", people)
		}
		return c.Right == "OWN" || c.Right == "PASSED" && !slices.Contains(people, emp7ID(c.Giver)), nil
	}
}

func TestLeanContractEmp7Approve(t *testing.T) {
	type out struct {
		Answer   string
		Step     int32
		Approved int64
	}
	scope, levels := emp7Scope(t), Levels{}
	leancontract.Replay(t, "emp7/approve", func(c emp7Standing) out {
		tx := emp7Tx{t: t, c: &c}
		source := app.ApprovalSource{Kind: app.ExpenseApproval, ID: emp7ID(500), Revision: 3, Sequence: 7, Amount: c.Submitted, Approved: c.Approved}
		allowed, err := levels.AllowedTx(t.Context(), tx, scope, source, c.later(t))
		if err != nil {
			t.Fatal(err)
		}
		last, err := levels.ApproveTx(t.Context(), tx, scope, source, emp7ID(c.Member), emp7ID(800), "synthetic", []byte(`{}`), allowed)
		// The limits judge what was submitted, for the person who approves.
		if !slices.Equal(c.told, []any{int64(3), c.Submitted, emp7ID(c.Member)}) {
			t.Errorf("the standing of another version, amount or person: %v", c.told)
		}
		for answer, refusal := range map[string]error{"SELF_APPROVAL": review.ErrSelfApproval, "DENIED": permission.ErrPermissionDenied, "CONFLICT": review.ErrConflict} {
			if errors.Is(err, refusal) && !last && c.recorded == nil {
				return out{Answer: answer}
			}
		}
		if err != nil || last == (c.recorded != nil) {
			t.Fatalf("%+v: last %v, %v", c, last, err)
		}
		if last {
			return out{Answer: "LAST"}
		}
		if c.recorded[3] != int64(3) || c.recorded[4] != int64(7) || c.recorded[9] != emp7ID(c.Member) {
			t.Errorf("a step of another version or person: %v", c.recorded)
		}
		return out{Answer: "STEP", Step: c.recorded[5].(int32), Approved: c.recorded[8].(int64)}
	})
}

func TestLeanContractEmp7ApprovalsSeen(t *testing.T) {
	type out struct {
		Required, Given int
		Open            bool
	}
	scope, levels := emp7Scope(t), Levels{}
	leancontract.Replay(t, "emp7/approvals-seen", func(c emp7Standing) *out {
		tx := emp7Tx{t: t, c: &c}
		source := app.ApprovalSource{Kind: app.ExpenseApproval, ID: emp7ID(500), Revision: 3, Sequence: 7, Amount: 1000}
		page, err := levels.ReadTx(t.Context(), tx, scope, source, emp7ID(c.Member), c.Pending, c.later(t))
		if err != nil {
			t.Fatal(err)
		}
		if page == nil {
			return nil
		}
		return &out{Required: page.Required, Given: len(page.Given), Open: page.OpenToYou}
	})
}

var _ q.DBTX = emp7Tx{}
