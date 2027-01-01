package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/jackc/pgx/v5"
)

const suspensionNoticeKind = "org.lifecycle.suspension_changed"

// SuspensionNoticeKind tells the owners that the platform suspended the
// company or ended the suspension, and the category of the reason (BR-ORG-029).
// The text that the operator wrote stays in the audit.
func SuspensionNoticeKind() notice.Kind {
	categories := []string{}
	for _, reason := range suspensionReasons {
		categories = append(categories, string(reason))
	}
	return notice.Kind{Name: suspensionNoticeKind, Templates: []string{suspensionNoticeKind}, Permission: "org.lifecycle.manage", Mandatory: true,
		Params: map[string]notice.Param{"change": {Type: notice.ParamCode, Codes: []string{"SUSPENDED", "REACTIVATED"}},
			"reason": {Type: notice.ParamCode, Codes: categories}}}
}

// SuspensionAuditDefinitions are the two platform commands in the trail of the
// company; the reason is the category that the operator chose.
func SuspensionAuditDefinitions() []audit.Definition {
	reasons := []string{}
	for _, reason := range suspensionReasons {
		reasons = append(reasons, strings.ToLower(string(reason)))
	}
	return []audit.Definition{
		{Action: "org.organization.suspended", TargetType: "organization", Reasons: reasons, RequireReason: true},
		{Action: "org.organization.reactivated", TargetType: "organization", Reasons: reasons, RequireReason: true},
	}
}

var suspensionReasons = []d.Reason{d.Billing, d.Terms, d.Security, d.Legal, d.OwnerRequest}

// recordAndNotify writes the change in the trail of the company, with the
// administrative session as its author like every platform command, and tells
// the owners in the same transaction.
func (s *SuspensionStore) recordAndNotify(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, sessionID, period string, revision int64, change string, reason d.Reason) error {
	id, err := s.NewID()
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte("organization.suspension.v1:" + period + ":" + change + ":" + string(reason)))
	_, err = s.Audit.RecordChangeTx(ctx, tx, scope, audit.Event{OperationID: id, ActorID: sessionID, Action: "org.organization." + strings.ToLower(change),
		TargetType: "organization", TargetID: scope.OrgID().String(), ReasonCode: strings.ToLower(string(reason)), RequestHash: hex.EncodeToString(sum[:])},
		func(ctx context.Context, tx pgx.Tx) error {
			return s.notifyOwners(ctx, tx, scope, id, period, revision, change, reason)
		})
	return err
}

func (s *SuspensionStore) notifyOwners(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, id, period string, revision int64, change string, reason d.Reason) error {
	org := scope.OrgID().String()
	owners, err := q.New(tx).OrganizationClosureOwners(ctx, org)
	if err != nil {
		return err
	}
	source := event.Event{ID: id, Name: suspensionNoticeKind, TargetType: lifecycleTarget, TargetID: org, Revision: revision}
	for recipients := range slices.Chunk(owners, notice.MaxRecipients) {
		if _, err := s.Notices.RequestTx(ctx, tx, scope, source, []notice.Request{{
			Key: "suspension:" + period + ":" + strings.ToLower(change) + ":" + recipients[0], Kind: suspensionNoticeKind, Template: suspensionNoticeKind,
			Params: map[string]string{"change": change, "reason": string(reason)}, Recipients: recipients,
		}}); err != nil {
			return err
		}
	}
	if err := s.Notices.Dispatch(ctx, scope, tx, source); err != nil {
		return err
	}
	// This check waits for the commit and reads the recipients, and the caller
	// closes the scope of the company before that.
	_, err = tx.Exec(ctx, `SET CONSTRAINTS org_notification_requests_complete IMMEDIATE`)
	return err
}
