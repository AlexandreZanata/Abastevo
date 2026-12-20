package adapters

import (
	"bytes"
	"context"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/revendasbilling"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LinkCase is the restricted queue projection. It never exposes a provider
// identifier, account, payment reference, referral or customer detail.
type LinkCase struct {
	ID         string
	Live       bool
	Reason     string
	OccurredAt time.Time
}

func ListCases(ctx context.Context, pool *pgxpool.Pool, after string) ([]LinkCase, error) {
	var cursor pgtype.UUID
	var err error
	if after != "" {
		cursor, err = uuid(after)
		if err != nil {
			return nil, err
		}
	}
	rows, err := db.New(pool).ReviewLinks(ctx, db.ReviewLinksParams{AfterCase: cursor, OnlyOpen: true})
	if err != nil {
		return nil, ErrUnavailable
	}
	result := make([]LinkCase, 0, len(rows))
	for _, r := range rows {
		result = append(result, LinkCase{ID: r.ID.String(), Live: r.Live, Reason: r.Reason, OccurredAt: r.OccurredAt.Time.UTC()})
	}
	return result, nil
}

// MatchCase accepts a session only through the restricted operator's private
// input. Its only result is a disposition. It never writes to the database.
func MatchCase(ctx context.Context, pool *pgxpool.Pool, caseID, session string) (string, error) {
	id, err := uuid(caseID)
	if err != nil || !ref(session, "cs_") {
		return "", ErrUnavailable
	}
	rows, err := db.New(pool).ReviewLinks(ctx, db.ReviewLinksParams{CaseLookup: id})
	if err != nil || len(rows) != 1 {
		return "", ErrUnavailable
	}
	entry := rows[0]
	if !bytes.Equal(entry.SessionDigest, referenceDigest(entry.Live, session)) {
		return "", ErrConflict
	}
	if entry.Resolved {
		return "REVERSED", nil
	}
	if entry.Reason == "PROTECTED_BINDING" {
		return "PROTECTED", nil
	}
	return "OPEN", nil
}
