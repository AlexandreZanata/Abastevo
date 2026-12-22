package application

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// refusedHandler ends one operation the organization may not send
// (B-BR-EMP-652). The owner still proves authority and confirms the refusal,
// but never reads, applies or holds the content.
type refusedHandler struct {
	registeredHandler
}

var refused = Outcome{Result: protocol.Rejected, Code: "MALFORMED"}

func (refusedHandler) Apply(context.Context, DBTX, Source, protocol.Operation) (Outcome, error) {
	return refused.Copy(), nil
}

func (handler refusedHandler) LateHolder() LateHolder { return refusedHolder{} }

type refusedHolder struct{ privateValue }

func (refusedHolder) HoldLate(context.Context, DBTX, Source, protocol.Operation, string) (Outcome, error) {
	return refused.Copy(), nil
}

// Refusing returns a copy of the service that ends every barred operation with
// its own final receipt. The rest of the batch keeps its independent outcome.
func (service Service) Refusing(barred func(protocol.Operation) bool) Service {
	service.barred = barred
	return service
}

func (service Service) handler(operation protocol.Operation) (Handler, bool) {
	handler, ok := service.Registry.handlers[operation.Snapshot().Type]
	if !ok {
		return nil, false
	}
	if registered, known := handler.(registeredHandler); known && service.barred != nil && service.barred(operation) {
		return refusedHandler{registered}, true
	}
	return handler, true
}
