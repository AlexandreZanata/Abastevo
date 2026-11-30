//go:build integration

package adapters_test

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// BR-AUTH-016: the owner-protection fact is a live organization-wide OWNER
// period of the selected membership, whatever its state. Scheduled and ended
// periods and other roles are not owners; another organization sees nothing.
func TestHoldsOwnerTxSeesOnlyLiveOrganizationWideOwnerPeriods(t *testing.T) {
	f, a, b := fixture(t)
	activate(t, f, a, 610, 710, "OWNER")
	activate(t, f, a, 611, 711, "DRIVER")
	activate(t, f, a, 612, 712, "OWNER")
	seed(t, f, a, 613)
	seed(t, f, a, 614)
	now := time.Now().UTC()
	if err := database.WithOrgTx(t.Context(), f.Runtime, a, func(tx pgx.Tx) error {
		if err := insert(t, tx, a, 713, 613, "OWNER", "ORG", a.OrgID().String(), now.Add(time.Hour), nil); err != nil {
			return err
		}
		if err := insert(t, tx, a, 714, 614, "OWNER", "ORG", a.OrgID().String(), now, now.Add(time.Hour)); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `UPDATE org_role_assignments SET ended_at=clock_timestamp(),revision=revision+1 WHERE org_id=$1 AND id=$2`, a.OrgID().String(), key(712))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	store := adapters.NewStore(f.Runtime)
	holds := func(s kernel.OrgScope, member string) bool {
		t.Helper()
		var held bool
		if err := database.WithOrgTx(t.Context(), f.Runtime, s, func(tx pgx.Tx) error {
			var err error
			held, err = store.HoldsOwnerTx(t.Context(), tx, s, member)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return held
	}
	for member, want := range map[int]bool{610: true, 611: false, 612: false, 613: false, 614: true} {
		if holds(a, key(member)) != want {
			t.Fatal("owner protection fact", member, want)
		}
	}
	if holds(b, key(610)) {
		t.Fatal("another organization's owner leaked")
	}
	if err := database.WithOrgTx(t.Context(), f.Runtime, a, func(tx pgx.Tx) error {
		if _, err := store.HoldsOwnerTx(t.Context(), tx, a, "bad"); err != d.ErrAssignmentInvalid {
			t.Fatal("invalid membership accepted", err)
		}
		if _, err := store.HoldsOwnerTx(t.Context(), tx, b, key(610)); err != d.ErrAssignmentScope {
			t.Fatal("foreign transaction scope accepted", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
