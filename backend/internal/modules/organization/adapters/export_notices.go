package adapters

import (
	"context"
	"slices"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	exports "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/jackc/pgx/v5"
)

const completeExportNoticeKind = "rpt.full_export.requested"

// CompleteExportNoticeKind tells the owners that somebody asked for a file with
// every record of the company. It carries no name and cannot be muted.
func CompleteExportNoticeKind() notice.Kind {
	return notice.Kind{Name: completeExportNoticeKind, Templates: []string{completeExportNoticeKind}, Permission: "org.lifecycle.manage", Mandatory: true}
}

// ExportNotices sends that notice inside the transaction of the request.
type ExportNotices struct{ Inbox closureNotices }

var _ exportpg.OwnerNotices = ExportNotices{}

func (n ExportNotices) CompleteExportTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, operationID, exportID string) error {
	if meterMissing(n.Inbox) {
		return exports.ErrUnavailable
	}
	owners, err := q.New(tx).OrganizationClosureOwners(ctx, scope.OrgID().String())
	if err != nil {
		return err
	}
	source := event.Event{ID: operationID, Name: exportpg.RequestedAction, TargetType: exportpg.TargetType, TargetID: exportID, Revision: 1}
	for recipients := range slices.Chunk(owners, notice.MaxRecipients) {
		if _, err := n.Inbox.RequestTx(ctx, tx, scope, source, []notice.Request{{
			Key: "full_export:" + operationID + ":" + recipients[0], Kind: completeExportNoticeKind, Template: completeExportNoticeKind,
			Recipients: recipients,
		}}); err != nil {
			return err
		}
	}
	return n.Inbox.Dispatch(ctx, scope, tx, source)
}
