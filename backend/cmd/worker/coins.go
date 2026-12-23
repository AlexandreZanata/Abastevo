package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	coinsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters"
	coinsjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters/jobs"
	coinsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	coinsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	communityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

// coinsVisitAttempts is the number of tries of a visit whose first one, inside
// the price validation, failed. The receipt lives for 24 hours.
const coinsVisitAttempts = 5

func newCoins(raw *pgxpool.Pool, premium coinsapp.Premium, enabled bool) *coinsapp.Service {
	return &coinsapp.Service{
		Store: coinsadapters.NewStore(raw, premium), Enabled: enabled,
		TermsVersion: coinsdomain.CurrentTermsVersion, Clock: time.Now, NewID: jobs.NewUUIDv4,
	}
}

// visitRecorder is the part of the coins service that a validated price uses.
type visitRecorder interface {
	On() bool
	RecordValidated(ctx context.Context, tx pgx.Tx, observationID string) (bool, error)
}

// coinsVisits records the visit of a validated price inside the transaction
// that validates it, so that a price of a joined driver never commits without
// its visit or without the job that will create it.
//
// The attempt runs in a savepoint and not directly in the transaction: a
// failure of the coins must never undo or repeat a price validation, and
// without a savepoint PostgreSQL would refuse everything after the first
// error. It is not simply ignored either, because nothing else would create
// the visit later. The failure becomes a durable job of the same transaction.
// Only when that job cannot be queued does the validation fail and retry: then
// the transaction or the database itself is broken, and the price could not
// commit anyway.
func coinsVisits(service visitRecorder, enqueue func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error, logger *telemetry.Logger) communityapp.DecisionNotifier {
	return func(ctx context.Context, tx pgx.Tx, n communityapp.DecisionNotice) error {
		if !n.Validated || !service.On() {
			return nil
		}
		_, err := service.RecordValidated(ctx, tx, n.ObservationID)
		if err == nil {
			return nil
		}
		payload, dedupe, encodeErr := coinsjobs.VisitJob(n.ObservationID)
		if encodeErr != nil {
			return encodeErr
		}
		if err := enqueue(ctx, tx, coinsjobs.VisitKind, payload, dedupe); err != nil {
			return err
		}
		logger.Warn(ctx, "coins.visit-postponed", "a coins visit will be created by a later job", slog.String("error", err.Error()))
		return nil
	}
}

func enqueueCoinsVisit(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
	_, err := jobs.Enqueue(ctx, tx, kind, payload, dedupe, coinsVisitAttempts, time.Time{})
	return err
}

// decided calls each hook in order and stops at the first error.
func decided(hooks ...communityapp.DecisionNotifier) communityapp.DecisionNotifier {
	return func(ctx context.Context, tx pgx.Tx, n communityapp.DecisionNotice) error {
		for _, hook := range hooks {
			if err := hook(ctx, tx, n); err != nil {
				return err
			}
		}
		return nil
	}
}

// coinsVisitHandler creates a postponed visit in its own transaction.
func coinsVisitHandler(service visitRecorder, raw *pgxpool.Pool) jobs.Handler {
	return coinsjobs.Visit{Record: func(ctx context.Context, observationID string) error {
		return pgx.BeginFunc(ctx, raw, func(tx pgx.Tx) error {
			_, err := service.RecordValidated(ctx, tx, observationID)
			return err
		})
	}}
}

// coinsSweepHandler logs only counts.
func coinsSweepHandler(service coinsjobs.Sweeper, logger *telemetry.Logger) jobs.Handler {
	return coinsjobs.Sweep{Service: service, Report: func(ctx context.Context, c coinsjobs.Counts) {
		logger.Info(ctx, "coins.sweep", "coins visits processed",
			slog.Int("settled", c.Settled), slog.Int("credited", c.Credited), slog.Int("closed", c.Closed),
			slog.Int("reviews_ended", c.ReviewsEnded), slog.Int("forgotten", c.Forgotten))
	}}
}

// coinsExport adds the program data of the contributor's account to its data
// export (B-BR-COIN-20). Nil when there is none.
func coinsExport(ctx context.Context, service *coinsapp.Service, contributorID, contributorRef string) (*privacyapp.RawCoins, error) {
	data, err := service.AccountData(ctx, contributorID)
	if err != nil || data == nil {
		return nil, err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return &privacyapp.RawCoins{OwnerRef: contributorRef, Data: raw}, nil
}
