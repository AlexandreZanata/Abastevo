package application

import (
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
)

func TestEstablishmentChoice(t *testing.T) {
	const id = "7b0e2a54-0000-4000-8000-000000002001"
	for raw, want := range map[string][2]bool{"": {true, true}, id: {true, true}, site.Company: {false, true}, site.Default: {false, false},
		"7B0E2A54-0000-4000-8000-000000002001": {false, false}, "all": {false, false}, "x": {false, false}} {
		if ValidEstablishment(raw, false) != want[0] || ValidEstablishment(raw, true) != want[1] {
			t.Error(raw)
		}
	}
	var ids []string
	for i := range MaxGrantEstablishments {
		ids = append(ids, fmt.Sprintf("7b0e2a54-0000-4000-8000-0000000020%02d", i))
	}
	if !ValidEstablishments(nil) || !ValidEstablishments(ids) || ValidEstablishments(append(ids, id[:35]+"f")) {
		t.Error("list size")
	}
	for _, bad := range [][]string{{""}, {id, id}, {site.Company}, {site.Default}, {"x"}} {
		if ValidEstablishments(bad) {
			t.Error(bad)
		}
	}
}

// B-BR-FIS-209. What a withdrawn establishment still accepts.
func TestNewBusinessNeedsAnOpenEstablishment(t *testing.T) {
	for kind, opens := range map[ledger.Kind]bool{ledger.Purchase: true, ledger.Sale: true, ledger.Service: true, ledger.Expense: true, ledger.Opening: true,
		ledger.OpeningCash: true, ledger.OpeningPayable: true, ledger.OpeningReceivable: true, ledger.Count: false, ledger.Withdrawal: false,
		ledger.Return: false, ledger.Reversal: false, ledger.Correction: false, ledger.Transfer: false} {
		if (Input{Kind: kind}).Opens() != opens {
			t.Error(kind)
		}
	}
}
