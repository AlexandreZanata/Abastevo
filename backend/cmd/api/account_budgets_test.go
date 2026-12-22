package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/metrics"
)

func TestAccountBudgetSignalCountsAndLogs(t *testing.T) {
	var out bytes.Buffer
	logger, err := telemetry.New(&out, "info", telemetry.RoleAPI)
	if err != nil {
		t.Fatal(err)
	}
	reg := metrics.NewRegistry()
	signal, err := accountBudgetSignal(reg, logger)
	if err != nil {
		t.Fatal(err)
	}
	signal(context.Background(), accountadapters.BudgetAccounts)
	signal(context.Background(), accountadapters.BudgetAccounts)
	signal(context.Background(), accountadapters.BudgetEmailCodes)
	for _, line := range []string{`account_budget_refusals_total{budget="accounts"} 2`, `account_budget_refusals_total{budget="email_codes"} 1`} {
		if !strings.Contains(reg.Expose(), line) {
			t.Errorf("metrics miss %q:\n%s", line, reg.Expose())
		}
	}
	if strings.Count(out.String(), "account.budget_refused") != 3 || !strings.Contains(out.String(), "email_codes") {
		t.Errorf("log %s", out.String())
	}
}
