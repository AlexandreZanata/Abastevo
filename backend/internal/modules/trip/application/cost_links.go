package application

import (
	"context"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"

	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// CostLinks owns explicit trip references under the cost owner's root and
// asset locks. A review outcome stops the caller before any financial effect.
type CostLinks interface {
	syncapp.ReviewProof
	LinkOrHoldTx(context.Context, syncapp.DBTX, syncapp.Source, protocol.Operation, string) (*syncapp.Outcome, error)
	CheckLinkTx(context.Context, syncapp.DBTX, syncapp.Source, protocol.Operation) error
}

// CostSummary is used only after the reviewer is authorized for this cost.
// It grants neither trip content nor the trip identifier.
type CostSummary interface {
	HasTripTx(context.Context, syncapp.DBTX, kernel.OrgScope, string, string) (bool, error)
}
