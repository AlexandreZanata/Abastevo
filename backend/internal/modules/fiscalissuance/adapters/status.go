package adapters

import (
	"context"
	"errors"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

// signedWrites names the signed action behind each recorded change. A change
// that only the panel can make stays out and answers as used elsewhere.
var signedWrites = map[string]string{
	entryAction:    "entries/post",
	draftAction:    "drafts/create",
	cashAction:     "cash/record",
	scheduleAction: "cash/schedule",
}

// OperationStatus confirms a write without sending it again. It exists only
// for a signed request, whose grant decides what may be told.
func (s Store) OperationStatus(ctx context.Context, p app.Principal, id string) (app.OperationStatus, error) {
	if s.admitted == nil {
		return app.OperationStatus{}, app.ErrUnavailable
	}
	if !audit.ValidID(id) {
		return app.OperationStatus{}, app.ErrInvalid
	}
	out := app.OperationStatus{ID: id, State: app.OperationAbsent}
	err := s.located(ctx, p, app.Policy(false), func(tx pgx.Tx, dir site.Directory) error {
		row, err := db.New(tx).FiscalOperationStatus(ctx, db.FiscalOperationStatusParams{
			OrgID: p.Scope.OrgID().String(), OperationID: id, ClientID: s.admitted.clientID,
		})
		if err != nil {
			return err
		}
		out.CheckedAt = row.CheckedAt.Time.UTC()
		if row.Action == "" {
			return nil
		}
		action, signed := signedWrites[row.Action]
		if row.Commercial || !signed || !client.Covers(s.admitted.scopes, action) || dir.Record(row.EstablishmentID, "") != nil {
			out.State = app.OperationElsewhere
			return nil
		}
		if row.Action == entryAction {
			// A posting may include a second establishment or be reserved
			// for the finance panel. Its first establishment is not enough.
			err := s.authorizeReceipt(ctx, tx, p, dir, id, row.Action, nil)
			if errors.Is(err, app.ErrMissing) {
				out.State = app.OperationElsewhere
				return nil
			}
			if err != nil {
				return err
			}
		}
		at := row.RecordedAt.Time.UTC()
		out.State, out.Action, out.RecordedAt, out.SameClient = app.OperationRecorded, action, &at, &row.SameClient
		return nil
	})
	if err != nil {
		return app.OperationStatus{}, err
	}
	return out, nil
}
