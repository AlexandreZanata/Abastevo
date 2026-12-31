package domain_test

import (
	"errors"
	"testing"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-EMP-325 and 328: what may be attached, and that it never is the main asset of a trip.
func TestLeanContractEmp3AttachmentKinds(t *testing.T) {
	type in struct{ Implement, Powered fleet.Kind }
	type out struct {
		Fits bool
		Main string
	}
	names := map[error]string{nil: "", fleet.ErrImplementMainAsset: "IMPLEMENT_MAIN_ASSET", fleet.ErrInvalid: "INVALID"}
	leancontract.Replay(t, "emp3/attachment-kinds", func(c in) out {
		main, ok := names[fleet.MainAssetAllowed(c.Implement)]
		if !ok {
			t.Fatalf("%+v: a refusal that the model does not know", c)
		}
		return out{Fits: fleet.ValidAttachmentKinds(c.Implement, c.Powered) == nil, Main: main}
	})
}

// B-BR-EMP-325: an attachment starts now or later and has a duration.
func TestLeanContractEmp3AttachmentStart(t *testing.T) {
	type in struct {
		Period leanPeriod
		Now    int64
	}
	leancontract.Replay(t, "emp3/attachment-start", func(c in) bool {
		return fleet.ValidNewAttachment(c.Period.assignment(), leanAt(c.Now)) == nil
	})
}

// B-BR-EMP-326: a detach ends the period, never before it began.
func TestLeanContractEmp3AttachmentDetach(t *testing.T) {
	type in struct {
		Period leanPeriod
		Stated *int64
		Now    int64
	}
	type out struct {
		Answer string
		Period *leanPeriod
	}
	leancontract.Replay(t, "emp3/attachment-detach", func(c in) out {
		got, err := fleet.DetachAt(c.Period.assignment(), leanEnd(c.Stated), leanAt(c.Now))
		switch {
		case errors.Is(err, fleet.ErrAttachmentEnded):
			return out{Answer: "ENDED"}
		case errors.Is(err, fleet.ErrInvalid):
			return out{Answer: "INVALID"}
		case err != nil:
			t.Fatalf("%+v: %v", c, err)
		}
		to := int64(got.To.Sub(leanAt(0)).Minutes())
		return out{Period: &leanPeriod{From: int64(got.From.Sub(leanAt(0)).Minutes()), To: &to}}
	})
}
