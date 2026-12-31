package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/AccessExpiry.lean: times are seconds.

func TestLeanAccessSupportDecision(t *testing.T) {
	type in struct {
		State               string
		Held, Expires, Sent int64
		Decision            string
		HasBatch            bool
		Now                 int64
	}
	type out struct {
		State             string
		Revision, Expires int64
		Refusal           string
	}
	leancontract.Replay(t, "access/support-decision", func(c in) out {
		held := Consent{State: State(c.State), Revision: c.Held, ExpiresAt: time.Unix(c.Expires, 0)}
		next, err := held.Decide(Decision(c.Decision), c.Sent, time.Unix(c.Now, 0), c.HasBatch)
		switch {
		case errors.Is(err, ErrConflict):
			return out{Refusal: "conflict"}
		case errors.Is(err, ErrInvalid):
			return out{Refusal: "invalid"}
		case err != nil:
			t.Fatal(err)
		}
		return out{State: string(next.State), Revision: next.Revision, Expires: next.ExpiresAt.Unix()}
	})
}

func TestLeanAccessSupportRead(t *testing.T) {
	type in struct {
		State             string
		Revision, Expires int64
		SameRequest, Live bool
		Now               int64
	}
	leancontract.Replay(t, "access/support-read", func(c in) bool {
		return Consent{State: State(c.State), Revision: c.Revision, ExpiresAt: time.Unix(c.Expires, 0)}.
			Permits(time.Unix(c.Now, 0), c.SameRequest, c.Live)
	})
}
