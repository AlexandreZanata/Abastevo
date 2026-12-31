package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/Emp0Values.lean.
func TestLeanEmp0ClockSkew(t *testing.T) {
	type in struct{ Device, DeviceNanos, Server, ServerNanos, Limit int64 }
	type out struct {
		Refused        bool
		Seconds, Nanos int64
		Flagged        bool
	}
	leancontract.Replay(t, "emp0/clock-skew", func(c in) out {
		device, server := time.Unix(c.Device, c.DeviceNanos), time.Unix(c.Server, c.ServerNanos)
		got, err := AssessClockSkew(device, server, &c.Limit)
		if err != nil {
			if !errors.Is(err, ErrInvalid) {
				t.Fatal(err)
			}
			return out{Refused: true}
		}
		if c.Limit == 300 {
			if usual, err := AssessClockSkew(device, server, nil); err != nil || usual != got {
				t.Errorf("%+v: without a limit of the company the answer is %+v: %v", c, usual, err)
			}
		}
		return out{Seconds: got.Seconds, Nanos: int64(got.Nanos), Flagged: got.Flag == "CLOCK_SKEW"}
	})
}

func TestLeanEmp0Period(t *testing.T) {
	type in struct{ At, Start, End int64 }
	leancontract.Replay(t, "emp0/period", func(c in) string {
		inside, err := InPeriod(time.Unix(c.At, 0), time.Unix(c.Start, 0), time.Unix(c.End, 0))
		switch {
		case err != nil:
			return "refused"
		case inside:
			return "in"
		}
		return "out"
	})
}
