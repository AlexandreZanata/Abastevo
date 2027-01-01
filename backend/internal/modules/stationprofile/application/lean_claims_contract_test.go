package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	profiledomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// countingClaimStore counts the open requests that it holds, as the query does.
type countingClaimStore struct{ *fakeClaimStore }

func (s countingClaimStore) CountOpenClaims(_ context.Context, accountID string) (int64, error) {
	var open int64
	for _, row := range s.claims {
		if row.AccountID == accountID && profiledomain.ClaimOpen(row.State) {
			open++
		}
	}
	return open, nil
}

// BR-CLAIM-007 and 008: contracts/lean/Abastevo/Rules/ClaimsIntake.lean. One case is a
// story: requests, and what happens to them in between.
func TestLeanClaimsIntake(t *testing.T) {
	type step struct {
		Step                  string
		Account, Station, Key int
		Role, To              string
		Scopes                []string
	}
	type out struct {
		Answers []string
		Open    []int64
		Claims  int
	}
	name := func(kind string, n int) string {
		if n == 0 {
			return ""
		}
		return fmt.Sprintf("%s-%d", kind, n)
	}
	leancontract.Replay(t, "claims/intake", func(steps []step) out {
		ctx := t.Context()
		store := countingClaimStore{&fakeClaimStore{}}
		ports := claimPorts(store.fakeClaimStore)
		ids := 0
		ports.Store, ports.Tx = store, &fakeTransactions{claims: store}
		ports.NewID = func() (string, error) { ids++; return name("id", ids), nil }
		got := out{Answers: []string{}}
		for _, s := range steps {
			account, key := name("account", s.Account), name("key", s.Key)
			if s.Step == "ask" {
				claim, created, err := OpenClaim(ctx, ports, account, name("station", s.Station), s.Role, s.Scopes, key)
				answer := "REPEATED"
				switch {
				case errors.Is(err, ErrClaimAuth):
					answer = "ACCOUNT"
				case errors.Is(err, ErrClaimDuplicate):
					answer = "DUPLICATE"
				case errors.Is(err, ErrClaimQuota):
					answer = "QUOTA"
				case errors.Is(err, ErrClaimConflict):
					answer = "CONFLICT"
				case errors.Is(err, ErrClaimBusy):
					answer = "BUSY"
				case err != nil && (strings.Contains(err.Error(), "scope") || strings.Contains(err.Error(), "unknown role")):
					answer = "SCOPES"
				case err != nil:
					t.Fatal(err)
				case created:
					answer = "CREATED"
				}
				if err == nil && (claim.AccountID != account || claim.StationID != name("station", s.Station) || claim.Role != s.Role || strings.Join(claim.Scopes, ",") != strings.Join(s.Scopes, ",")) {
					t.Errorf("%+v answered with another request: %+v", s, claim)
				}
				got.Answers = append(got.Answers, answer)
				continue
			}
			row, err := store.ClaimByKey(ctx, account, key)
			if errors.Is(err, ErrClaimNotFound) {
				continue
			}
			switch s.Step {
			case "move":
				if profiledomain.ClaimOpen(row.State) {
					_, err = store.SetClaimState(ctx, row.ID, row.State, s.To)
				}
			case "retire":
				err = store.SupersedeDeclarations(ctx, row.ID)
			default:
				t.Fatalf("unknown step %q", s.Step)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		for _, account := range []int{1, 2} {
			open, _ := store.CountOpenClaims(ctx, name("account", account))
			got.Open = append(got.Open, open)
		}
		got.Claims = len(store.claims)
		return got
	})
}

// BR-CLAIM-035: the same file.
func TestLeanClaimsBusinessFields(t *testing.T) {
	leancontract.Replay(t, "claims/business-fields", func(fields map[string]string) map[string]string {
		saved, err := sanitizeBusinessFields(fields)
		if err != nil && !errors.Is(err, ErrManageFields) {
			t.Fatal(err)
		}
		return saved
	})
}
