//go:build integration

package adapters

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// B-BR-A02: the issuance tells the mail text whether the address already
// opens an account, and only that.
func TestPGIssuedCodeKnowsWhetherItOpensAnAccount(t *testing.T) {
	svc, clock, _ := freshService(t)
	issue := func(address string) (bool, bool) {
		t.Helper()
		clock.advance(61 * time.Second)
		id, err := svc.IDGen()
		if err != nil {
			t.Fatal(err)
		}
		admitted, hasAccount, err := svc.Store.TryIssueCode(t.Context(), domain.EmailCode{
			ID: id, AddressHash: domain.AddressHash(address), Salt: "salt", Hash: "hash", IssuedAt: clock.NowUnix(),
		}, clock.NowUnix())
		if err != nil {
			t.Fatal(err)
		}
		return admitted, hasAccount
	}
	pgRequest(t, svc, "ana@example.invalid")
	ana, err := svc.SignUp(t.Context(), "Ana Silva", "ana@example.invalid", "482916")
	if err != nil {
		t.Fatal(err)
	}
	if admitted, hasAccount := issue("ana@example.invalid"); !admitted || !hasAccount {
		t.Errorf("existing account: admitted %v, account %v", admitted, hasAccount)
	}
	if admitted, hasAccount := issue("new@example.invalid"); !admitted || hasAccount {
		t.Errorf("new address: admitted %v, account %v", admitted, hasAccount)
	}
	// A refusal says nothing about the account, not even inside the service.
	if _, err := svc.Store.(*PGStore).pool.Exec(t.Context(), `UPDATE accounts SET status='suspended' WHERE id=$1`, ana.Account.ID); err != nil {
		t.Fatal(err)
	}
	if admitted, hasAccount := issue("ana@example.invalid"); admitted || hasAccount {
		t.Errorf("suspended account: admitted %v, account %v", admitted, hasAccount)
	}
}
