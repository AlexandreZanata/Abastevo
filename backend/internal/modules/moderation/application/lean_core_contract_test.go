package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractModerationAct(t *testing.T) {
	type in struct {
		Operator               bool
		Reason                 int
		Action, Target, Status string
	}
	type out struct{ Status, Job, Refused string }
	refusals := map[error]string{
		domain.ErrUnauthorized: "unauthorized", domain.ErrUnknownAction: "unknown-action",
		domain.ErrBadReason: "bad-reason", domain.ErrActionForbidden: "forbidden",
		domain.ErrTerminalCase: "closed", domain.ErrBadTransition: "transition",
	}
	leancontract.Replay(t, "core/moderation-act", func(c in) out {
		// The case is stored as it is: NewCase would refuse the identifiers of some targets.
		stored := domain.Case{ID: "case", TargetType: c.Target, TargetID: "target", Status: c.Status}
		store := newFakeActStore(stored)
		ports := actPorts(store)
		ports.ApplyQualityReport = func(context.Context, pgx.Tx, string, string, string, string, time.Time) error { return nil }
		ports.InvalidateForumTarget = func(context.Context, pgx.Tx, string, string, string, string, time.Time) error { return nil }
		ports.RemoveDriverPhoto = func(context.Context, pgx.Tx, string) error { return nil }
		ports.SettleComment = func(context.Context, pgx.Tx, string, bool) error { return nil }
		ports.SettleChargingObservation = func(context.Context, pgx.Tx, string, string) error { return nil }
		caller := Caller{}
		if c.Operator {
			caller.OperatorID = "operator"
		}
		got, err := Act(context.Background(), ports, caller, ActDTO{
			CaseID: "case", Action: c.Action, Reason: strings.Repeat("r", c.Reason),
		})
		if err != nil {
			if len(store.actions) != 0 || len(store.jobs) != 0 || store.cases["case"] != stored {
				t.Errorf("%+v: a refused decision left something behind", c)
			}
			for refusal, code := range refusals {
				if errors.Is(err, refusal) {
					return out{Refused: code}
				}
			}
			t.Fatal(err)
		}
		if len(store.actions) != 1 || store.actions[0].ActorID != "operator" || store.actions[0].Reason == "" {
			t.Errorf("%+v: the audit row is %+v", c, store.actions)
		}
		if queued := strings.Join(store.jobs, ","); queued != got.JobKind {
			t.Errorf("%+v: queued %q, said %q", c, queued, got.JobKind)
		}
		return out{Status: got.ToStatus, Job: got.JobKind}
	})
}
