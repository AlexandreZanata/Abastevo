package orgapi_test

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

// The model is in contracts/lean/Abastevo/Rules/Emp0Page.lean.
func TestLeanEmp0PageSize(t *testing.T) {
	type in struct{ Limit int }
	leancontract.Replay(t, "emp0/page-size", func(c in) *int {
		page, err := orgapi.Page{Limit: c.Limit}.Normalize()
		if err != nil {
			if !errors.Is(err, orgapi.Malformed) || page != (orgapi.Page{}) {
				t.Errorf("%+v: refused as %v with %+v", c, err, page)
			}
			return nil
		}
		return &page.Limit
	})
}

// Number one of each kind made the cursor at second 1000; times are seconds.
func TestLeanEmp0PageCursor(t *testing.T) {
	type in struct {
		Origin, Company, Account, Member, Route, Filters int
		Genuine                                          bool
		Now                                              int64
	}
	pick := func(n int, first, second string) string {
		if n == 1 {
			return first
		}
		return second
	}
	ask := func(c in, at int64) (orgapi.Gateway, orgapi.Principal, string, string) {
		id, err := kernel.ParseOrgID(pick(c.Company, orgA, orgB))
		if err != nil {
			t.Fatal(err)
		}
		scope, err := kernel.NewOrgScope(id)
		if err != nil {
			t.Fatal(err)
		}
		gateway, _ := gatewayFixture(t)
		gateway.Origin = pick(c.Origin, origin, "https://other.example.invalid")
		gateway.Now = func() time.Time { return time.Unix(at, 0) }
		return gateway, orgapi.Principal{Actor: orgapi.Actor{AccountID: pick(c.Account, accountID, familyID)},
				Scope: scope, MembershipID: pick(c.Member, membershipID, familyID)},
			pick(c.Route, route, route+"/other"), pick(c.Filters, "a", "b")
	}
	leancontract.Replay(t, "emp0/page-cursor", func(c in) bool {
		maker, reader, path, filters := ask(in{Origin: 1, Company: 1, Account: 1, Member: 1, Route: 1, Filters: 1}, 1000)
		if !c.Genuine {
			maker.CursorSecret = []byte("another synthetic secret of the test")
		}
		token, err := maker.SealCursor(reader, path, filters, "after")
		if err != nil {
			t.Fatal(err)
		}
		gateway, reader, path, filters := ask(c, c.Now)
		key, err := gateway.OpenCursor(reader, path, filters, token)
		if err == nil && key != "after" || err != nil && (key != "" || !errors.Is(err, orgapi.Malformed)) {
			t.Errorf("%+v: opened as %q with %v", c, key, err)
		}
		return err == nil
	})
}
