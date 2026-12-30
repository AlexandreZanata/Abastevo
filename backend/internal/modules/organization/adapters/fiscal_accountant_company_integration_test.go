//go:build integration

package adapters_test

import (
	"errors"
	"testing"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/exports"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

// BUC-FIS-256. The reports and files include both branches. A member who
// can see the cash of one establishment must never see the combined balance.
func TestFiscalAccountantWholeCompany(t *testing.T) {
	x := newExportFixture(t)
	entity, _, branch := twoPlaces(t, x.splitFixture)
	other := x.branch(t, entity, "ZZTEST00000373")
	month, _ := x.fiscalMonth(t)
	period := fiscalBody{"from": month, "to": month}
	first := x.fiscalEntry(t, at(other, fiscalBody{"kind": "SERVICE", "amount_centavos": 1250}))
	second := x.fiscalEntry(t, at(branch, fiscalBody{"kind": "SERVICE", "amount_centavos": 3270}))
	statementFlow(t, x.splitFixture, first, "SETTLE", "", "SYNTHETIC-2561", 250, 1)
	statementFlow(t, x.splitFixture, second, "SETTLE", "", "SYNTHETIC-2562", 420, 1)

	v := x.income(t, x.finance, month, month)
	wantFields(t, v["total"].(fiscalBody), fiscalBody{"revenue_centavos": "4520", "result_centavos": "4520", "entries": float64(2)})
	_, sides := x.ageing(t, x.finance)
	if sides["IN"]["TOTAL"] != 3850 || sides["OUT"]["TOTAL"] != 0 {
		t.Fatal("the balance does not include both branches", sides)
	}

	local := x.as(t, "FINANCE", "UNIT")
	if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE org_units SET establishment_id=$2,revision=revision+1 WHERE org_id=$1 AND id=$3`, x.scope.OrgID().String(), branch, x.unit); err != nil {
		t.Fatal(err)
	}
	ours := x.call(t, local, fiscalCashRead, at(branch, fiscalBody{"month": month}), 200, "", "")
	wantFields(t, ours, fiscalBody{"receivable_centavos": "2850"})
	x.call(t, local, accountantIncome, period, 403, "FORBIDDEN", "fiscal.ledger.read")
	x.call(t, local, accountantAgeing, fiscalBody{}, 403, "FORBIDDEN", "fin.payment.record")

	// Exercise the transaction itself, without the HTTP permission check.
	authority, p := previewAuthority(x.splitFixture)
	p.Actor.AccountID, p.Actor.SessionID, p.Member = local.account, local.session, local.member
	catalog, err := audit.NewCatalog(fiscal.Definitions())
	if err != nil {
		t.Fatal(err)
	}
	store := fiscal.Store{Pool: x.f.Runtime, Authority: authority, Audit: auditpg.NewStore(x.f.Runtime, catalog), Reads: fiscal.NewReadSlots()}
	if _, err := store.Ageing(t.Context(), p); !errors.Is(err, site.ErrWhole) {
		t.Errorf("a unit must be refused the company balance in the transaction, got %v", err)
	}

	for _, tc := range []struct {
		kind, column string
		parameters   fiscalBody
		rows         int
		total        int64
	}{
		{exports.EntryListKind, "revenue", period, 2, 4520},
		{exports.IncomeKind, "revenue", period, 1, 4520},
		{exports.OpenBalanceKind, "open_amount", fiscalBody{}, 2, 3850},
		{exports.CashListKind, "amount", period, 2, 670},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			x.call(t, local, exportsPath+"/request", exportOf(t, tc.kind, tc.parameters), 403, "FORBIDDEN", "rpt.export.run")
			x.call(t, x.owner, exportsPath+"/request", exportOf(t, tc.kind, at(branch, tc.parameters)), 422, "VALIDATION_FAILED", "")
			rows, _ := x.list4(t, x.finance, tc.kind, tc.parameters)
			sum := sumOf(t, rows, tc.column, func(map[string]string) bool { return true })
			if len(rows) != tc.rows || sum != tc.total {
				t.Fatalf("want %d rows and %d centavos, got %d rows and %d centavos", tc.rows, tc.total, len(rows), sum)
			}
		})
	}
}
