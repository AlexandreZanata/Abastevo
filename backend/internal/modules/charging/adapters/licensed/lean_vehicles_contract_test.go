package licensed

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanOperator struct{ answer Response }

func (o leanOperator) RoundTrip(context.Context, Request) (Response, error) { return o.answer, nil }

func TestLeanVehiclesChargeLive(t *testing.T) {
	type in struct {
		Now, Expires      int64
		Fresh             int64
		Credential, Route bool
		Fault             *string
		Status            string
		Read              *int64
	}
	type out struct{ Shown, Refused string }
	leancontract.Replay(t, "vehicles/charge-live", func(c in) out {
		config := validConfig()
		config.GrantExpiresAt = time.Unix(c.Expires, 0)
		config.StatusFreshFor = time.Duration(c.Fresh) * time.Second
		answer := Response{Status: c.Status}
		if c.Read != nil {
			answer.ObservedAt = time.Unix(*c.Read, 0)
		}
		if c.Fault != nil {
			answer.ErrorKind = *c.Fault
		}
		client := &Client{
			cfg: config, now: func() time.Time { return time.Unix(c.Now, 0) },
			lookup: func(string) (string, bool) { return "test", c.Credential },
		}
		if c.Route {
			client.transport = leanOperator{answer}
		}
		status, err := client.Status(context.Background(), "place-1")
		var access *AccessError
		var provider *ProviderError
		switch {
		case errors.As(err, &access):
			return out{Refused: access.Reason}
		case errors.As(err, &provider):
			return out{Refused: provider.Kind}
		case err != nil:
			t.Fatal(err)
		}
		return out{Shown: status.State}
	})
}
