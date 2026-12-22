package jobs

import (
	"testing"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

func TestSettledCompletesTheSettlementJob(t *testing.T) {
	var handler platform.Handler = Settled{}
	if handler.Kind() != "payment-settlement" || handler.Version() != 1 {
		t.Fatalf("handler = %s v%d", handler.Kind(), handler.Version())
	}
	job := platform.Job{Kind: handler.Kind(), Payload: []byte(`{"version":1,"settlement_id":"synthetic","excess":false}`)}
	if err := handler.Handle(t.Context(), job); err != nil {
		t.Fatal(err)
	}
}
