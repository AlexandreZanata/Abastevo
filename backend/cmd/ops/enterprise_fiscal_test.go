package main

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	fiscalbilling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/billing"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

func TestFiscalCheckoutCommandIsExactAndAttributed(t *testing.T) {
	const org, checkout, operation = "7b0e2a54-0000-4000-8000-0000000e0111", "7b0e2a54-0000-4000-8000-0000000e0121", "7b0e2a54-0000-4000-8000-0000000e0131"
	env := func(name string) string {
		if name == "ANPFUEL_OPERATOR_ID" {
			return testOperator
		}
		return ""
	}
	args := []string{"resolve", "--org", org, "--checkout", checkout, "--reason", "link.unused", "--operation-id", operation}
	in, err := parseFiscalCheckout(args, env)
	if err != nil || in.Scope.OrgID().String() != org || in.Checkout != checkout || in.OperationID != operation || in.Reason != "link.unused" || in.Operator != testOperator {
		t.Fatalf("resolution not preserved: %+v %v", in, err)
	}
	if in, err := parseFiscalCheckout([]string{"show", "--org", org}, env); err != nil || in.Checkout != "" {
		t.Fatal("list refused", err)
	}
	replace := func(at int, value string) []string { c := slices.Clone(args); c[at] = value; return c }
	for _, bad := range [][]string{
		nil, {"grant", "--org", org}, args[:3], args[:7], replace(2, "x"), replace(4, "x"), replace(4, operation), replace(6, "PAID"),
		replace(6, ""), replace(8, "x"), append(slices.Clone(args), "--force"), append(slices.Clone(args), "extra"),
		{"show", "--org", org, "--checkout", checkout}, append(slices.Clone(args), "--operator", "someone"),
	} {
		if _, err := parseFiscalCheckout(bad, env); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	if _, err := parseFiscalCheckout(args, func(string) string { return "" }); err == nil {
		t.Error("accepted an unattributed resolution")
	}
	if fiscalCheckoutError(fmt.Errorf("private: %w", fiscalbilling.ErrCheckoutWaiting)) != fiscalbilling.ErrCheckoutWaiting ||
		!errors.Is(fiscalCheckoutError(database.ErrUnsafeOrgRole), errUnsafeLogin) ||
		fiscalCheckoutError(errors.New("private")).Error() != "fiscal checkout resolution unavailable" {
		t.Error("unsafe refusal text")
	}
}
