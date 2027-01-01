package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/membership"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/jackc/pgx/v5"
)

const lockedNoticeKind = "idn.invitation.locked"

// InvitationLockedNoticeKind tells the issuer that five wrong secrets ended an
// invitation (BR-IDN-011). It names neither the invitation nor the person.
func InvitationLockedNoticeKind() notice.Kind {
	return notice.Kind{Name: lockedNoticeKind, Templates: []string{lockedNoticeKind}, Mandatory: true}
}

// MemberNotices is the inbox of the members of a company.
type MemberNotices interface {
	RequestTx(context.Context, pgx.Tx, kernel.OrgScope, event.Event, []notice.Request) ([]notice.Registered, error)
	Dispatch(context.Context, kernel.OrgScope, pgx.Tx, event.Event) error
}

// notifyIssuer records the end of the invitation in the trail of the company and
// tells its issuer. No person of the company ended it, so the entry carries the
// account of the issuer. It runs in its own savepoint: the invitation stays
// locked when this fails, or a failing inbox would give the sender more attempts.
func (s *RedemptionStore) notifyIssuer(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, invitation string, locked q.FailedInvitationSecretRow) error {
	return pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		id, err := s.NewID()
		if err != nil {
			return err
		}
		sum := sha256.Sum256([]byte("membership.invitation.locked.v1:" + invitation))
		_, err = s.Audit.RecordChangeTx(ctx, tx, scope, audit.Event{OperationID: id, ActorID: locked.IssuerAccount, Action: lockedNoticeKind, TargetType: "invitation", TargetID: invitation, RequestHash: hex.EncodeToString(sum[:])},
			func(ctx context.Context, tx pgx.Tx) error {
				source := event.Event{ID: id, Name: lockedNoticeKind, TargetType: "invitation", TargetID: invitation, Revision: locked.Revision}
				if _, err := s.Notices.RequestTx(ctx, tx, scope, source, []notice.Request{{
					Key: "invitation_locked:" + invitation, Kind: lockedNoticeKind, Template: lockedNoticeKind, Recipients: []string{locked.IssuerID}}}); err != nil {
					return err
				}
				return s.Notices.Dispatch(ctx, scope, tx, source)
			})
		return err
	})
}
