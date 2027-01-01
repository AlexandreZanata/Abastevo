package application

import (
	"context"
	"errors"
	"testing"

	agreeapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/agreement/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// BR-AUTH-015: contracts/lean/Abastevo/Rules/AccessStation.lean. The agreements
// and the station profile ask the same question in two functions.
func TestLeanAccessStationAuthority(t *testing.T) {
	operators := map[int]string{0: "", 1: "04218406000104", 2: "00428184000195"}
	type in struct {
		Found, AccountLive bool
		Given, Operator    int
		Scopes             []string
		Scope              string
	}
	answer := func(err error) string {
		switch {
		case err == nil:
			return "OK"
		case errors.Is(err, agreeapp.ErrUnauthenticated), errors.Is(err, ErrManageGrant):
			return "NONE"
		case errors.Is(err, ErrAccountGone):
			return "ACCOUNT_GONE"
		case errors.Is(err, ErrManageStale):
			return "OPERATOR_CHANGED"
		}
		return err.Error()
	}
	leancontract.Replay(t, "access/station-authority", func(c in) string {
		grants := &manageGrants{}
		if c.Found {
			grants.grant = GrantRow{ID: "grant-1", OperatorCNPJ: operators[c.Given], Scopes: c.Scopes}
		}
		operator := func(context.Context, string) (string, bool, error) {
			return operators[c.Operator], c.Operator != 0, nil
		}
		live := func(context.Context, string) (bool, error) { return c.AccountLive, nil }
		_, agreements := StationAuthority{Grants: grants, OperatorOf: operator, AccountLive: live, StationOpen: openStation}.StationGrantTx(t.Context(), "station-1", "account-1", c.Scope)
		_, profile := liveGrant(t.Context(), ManagePorts{Grants: grants, OperatorOf: operator, AccountLive: live, StationOpen: openStation}, "account-1", "station-1", c.Scope)
		if answer(agreements) != answer(profile) {
			t.Errorf("%+v: agreements answer %v, the station profile %v", c, agreements, profile)
		}
		return answer(agreements)
	})
}
