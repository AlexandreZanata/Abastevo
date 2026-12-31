package lists

import (
	"context"
	"errors"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgexport"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// PublishedIndexTx exposes only the requesting membership's live, published
// PDF. Permissions are checked by the format and again before publication.
func PublishedIndexTx(ctx context.Context, tx pgx.Tx, in app.ProduceInput, kind, id string, volume int) (time.Time, string, []byte, error) {
	var empty time.Time
	if database.ValidateOrgTx(ctx, tx, in.Scope) != nil || in.Requester.Validate() != nil || !domain.ValidID(id) || volume < 1 {
		return empty, "", nil, domain.ErrInvalid
	}
	row, err := q.New(tx).ExportForRequester(ctx, q.ExportForRequesterParams{OrgID: in.Scope.OrgID().String(), ID: id, MembershipID: in.Requester.MembershipID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return empty, "", nil, err
	}
	if err != nil || row.Kind != kind || row.State != "READY" || !row.Live || row.MediaType != "application/pdf" || row.RowCount < int64(volume) || !row.AsOf.Valid || row.AsOf.Time.After(in.AsOf) {
		return empty, "", nil, app.ErrRightsLost
	}
	return row.AsOf.Time.UTC(), row.ObjectSha256, []byte(row.Parameters), nil
}
