package application

import "math/big"

// Only labels explicitly assigned at posting are part of a receipt.
// The two derived reporting categories cannot be supplied by a writer.
func expenseCategory(category string) bool {
	switch category {
	case "RENT", "UTILITIES", "PAYROLL", "TAXES", "SERVICES", "MAINTENANCE", "TRANSPORT", "OTHER":
		return true
	}
	return false
}

type ExpenseRow struct {
	Category string `json:"category"`
	Charges  string `json:"charges_centavos"`
	Reversed string `json:"reversed_centavos"`
	Net      string `json:"net_centavos"`
}

// ExpensesReconcile checks the optional partition before exposing any
// report. PostgreSQL SUM(bigint) can exceed even int64.
func (r Report) ExpensesReconcile() bool {
	if r.ExpenseBreakdown == nil {
		return false
	}
	var sum, charges, reversed big.Int
	var prev string
	for _, g := range r.ExpenseBreakdown {
		if g.Category <= prev || !(expenseCategory(g.Category) || g.Category == "STOCK_CONSUMPTION" || g.Category == "UNCLASSIFIED") {
			return false
		}
		prev = g.Category
		if _, ok := charges.SetString(g.Charges, 10); !ok || charges.Sign() < 0 || charges.String() != g.Charges {
			return false
		}
		if _, ok := reversed.SetString(g.Reversed, 10); !ok || reversed.Sign() < 0 || reversed.String() != g.Reversed {
			return false
		}
		if charges.Sub(&charges, &reversed).String() != g.Net {
			return false
		}
		sum.Add(&sum, &charges)
	}
	return sum.String() == r.Expense
}
