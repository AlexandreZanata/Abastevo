package cash

import (
	"errors"
	"testing"
)

func TestOpeningAccounts(t *testing.T) {
	for kind, direction := range map[string]string{"OPENING_RECEIVABLE": "IN", "OPENING_PAYABLE": "OUT"} {
		p, err := Account{Kind: kind, Face: 500, Revision: 1}.Position()
		if err != nil || p.Direction != direction || p.Balance != 500 || p.State != "OPEN" {
			t.Fatal(kind, p, err)
		}
	}
	for _, kind := range []string{"OPENING", "OPENING_CASH"} {
		if _, err := (Account{Kind: kind, Face: 500, Revision: 1}).Position(); !errors.Is(err, ErrUnavailable) {
			t.Fatal("not an account", kind, err)
		}
	}
}
