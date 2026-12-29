package application

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
)

func TestExpensePartition(t *testing.T) {
	const large = "9223372036854775809"
	a := ExpenseRow{"OTHER", large, "1", "9223372036854775808"}
	b := ExpenseRow{"STOCK_CONSUMPTION", "0", large, "-" + large}
	r := Report{Expense: "-1", ExpenseBreakdown: []ExpenseRow{a, b}}
	if !r.ExpensesReconcile() {
		t.Fatal("exact negative partition")
	}
	for _, rows := range [][]ExpenseRow{
		nil, {}, {b, a}, {a, a, b}, {a}, {{"PAYROLL", "2", "2", "-1"}},
		{{"OTHER", "-1", "0", "-1"}}, {{"OTHER", "-2", "-1", "-1"}},
		{{"OTHER", "0", "01", "-1"}}, {{"OTHER", "0", "1", "-01"}}, {{"unknown", "0", "1", "-1"}},
	} {
		r.ExpenseBreakdown = rows
		if r.ExpensesReconcile() {
			t.Fatalf("bad partition accepted: %v", rows)
		}
	}
	if (Input{Kind: ledger.Service, Amount: new(int64), ExpenseCategory: "OTHER"}).Valid() {
		t.Fatal("category on service")
	}
}

func TestExpenseEmptyReport(t *testing.T) {
	r := Report{Expense: "0"}
	if b, err := json.Marshal(r); err != nil || strings.Contains(string(b), "expense_breakdown") || r.ExpensesReconcile() {
		t.Fatal("altered legacy shape")
	}
	r.ExpenseBreakdown = []ExpenseRow{}
	if b, err := json.Marshal(r); err != nil || !strings.Contains(string(b), `"expense_breakdown":[]`) || !r.ExpensesReconcile() {
		t.Fatal("lost empty breakdown")
	}
}
