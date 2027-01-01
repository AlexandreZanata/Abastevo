package application

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/metrics"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
)

// Allocation declares the amount once at revision zero. Later commands
// append one linked receipt line, with the same total and an exact revision.
type Allocation struct {
	private
	OperationID, DocumentID           string
	ExpectedRevision, Total, Centavos int64
	Target                            TargetRef
}

func ConferPolicy() access.Policy {
	return access.Policy{Permission: "doc.document.confer", Capability: "organizations", Effect: access.OperationalWrite}
}

func AllocatePolicy() access.Policy {
	return access.Policy{Permission: "doc.document.allocate", Capability: "organizations", Effect: access.OperationalWrite}
}

func (c Allocation) Validate(scope kernel.OrgScope) error {
	if scope.Validate() != nil || !validID(c.OperationID) || !validID(c.DocumentID) || c.Total < 0 || c.Total > metrics.MaxTotalCentavos || c.ExpectedRevision < 0 {
		return ErrInvalid
	}
	if c.ExpectedRevision == 0 {
		if c.Centavos != 0 || c.Target.ID != "" || c.Target.Kind != "" {
			return ErrInvalid
		}
		return nil
	}
	if c.Centavos < 1 || c.Centavos > metrics.MaxTotalCentavos || (c.Target.Kind != domain.Expense && c.Target.Kind != domain.Fueling) || c.Target.Validate(scope) != nil {
		return ErrInvalid
	}
	return nil
}

func (c Allocation) Digest(scope kernel.OrgScope, actor Actor) string {
	raw, _ := json.Marshal([]any{"document.balance.recorded.v1", scope.OrgID().String(), actor.AccountID, actor.MembershipID, c.OperationID, c.DocumentID, c.ExpectedRevision, c.Total, c.Centavos, string(c.Target.Kind), c.Target.ID})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type Balance struct {
	private
	State                                 string
	Revision, Total, Allocated, Remaining int64
	Replayed                              bool
}

func BalancePolicy() access.Policy {
	return access.Policy{Permission: "doc.document.confer", Capability: "organizations", Effect: access.Read}
}
