package moderationsuite

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	chargingadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/adapters/prepared"
	communityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters"
	driveradapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/adapters"
	feedbackadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/adapters"
	forumadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/adapters"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	moderationapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/application"
	moderationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	qualityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters"
	trustadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trust/adapters"
	trustdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trust/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// Ports wires every effect of a decision. Every closure writes in the
// transaction it receives; the caller chooses the store, which owns it.
func Ports(raw *pgxpool.Pool, store moderationapp.ActStore) moderationapp.ActPorts {
	// An invalidation is a rejection the contributor's account hears
	// about in the same transaction (B-BR-NOTIF-02).
	observations := communityadapters.NewStore(raw)
	observations.Decided = contributionNotices(contributionProducers(raw, identityadapters.NewRegistrar(raw), accountadapters.NewPGStore(raw)))
	return moderationapp.ActPorts{
		ApplyQualityReport:    (&qualityadapters.ReportStore{Pool: raw}).ApplyReviewTx,
		Clock:                 time.Now,
		NewID:                 jobs.NewUUIDv4,
		Store:                 store,
		InvalidateObservation: observations.InvalidateTx,
		InvalidateForumTarget: forumadapters.NewStore(raw).InvalidateForumTargetTx,
		RemoveDriverPhoto:     driveradapters.Store{Pool: raw}.RemoveReportedTx,
		SettleComment:         feedbackadapters.NewPGStore(raw).SettleReportedTx,
		SettleChargingObservation: func(ctx context.Context, tx pgx.Tx, observationID, action string) error {
			observations := chargingadapters.ObservationStore{Pool: raw}
			if action == moderationdomain.ActionInvalidate {
				return observations.HideTx(ctx, tx, observationID)
			}
			return observations.ReviewNoteTx(ctx, tx, observationID, action == moderationdomain.ActionDismiss)
		},
		BlockContributor: func(ctx context.Context, tx pgx.Tx, contributorRef, caseID, reason string, at time.Time) error {
			id, err := jobs.NewUUIDv4()
			if err != nil {
				return err
			}
			verdict, _, err := trustdomain.NewDecision(trustdomain.DecisionParams{
				ID: id, ContributorRef: contributorRef, Tier: trustdomain.TierBlocked, Reason: reason,
				CaseRefs: []string{caseID}, OccurredAt: at,
			})
			if err != nil {
				return err
			}
			_, err = trustadapters.NewStore(raw).AppendDecisionTx(ctx, tx, verdict)
			return err
		},
		EnqueueJob: func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
			_, err := jobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, time.Time{})
			return err
		},
	}
}
