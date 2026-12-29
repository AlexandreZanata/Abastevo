package adapters

import (
	"context"
	"slices"
	"strconv"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

// JournalCommand is one audited operator decision about an existing attempt
// (B-BR-FIS-120 and 122). Revision is the one the operator saw.
type JournalCommand struct {
	CommandID, OperationID, Reason string
	Revision                       int
}

// Additional actions for the Authorize ports. They differ from the actions
// of the automatic steps, so an older policy denies them.
const (
	actionAbandon = "ABANDON"
	actionReopen  = "REOPEN"
	actionInspect = "INSPECT"
)

var (
	abandonReasons = []string{"source_changed", "approval_expired", "operator_request"}
	reopenReasons  = []string{"authority_recovered", "evidence_reviewed"}
)

func commandDefinitions(target string) []audit.Definition {
	return []audit.Definition{
		{Action: target + ".abandoned", TargetType: target, Reasons: abandonReasons, RequireReason: true},
		{Action: target + ".reopened", TargetType: target, Reasons: reopenReasons, RequireReason: true},
	}
}

func (c JournalCommand) valid(reasons []string) bool {
	return audit.ValidID(c.CommandID) && audit.ValidID(c.OperationID) && c.CommandID != c.OperationID && c.Revision > 0 && slices.Contains(reasons, c.Reason)
}

// event binds the member too: the same account under another membership is
// another command.
func (c JournalCommand) event(p app.Principal, target, verb string) audit.Event {
	hash := dpsHash([]byte(target + "." + verb + ".v1:" + p.Scope.OrgID().String() + ":" + p.Member + ":" + p.Actor.AccountID + ":" +
		c.OperationID + ":" + c.Reason + ":" + strconv.Itoa(c.Revision)))
	return audit.Event{OperationID: c.CommandID, ActorID: p.Actor.AccountID, Action: target + "." + verb,
		TargetType: target, TargetID: c.OperationID, ReasonCode: c.Reason, RequestHash: hash}
}

// primaryOnly refuses a recovery login and a restored copy before any work.
func primaryOnly(ctx context.Context, tx pgx.Tx, family string) error {
	permitted, err := db.New(tx).FiscalPrimaryPermit(ctx, family)
	if err != nil {
		return app.ErrUnavailable
	}
	if !permitted {
		return app.ErrLegalDenied
	}
	return nil
}
