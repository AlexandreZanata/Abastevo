package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	feedbackpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/application"
	feedback "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/domain"
	identitypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	identity "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	moderationpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/adapters"
	moderation "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	"github.com/jackc/pgx/v5"
)

// offlineFeedback keeps the same limits and moderation policy as the live
// routes while enlisting their effects in the receipt transaction.
func offlineFeedback(enabled bool, store *feedbackpg.PGStore, service *app.Service, accounts *accountpg.PGStore, hasher account.CodeHasher, limiter *identitypg.Limiter, cases *moderationpg.Store) app.OfflineWriter {
	if !enabled {
		return nil
	}
	return feedbackpg.Offline{
		Store: store, Service: service,
		SessionTx: func(ctx context.Context, tx pgx.Tx, owner, family, token string) error {
			err := accounts.RequireFeedbackSessionTx(ctx, tx, owner, family, token, hasher)
			switch {
			case errors.Is(err, account.ErrCodeUnknown):
				return feedback.ErrSessionInvalid
			case errors.Is(err, account.ErrAccountSuspended):
				return feedback.ErrAuthorForbidden
			}
			return err
		},
		QuotaTx: func(tx pgx.Tx) app.ReportQuota {
			return func(ctx context.Context, accountID, operation string) (time.Duration, error) {
				digest := sha256.Sum256([]byte("feedback-" + operation + ":" + accountID))
				retry, err := limiter.CheckTx(ctx, tx, hex.EncodeToString(digest[:]), identity.OperationWrite)
				var denial *identitypg.QuotaError
				if errors.As(err, &denial) {
					return retry, &feedback.QuotaDeniedError{RetryAfterSeconds: int64(math.Ceil(denial.RetryAfter.Seconds()))}
				}
				return retry, err
			}
		},
		CaseTx: func(tx pgx.Tx) app.OpenCase {
			return func(ctx context.Context, _ string, commentID, reason string) (string, error) {
				id, err := service.IDGen()
				if err != nil {
					return "", err
				}
				c, _, err := moderation.NewCase(moderation.CaseParams{ID: id, TargetType: moderation.TargetComment, TargetID: commentID,
					Priority: moderation.DefaultPriority(moderation.TargetComment), Reason: reason, Detail: "reported via feedback API", OpenedAt: time.Now()})
				if err != nil {
					return "", feedback.ErrReportInvalid
				}
				stored, _, err := cases.OpenCaseTx(ctx, tx, c)
				return stored, err
			}
		},
	}
}
