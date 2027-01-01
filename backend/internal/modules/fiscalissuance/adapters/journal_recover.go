package adapters

import (
	"context"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func journalPolicy(lookupOnly bool) access.Policy {
	if lookupOnly {
		return app.LookupPolicy()
	}
	return app.Policy(true)
}

// lookupExchange cannot submit, whatever its caller asks.
type lookupExchange struct{ exchange DPSExchange }

func (l lookupExchange) ExchangeDPS(ctx context.Context, signed []byte, lookup bool) (dispatch.State, []byte) {
	if !lookup {
		return dispatch.Uncertain, nil
	}
	return l.exchange.ExchangeDPS(ctx, signed, true)
}

// Recover takes the next lookup step of a declaration that was already sent
// (B-BR-FIS-243). It works while the company is suspended, archived or without
// a paid term. It never signs, submits, reopens or reserves.
func (w DPSWorker) Recover(ctx context.Context, p app.Principal, op string) (DPSProgress, error) {
	w.lookupOnly, w.Signer, w.ApproveSignature = true, nil, nil
	if w.Transport != nil {
		w.Transport = lookupExchange{w.Transport}
	}
	return w.Advance(ctx, p, op)
}

// Recover is the NF-e form of the same path.
func (w NFeWorker) Recover(ctx context.Context, p app.Principal, op string) (NFeProgress, error) {
	w.lookupOnly, w.Sign, w.Submit = true, nil, nil
	return w.Advance(ctx, p, op)
}

// DueAttempt names one open attempt and the person who reserved it. It holds
// no document, number or amount (B-BR-FIS-241).
type DueAttempt struct {
	Principal   app.Principal
	OperationID string
	Stage       dispatch.State
	// Ready is false while the next step still has to wait.
	Ready bool
}

type dueRow struct {
	op, member, actor, stage string
	checks                   int32
	recorded, now            pgtype.Timestamptz
}

// dueAttempts leaves an impossible row ready: its own step then fails and is
// counted, without hiding the other attempts.
func dueAttempts(scope kernel.OrgScope, rows []dueRow) []DueAttempt {
	out := make([]DueAttempt, 0, len(rows))
	for _, r := range rows {
		action, err := dispatch.Next(dispatch.State(r.stage), int(r.checks), r.recorded.Time, r.now.Time)
		out = append(out, DueAttempt{OperationID: r.op, Stage: dispatch.State(r.stage), Ready: err != nil || action != dispatch.Wait,
			Principal: app.Principal{Scope: scope, Member: r.member, Actor: org.CompanyActor{AccountID: r.actor}}})
	}
	return out
}

// due needs the primary permit, or a restored copy would read as empty. The
// row policies limit the list to the selected company.
func (s Store) due(ctx context.Context, scope kernel.OrgScope, family, after string, limit int, list func(*db.Queries) ([]dueRow, error)) (out []DueAttempt, err error) {
	if s.Pool == nil || scope.Validate() != nil || after != "" && !audit.ValidID(after) || limit < 1 || limit > openLimit {
		return nil, app.ErrInvalid
	}
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := primaryOnly(ctx, tx, family); err != nil {
			return err
		}
		rows, err := list(db.New(tx))
		if err != nil {
			return app.ErrUnavailable
		}
		out = dueAttempts(scope, rows)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Due lists open NF-e attempts after a cursor, in identity order.
func (w NFeWorker) Due(ctx context.Context, scope kernel.OrgScope, after string, limit int) ([]DueAttempt, error) {
	return w.Store.due(ctx, scope, "NFE", after, limit, func(q *db.Queries) ([]dueRow, error) {
		rows, err := q.FiscalDueNFe(ctx, db.FiscalDueNFeParams{OrgID: scope.OrgID().String(), AfterID: after, RowLimit: int32(limit)})
		out := make([]dueRow, 0, len(rows))
		for _, r := range rows {
			out = append(out, dueRow{r.OperationID, r.MemberID, r.ActorID, r.Stage, r.Checks, r.RecordedAt, r.DbNow})
		}
		return out, err
	})
}

// Due is the DPS form of the same list.
func (w DPSWorker) Due(ctx context.Context, scope kernel.OrgScope, after string, limit int) ([]DueAttempt, error) {
	return w.Store.due(ctx, scope, "DPS", after, limit, func(q *db.Queries) ([]dueRow, error) {
		rows, err := q.FiscalDueDPS(ctx, db.FiscalDueDPSParams{OrgID: scope.OrgID().String(), AfterID: after, RowLimit: int32(limit)})
		out := make([]dueRow, 0, len(rows))
		for _, r := range rows {
			out = append(out, dueRow{r.OperationID, r.MemberID, r.ActorID, r.Stage, r.Checks, r.RecordedAt, r.DbNow})
		}
		return out, err
	})
}
