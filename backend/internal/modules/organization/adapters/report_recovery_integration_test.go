//go:build integration

package adapters_test

import (
	"context"
	"testing"

	intelligencepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	exports "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Drive the same tenant read, PDF renderer and independent verifier through a
// disposable fault-injection pool. No external object is created.
func reportRecoveryFixture(t *testing.T, x trackingState, pool *pgxpool.Pool) func(context.Context) error {
	t.Helper()
	registry, e := exportapp.NewRegistry(intelligencepg.ExportFormats(pool, reportRights{})...)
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
			return e
		}
		file, e := sink.Result()
		if e != nil {
			return e
		}
		proof, e := exports.InspectReport(in.ExportID, file.Bytes)
		if e != nil || proof.File != file.SHA256 {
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
