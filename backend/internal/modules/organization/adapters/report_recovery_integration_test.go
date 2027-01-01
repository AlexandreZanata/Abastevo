//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	intelligencepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	memberpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	exports "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Drive the worker's requester check, tenant read, PDF renderer and independent
// verifier through a disposable fault-injection pool. No external object is created.
func reportRecoveryFixture(t *testing.T, x trackingState, pool *pgxpool.Pool) func(context.Context) error {
	t.Helper()
	authority := &orgpg.ExportAuthority{Memberships: memberpg.NewStore(pool), Roles: accesspg.NewStore(pool)}
	registry, e := exportapp.NewRegistry(intelligencepg.ExportFormats(pool, authority)...)
	if e != nil {
		t.Fatal(e)
	}
	format, ok := registry.Lookup(intelligencepg.TripLogbookPDFKind)
	if !ok {
		t.Fatal("logbook unavailable")
	}
	in := exportapp.ProduceInput{Scope: x.scope, ExportID: onboardingID(t), Requester: exportapp.Requester{AccountID: x.actor.AccountID, MembershipID: x.member}, Parameters: []byte("{}"), AsOf: databaseInstant(t, x.legalFixtureState)}
	return func(ctx context.Context) error {
		sink, e := exports.NewSink(exports.DefaultLimits())
		if e != nil {
			return e
		}
		if e = format.Produce(ctx, in, sink); e != nil {
			if errors.Is(e, exportapp.ErrRightsLost) && (sink.Rows() != 0 || sink.Bytes() != 0) {
				return exports.ErrIntegrity
			}
			return e
		}
		file, e := sink.Take()
		if e != nil {
			return e
		}
		proof, e := exports.InspectReport(in.ExportID, file.Bytes)
		if e != nil || !proof.ValidFor(in.ExportID) || proof.File != file.SHA256 {
			return exports.ErrIntegrity
		}
		return nil
	}
}

func TestRecoveryLogbookProbe(t *testing.T) {
	x := trackingFixture(t)
	if e := reportRecoveryFixture(t, x, x.f.Runtime)(t.Context()); e != nil {
		t.Fatal(e)
	}
}

func TestRecoveryLogbookProbeRechecksPermissionsOnRetry(t *testing.T) {
	x := trackingFixture(t)
	owner := reportRecoveryFixture(t, x, x.f.Runtime)
	fx := x.deviceFixtureState
	reader := deviceNewPerson(t, fx)
	role := auditorAddRole(t, fx, matrixPerson{member: reader.member}, "ADMIN")
	x.actor.AccountID, x.member = reader.auth.Account.ID, reader.member
	retry := reportRecoveryFixture(t, x, x.f.Runtime)
	if err := retry(t.Context()); err != nil {
		t.Fatal("authorized logbook", err)
	}
	auditorEndRole(t, fx, role)

	// The retried export keeps its original cutoff and identifier. Only the
	// requester's authority changes, independently of the owner's access.
	var calls sync.WaitGroup
	calls.Go(func() {
		if err := retry(t.Context()); !errors.Is(err, exportapp.ErrRightsLost) {
			t.Errorf("revoked requester got %v, want rights lost", err)
		}
	})
	calls.Go(func() {
		if err := owner(t.Context()); err != nil {
			t.Errorf("owner lost access: %v", err)
		}
	})
	calls.Wait()
}
