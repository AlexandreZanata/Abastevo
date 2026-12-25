package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	coinsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	communityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
)

type fakeRecorder struct {
	on    bool
	err   error
	calls []string
}

func (f *fakeRecorder) On() bool { return f.on }

func (f *fakeRecorder) RecordValidated(_ context.Context, _ pgx.Tx, id string) (bool, error) {
	f.calls = append(f.calls, id)
	return f.err == nil, f.err
}

func (f *fakeRecorder) RecordPostponed(context.Context, pgx.Tx, string) (bool, error) {
	return false, errors.New("a price validation postponed its own visit")
}

// A coins failure postpones the visit and never refuses the price; only a
// transaction that cannot even hold the job fails.
func TestCoinsVisitNeverBlocksAPrice(t *testing.T) {
	const observation = "11111111-1111-4111-8111-111111111111"
	broken := errors.New("queue is broken")
	for name, c := range map[string]struct {
		off, rejected    bool
		record, queue    error
		recorded, queued int
		want             error
		logged           bool
	}{
		"recorded":            {recorded: 1},
		"program off":         {off: true},
		"rejected price":      {rejected: true},
		"coins fail":          {record: coinsdomain.ErrUnavailable, recorded: 1, queued: 1, logged: true},
		"nothing can be kept": {record: coinsdomain.ErrUnavailable, queue: broken, recorded: 1, queued: 1, want: broken},
	} {
		t.Run(name, func(t *testing.T) {
			service := &fakeRecorder{on: !c.off, err: c.record}
			logger, out := testLogger(t)
			queued := 0
			hook := coinsVisits(service, func(_ context.Context, _ pgx.Tx, kind string, payload []byte, dedupe string) error {
				queued++
				if kind != "coins-visit" || string(payload) != `{"version":1,"observation_id":"`+observation+`"}` || dedupe != "coins-visit:"+observation {
					t.Errorf("queued %s %s %s", kind, payload, dedupe)
				}
				return c.queue
			}, logger)
			err := hook(context.Background(), nil, communityapp.DecisionNotice{ObservationID: observation, ContributorRef: "tok-secret", StationID: "station-secret", Validated: !c.rejected})
			if !errors.Is(err, c.want) || len(service.calls) != c.recorded || queued != c.queued {
				t.Fatalf("error %v, recorded %d, queued %d", err, len(service.calls), queued)
			}
			if (out.Len() > 0) != c.logged || strings.Contains(out.String(), "secret") || strings.Contains(out.String(), observation) {
				t.Fatalf("log: %s", out)
			}
		})
	}
}

func TestDecisionHooksRunInOrder(t *testing.T) {
	broken := errors.New("broken")
	var calls []string
	hook := func(name string, err error) communityapp.DecisionNotifier {
		return func(context.Context, pgx.Tx, communityapp.DecisionNotice) error {
			calls = append(calls, name)
			return err
		}
	}
	err := decided(hook("coins", nil), hook("notice", broken), hook("never", nil))(context.Background(), nil, communityapp.DecisionNotice{})
	if !errors.Is(err, broken) || !slices.Equal(calls, []string{"coins", "notice"}) {
		t.Fatalf("%v %v", err, calls)
	}
}
