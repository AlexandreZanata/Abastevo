package adapters

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	qorgaudit "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgaudit"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

// AccessLog records sensitive access through the audit runner: the generic
// event and its scoped detail commit together or not at all. The runner's
// catalog must register domain.AccessDefinitions.
type AccessLog struct{ Runner application.Runner }

var _ application.AccessRecorder = AccessLog{}

func (log AccessLog) RecordAccess(ctx context.Context, scope kernel.OrgScope, access domain.SensitiveAccess) error {
	event, err := access.Event(scope)
	if err != nil {
		return domain.ErrInvalid
	}
	if log.Runner == nil {
		return domain.ErrUnavailable
	}
	replayed, err := log.Runner.RecordChange(ctx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
		if err := qorgaudit.New(tx).InsertAccessDetail(ctx, qorgaudit.InsertAccessDetailParams{
			OrgID: scope.OrgID().String(), OperationID: access.RequestID, Category: string(access.Category),
			Stage: string(access.Stage), MembershipID: access.MembershipID, AccessID: access.AccessID,
		}); err != nil {
			return domain.ErrUnavailable
		}
		return nil
	})
	switch {
	case errors.Is(err, domain.ErrReused):
		return domain.ErrReused
	case errors.Is(err, domain.ErrInvalid):
		return domain.ErrInvalid
	case err != nil:
		return domain.ErrUnavailable
	case replayed:
		return domain.ErrReplayed
	}
	return nil
}

var _ application.LivePageRecorder = AccessLog{}

// RecordLiveAccessTx admits only a bounded live read under a single
// principal. Both insert counts are checked before the caller can commit.
func (log AccessLog) RecordLiveAccessTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, page []domain.SensitiveAccess) error {
	store, ok := log.Runner.(*Store)
	if !ok || store == nil {
		return domain.ErrUnavailable
	}
	if len(page) < 1 || len(page) > 100 {
		return domain.ErrInvalid
	}
	if err := database.ValidateOrgTx(ctx, tx, scope); err != nil {
		return domain.ErrDenied
	}
	first := page[0]
	params := qorgaudit.ReserveLivePageParams{OrgID: scope.OrgID().String(), Actor: first.AccountID, DelegationID: first.DelegationID}
	for _, item := range page {
		if item.Category != domain.LocationLive || item.Stage != domain.AccessServed || item.AccountID != first.AccountID || item.MembershipID != first.MembershipID || item.DelegationID != first.DelegationID {
			return domain.ErrInvalid
		}
		event, err := item.Event(scope)
		if err != nil || store.catalog.Validate(event) != nil {
			return domain.ErrInvalid
		}
		params.Requests = append(params.Requests, event.OperationID)
		params.Targets = append(params.Targets, event.TargetID)
		params.Hashes = append(params.Hashes, event.RequestHash)
	}
	q := qorgaudit.New(tx)
	if n, err := q.ReserveLivePage(ctx, params); err != nil || n != int64(len(page)) {
		return domain.ErrUnavailable
	}
	if n, err := q.InsertLivePageDetails(ctx, qorgaudit.InsertLivePageDetailsParams{OrgID: params.OrgID, Requests: params.Requests, Membership: first.MembershipID}); err != nil || n != int64(len(page)) {
		return domain.ErrUnavailable
	}
	return nil
}
