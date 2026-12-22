package moderationsuite

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	chargingadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/adapters/prepared"
	chargingdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/domain"
	moderationadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/adapters"
	moderationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// ChargingCases is the moderation queue of charging observations
// (B-BR-EV-13).
func ChargingCases(raw *pgxpool.Pool) chargingadapters.CaseQueue {
	return chargingCases{moderationadapters.NewStore(raw)}
}

type chargingCases struct{ store *moderationadapters.Store }

// Open files the observation with fixed text: the note and what a reporter
// wrote stay in their own rows, where account deletion reaches them. A review
// that nobody asked for waits behind every report.
func (c chargingCases) Open(ctx context.Context, tx pgx.Tx, observationID, reason string) error {
	id, err := jobs.NewUUIDv4()
	if err != nil {
		return err
	}
	priority := moderationdomain.PriorityP2
	if reason == chargingdomain.ReasonNoteReview {
		priority = moderationdomain.PriorityP3
	}
	filed, _, err := moderationdomain.NewCase(moderationdomain.CaseParams{
		ID: id, TargetType: moderationdomain.TargetChargingObservation, TargetID: observationID,
		Priority: priority, Reason: reason, Detail: "charging observation", OpenedAt: time.Now(),
	})
	if err != nil {
		return err
	}
	_, _, err = c.store.OpenCaseTx(ctx, tx, filed)
	return err
}

func (c chargingCases) Supersede(ctx context.Context, tx pgx.Tx, observationID string) error {
	id, err := jobs.NewUUIDv4()
	if err != nil {
		return err
	}
	return c.store.SupersedeTx(ctx, tx, moderationdomain.TargetChargingObservation, observationID, moderationdomain.ActionParams{
		ID: id, ActorID: "system:author", Reason: "the author changed or withdrew the note", OccurredAt: time.Now(),
	})
}
