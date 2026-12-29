package adapters

import (
	"context"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/jackc/pgx/v5"
)

// documentUse counts the reservations of the current term. The journal says
// what each one became, so a retry or a second lookup never adds anything.
func documentUse(ctx context.Context, q *db.Queries, org string, term app.Usage) (app.DocumentUse, error) {
	if !term.Enabled {
		return app.DocumentUse{}, nil
	}
	row, err := q.FiscalDocumentUse(ctx, db.FiscalDocumentUseParams{OrgID: org, TermStart: term.TermStart})
	if err != nil {
		return app.DocumentUse{}, app.ErrUnavailable
	}
	return app.DocumentUse{Enabled: true, Plan: term.Plan, TermStart: term.TermStart, TermEnd: term.TermEnd,
		Limit: client.DocumentLimit(term.Plan), Confirmed: row.Confirmed, Pending: row.Pending}, nil
}

// reserveDocument takes one place of the term that is valid now (B-BR-FIS-244).
// Call it once per new operation, inside the transaction of the reservation.
// The lock of the company serializes both journals, so two reservations never
// see the same free place. The open beta has no term and counts nothing.
func (s Store) reserveDocument(ctx context.Context, tx pgx.Tx, p app.Principal, op string) error {
	if s.Billing == nil {
		return nil
	}
	state, err := s.status(ctx, tx, p)
	if err != nil {
		return app.ErrUnavailable
	}
	q, org := db.New(tx), p.Scope.OrgID().String()
	use, err := documentUse(ctx, q, org, allowance(state))
	if err != nil {
		return err
	}
	if !use.Enabled {
		return app.ErrLegalDenied
	}
	if !client.DocumentFits(use.Plan, use.Confirmed, use.Pending) {
		return app.ErrQuota
	}
	return q.ReserveFiscalDocument(ctx, db.ReserveFiscalDocumentParams{OrgID: org, OperationID: op,
		TermStart: use.TermStart, TermEnd: use.TermEnd, Plan: use.Plan})
}
