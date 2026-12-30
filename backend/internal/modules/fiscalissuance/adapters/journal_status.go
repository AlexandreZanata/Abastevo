package adapters

import (
	"context"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/jackc/pgx/v5"
)

// JournalStatus reads the redacted copy of the journals. The serving login has
// no access to the journals themselves (B-BR-FIS-246).
func (s Store) JournalStatus(ctx context.Context, p app.Principal) (app.JournalStatus, error) {
	var out app.JournalStatus
	if s.admitted != nil {
		return out, app.ErrUnavailable
	}
	err := s.journal(ctx, p, app.Policy(false), func(tx pgx.Tx, dir site.Directory) error {
		if err := dir.Whole(); err != nil {
			return err
		}
		state, err := s.status(ctx, tx, p)
		if err != nil {
			return err
		}
		q, org := db.New(tx), p.Scope.OrgID().String()
		rows, err := q.FiscalJournalStatus(ctx, org)
		if err != nil {
			return app.ErrUnavailable
		}
		for _, row := range rows {
			if !countState(&out, row) {
				return app.ErrUnavailable
			}
		}
		out.Term, err = documentUse(ctx, q, org, allowance(state))
		return err
	})
	if err != nil {
		return app.JournalStatus{}, err
	}
	return out, nil
}

// countState refuses a kind or state that this release does not know, because
// a partial count would look complete.
func countState(out *app.JournalStatus, row db.FiscalJournalStatusRow) bool {
	counts := map[string]*app.JournalCounts{"GOODS": &out.Goods, "SERVICE": &out.Service}[row.Kind]
	if counts == nil || row.Attempts < 1 || !row.Oldest.Valid {
		return false
	}
	open := true
	switch row.State {
	case "PREPARING":
		counts.Preparing = row.Attempts
	case "SENT":
		counts.Sent = row.Attempts
	case "REVIEW":
		counts.Review = row.Attempts
	case "MATCHED":
		counts.Matched, open = row.Attempts, false
	case "REJECTED":
		counts.Rejected, open = row.Attempts, false
	case "ABANDONED":
		counts.Abandoned, open = row.Attempts, false
	default:
		return false
	}
	if at := row.Oldest.Time.UTC(); open && (counts.WaitingSince == nil || at.Before(*counts.WaitingSince)) {
		counts.WaitingSince = &at
	}
	return true
}
