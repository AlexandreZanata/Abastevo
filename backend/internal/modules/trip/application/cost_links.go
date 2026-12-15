package application

import (
	"context"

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
