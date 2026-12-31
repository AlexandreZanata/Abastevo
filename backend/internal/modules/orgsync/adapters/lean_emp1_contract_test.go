package adapters

import (
	"errors"
	"strings"
	"testing"

	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Source.lean.
func TestLeanEmp1FollowUp(t *testing.T) {
	type in struct {
		Results       []string
		Modes         [][2]string
		Consumers     []string
		Writer, Proof bool
		Result        string
	}
	catalog, err := event.NewCatalog(EventDefinitions([]string{"validation.sync", "validation.mail"}))
	if err != nil {
		t.Fatal(err)
	}
	leancontract.Replay(t, "emp1/follow-up", func(c in) string {
		source, op, descriptor, config := followupFixture(t)
		descriptor.TerminalResults = c.Results
		config.EventCatalog = catalog
		if c.Writer {
			config.EventWriter = &followupWriter{}
		}
		modes := map[string]app.FollowupMode{}
		for _, mode := range c.Modes {
			modes[mode[0]] = app.FollowupMode(mode[1])
		}
		config.NoAsyncPlans = map[app.OperationKey]map[string]app.FollowupMode{{Type: descriptor.Type,
			Schema: descriptor.Schema}: modes}
		config.Plans = map[string]map[string][]string{descriptor.Type: {c.Result: c.Consumers}}
		var proof app.ReviewProof
		if c.Proof {
			proof = &refusingReviewProof{}
		}
		plan, bound, err := NewStore(config).plan(source, op, descriptor, c.Result, proof)
		if errors.Is(err, app.ErrUnavailable) {
			return "UNAVAILABLE"
		}
		if err != nil {
			t.Fatal(err)
		}
		if bound.Action != action(c.Result) {
			t.Errorf("%+v: the trail says %s", c, bound.Action)
		}
		if len(plan.Consumers) == 0 {
			return "NOTHING"
		}
		return strings.Join(plan.Consumers, ",")
	})
}
