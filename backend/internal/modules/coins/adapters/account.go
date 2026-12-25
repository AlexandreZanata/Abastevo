package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	qcoins "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/coins"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// Joined reports whether the contributor's active account is in the program.
func (s *Store) Joined(ctx context.Context, contributorID string) (bool, error) {
	if !s.usable() {
		return false, domain.ErrUnavailable
	}
	joined, err := qcoins.New(s.Pool).JoinedContributor(ctx, contributorID)
	return joined, known(err)
}

// AccountData reads the program data of a contributor's account at one
// instant, for its data export (B-BR-COIN-20).
func (s *Store) AccountData(ctx context.Context, contributorID string, now time.Time) (*app.AccountData, error) {
	if !s.usable() {
		return nil, domain.ErrUnavailable
	}
	var data *app.AccountData
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := qcoins.New(tx)
		account, err := q.AccountOfContributor(ctx, contributorID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		row, found, err := member(ctx, q, idText(account))
		if err != nil || !found {
			return err
		}
		installations, err := q.Installations(ctx, account)
		if err != nil {
			return err
		}
		entries, err := q.LedgerPage(ctx, qcoins.LedgerPageParams{AccountID: account, RowLimit: app.MaxExportRows + 1})
		if err != nil {
			return err
		}
		visits, err := q.VisitPage(ctx, qcoins.VisitPageParams{AccountID: account, RowLimit: app.MaxExportRows + 1})
		if err != nil {
			return err
		}
		data = &app.AccountData{
			Policy: domain.PolicyVersion, Membership: membership(row, now), TermsAcceptedAt: row.TermsAcceptedAt.Time.UTC(),
			LeftAt: instant(row.LeftAt), Balance: int(row.Balance), Installations: make([]time.Time, 0, len(installations)),
			Truncated: len(entries) > app.MaxExportRows || len(visits) > app.MaxExportRows,
		}
		for _, at := range installations {
			data.Installations = append(data.Installations, at.Time.UTC())
		}
		data.Ledger = ledgerEntries(entries[:min(len(entries), app.MaxExportRows)])
		data.Visits = make([]app.ExportVisit, 0, len(visits))
		for _, v := range visits[:min(len(visits), app.MaxExportRows)] {
			data.Visits = append(data.Visits, app.ExportVisit{
				VisitView: visitView(v), Presence: domain.Presence(v.Presence), ExternalCamera: v.ExternalCamera,
			})
		}
		return nil
	})
	if err != nil {
		return nil, known(err)
	}
	return data, nil
}
