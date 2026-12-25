package adapters

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	community "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/community"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
)

// affectedKeysPage bounds one read of the keys that an erasure recomputes.
const affectedKeysPage = 100

// EraseContributor unlinks one owner's community footprint in the
// narrow erasure workflow (P07-T04, B-BR-016, ADR-008). Observations
// keep their price facts with one anonymized reference, so a person
// stays one vote. Confirmations, disputes and helpfulness votes unlink
// per row (pair uniqueness survives) and count no more: the helpfulness
// tallies are rebuilt here, and every price key the owner authored or
// confirmed gets exactly one consensus recompute job so projections
// converge without the erased votes. Disputes are no consensus input.
// Everything commits atomically; a concurrent new write converges on
// ledger replay.
func (s *Store) EraseContributor(ctx context.Context, ref, anon string, enqueue func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error) (unlinkedObs, unlinkedVotes int64, keys int, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tq := community.New(tx)
	// Affected keys resolve before unlinking, while the owner
	// reference still selects them.
	var affected []domain.PriceKey
	for {
		var after *domain.PriceKey
		if len(affected) > 0 {
			after = &affected[len(affected)-1]
		}
		page, err := affectedContributorKeys(ctx, tq, ref, after, affectedKeysPage)
		if err != nil {
			return 0, 0, 0, err
		}
		affected = append(affected, page...)
		if len(page) < affectedKeysPage {
			break
		}
	}
	if _, err := tq.ErasePhotoCaptures(ctx, ref); err != nil {
		return 0, 0, 0, err
	}
	// The anonymized reference is an opaque token: it never parses as
	// identity and never resolves to a contributor.
	unlinkedObs, err = tq.UnlinkObservations(ctx, community.UnlinkObservationsParams{
		ContributorRef: ref, AnonRef: anon,
	})
	if err != nil {
		return 0, 0, 0, err
	}
	conf, err := tq.UnlinkConfirmations(ctx, ref)
	if err != nil {
		return 0, 0, 0, err
	}
	disp, err := tq.UnlinkDisputes(ctx, ref)
	if err != nil {
		return 0, 0, 0, err
	}
	helpful, err := eraseHelpfulnessVotes(ctx, tq, ref, time.Now())
	if err != nil {
		return 0, 0, 0, err
	}
	for _, key := range affected {
		if err := enqueue(ctx, tx, "community-consensus", consensusKeyPayload(key), "consensus:erase:"+anon+":"+application.PriceKeyString(key)); err != nil {
			return 0, 0, 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, 0, err
	}
	return unlinkedObs, conf + disp + helpful, len(affected), nil
}
