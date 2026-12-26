package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/feedback"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/domain"
	"github.com/jackc/pgx/v5"
)

// Offline accepts only transaction-aware dependencies for session proof,
// report admission and moderation. The ordinary online service remains
// unchanged and its policy is reused with transaction-bound stores.
type Offline struct {
	Store     *PGStore
	Service   *app.Service
	SessionTx func(context.Context, pgx.Tx, string, string, string) error
	QuotaTx   func(pgx.Tx) app.ReportQuota
	CaseTx    func(pgx.Tx) app.OpenCase
}

func digestOffline(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Deliver atomically commits a receipt with its effects. The command digest
// includes the client's random key and excludes credentials. An old vote
// retry reads the current tally and never restores a prior choice.
func (s Offline) Deliver(ctx context.Context, account, family, token string, c app.OfflineCommand) (app.OfflineResult, error) {
	var empty app.OfflineResult
	if err := c.Validate(); err != nil {
		return empty, err
	}
	if s.Store == nil || s.Service == nil || s.SessionTx == nil || s.Service.IDGen == nil || s.Service.StationExists == nil || s.Service.Clock == nil || s.QuotaTx == nil || s.CaseTx == nil {
		return empty, domain.ErrGateRequired
	}
	actor, err := mustUUID(account)
	if err != nil {
		return empty, domain.ErrSessionInvalid
	}
	// Freeze the wire-independent field order across client and server releases.
	raw, err := json.Marshal([]any{"feedback.offline.v1", c.Key, c.Kind, c.Target, c.Product, c.Value, c.Revision})
	if err != nil {
		return empty, err
	}
	claim := q.ClaimOfflineReceiptParams{KeyDigest: digestOffline([]byte(c.Key)), AccountID: actor, IntentDigest: digestOffline(raw)}
	if c.Kind == app.OfflineComment {
		// Resolve this public directory lookup before taking a connection. The
		// FK rechecks the station identity at the actual insert.
		exists, err := s.Service.StationExists(ctx, c.Target)
		if err != nil {
			return empty, err
		}
		if !exists {
			return empty, domain.ErrTargetInvalid
		}
		id, err := s.Service.IDGen()
		if err != nil {
			return empty, err
		}
		claim.CreatedCommentID, err = mustUUID(id)
		if err != nil {
			return empty, err
		}
	}

	tx, err := s.Store.pool.Begin(ctx)
	if err != nil {
		return empty, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	guard := func() error { return s.SessionTx(ctx, tx, account, family, token) }
	if err := guard(); err != nil {
		return empty, err
	}
	queries := q.New(tx)
	n, err := queries.ClaimOfflineReceipt(ctx, claim)
	if err != nil {
		return empty, err
	}
	replay := n == 0
	if replay {
		claim.CreatedCommentID, err = queries.OwnOfflineReceipt(ctx, q.OwnOfflineReceiptParams{KeyDigest: claim.KeyDigest, AccountID: actor, IntentDigest: claim.IntentDigest})
		if errors.Is(err, pgx.ErrNoRows) {
			return empty, app.ErrOfflineConflict
		}
		if err != nil {
			return empty, err
		}
	}
	service := *s.Service
	bound := &PGStore{pool: tx}
	service.Store, service.Comments, service.Votes = bound, bound, bound
	// The locked session already established the active account. Scope the
	// service to exactly that actor and the preflighted directory station.
	service.CheckAccount = func(_ context.Context, id string) error {
		if id != account {
			return domain.ErrAuthorForbidden
		}
		return nil
	}
	service.StationExists = func(_ context.Context, id string) (bool, error) {
		return c.Kind == app.OfflineComment && id == c.Target, nil
	}
	service.ReportQuota, service.OpenCase = s.QuotaTx(tx), s.CaseTx(tx)
	if c.Kind == app.OfflineComment {
		if !claim.CreatedCommentID.Valid {
			return empty, app.ErrOfflineConflict
		}
		if replay {
			row, err := queries.LockComment(ctx, claim.CreatedCommentID)
			if errors.Is(err, pgx.ErrNoRows) {
				return empty, domain.ErrCommentNotFound
			}
			if err != nil {
				return empty, err
			}
			if row.AccountID != actor || row.DeletedAt.Valid || row.Visibility == domain.VisibilityHidden {
				return empty, domain.ErrCommentNotFound
			}
		}
	} else {
		target, err := mustUUID(c.Target)
		if err != nil {
			return empty, domain.ErrCommentNotFound
		}
		row, err := queries.LockComment(ctx, target)
		if errors.Is(err, pgx.ErrNoRows) {
			return empty, domain.ErrCommentNotFound
		}
		if err != nil {
			return empty, err
		}
		if row.DeletedAt.Valid || row.Visibility == domain.VisibilityHidden {
			return empty, domain.ErrCommentNotFound
		}
		if int(row.Revision) != c.Revision {
			return empty, domain.ErrStaleRevision
		}
	}
	result, err := deliver(ctx, &service, account, c, replay, uuidString(claim.CreatedCommentID))
	if err != nil {
		return empty, err
	}
	if err := guard(); err != nil {
		return empty, err
	}
	if err := tx.Commit(ctx); err != nil {
		return empty, err
	}
	return result, nil
}

func deliver(ctx context.Context, s *app.Service, owner string, c app.OfflineCommand, replay bool, createdID string) (app.OfflineResult, error) {
	var result app.OfflineResult
	var err error
	switch c.Kind {
	case app.OfflineComment:
		if !replay {
			s.IDGen = func() (string, error) { return createdID, nil }
			if _, err := s.SubmitComment(ctx, owner, c.Target, c.Product, c.Value); err != nil {
				return result, err
			}
		}
		result.Comment, err = s.ViewComment(ctx, createdID)
	case app.OfflineVote:
		if replay {
			result.Tally, err = s.Tally(ctx, c.Target)
		} else {
			vote, voteErr := s.Vote(ctx, owner, c.Target, c.Value)
			result.Tally, err = vote.Tally, voteErr
		}
	case app.OfflineReport:
		if !replay {
			err = s.ReportComment(ctx, owner, c.Target, c.Value)
		}
	default:
		return result, domain.ErrTargetInvalid
	}
	return result, err
}
