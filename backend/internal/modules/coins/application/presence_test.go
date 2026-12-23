package application

import (
	"context"
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

type joinedStore struct {
	Store
	joined bool
	err    error
	calls  int
}

func (s *joinedStore) Joined(context.Context, string) (bool, error) {
	s.calls++
	return s.joined, s.err
}

// B-BR-COIN-03, -19: no band without the program or the account's choice, and
// a failure is never NEAR.
func TestPresence(t *testing.T) {
	broken := errors.New("broken")
	here := Position{Fix: domain.Fix{Verified: true, AccuracyM: 10}, Latitude: -15.6, Longitude: -56.1}
	for name, c := range map[string]struct {
		off       bool
		store     joinedStore
		at        Position
		station   string
		meters    float64
		pinned    bool
		err       error
		noPort    bool
		want      domain.Presence
		wantErr   error
		measured  bool
		storeRead int
	}{
		"near":                      {store: joinedStore{joined: true}, at: here, station: idB, meters: 20, pinned: true, want: domain.Near, measured: true, storeRead: 1},
		"far":                       {store: joinedStore{joined: true}, at: here, station: idB, meters: 161, pinned: true, want: domain.Far, measured: true, storeRead: 1},
		"no pin":                    {store: joinedStore{joined: true}, at: here, station: idB, want: domain.NoPin, measured: true, storeRead: 1},
		"not verified":              {store: joinedStore{joined: true}, station: idB, meters: 1, pinned: true, want: domain.Unknown, storeRead: 1},
		"program off":               {off: true, store: joinedStore{joined: true}, at: here, station: idB, meters: 1, pinned: true},
		"not joined":                {at: here, station: idB, meters: 1, pinned: true, storeRead: 1},
		"membership cannot be read": {store: joinedStore{joined: true, err: broken}, at: here, station: idB, meters: 1, pinned: true, wantErr: domain.ErrUnavailable, storeRead: 1},
		"distance cannot be read":   {store: joinedStore{joined: true}, at: here, station: idB, meters: 1, pinned: true, err: broken, want: domain.Unknown, wantErr: domain.ErrUnavailable, measured: true, storeRead: 1},
		"no distance port":          {store: joinedStore{joined: true}, at: here, station: idB, noPort: true, want: domain.Unknown, wantErr: domain.ErrUnavailable, storeRead: 1},
		"bad station":               {store: joinedStore{joined: true}, at: here, station: "x", wantErr: domain.ErrInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			store, measured := c.store, false
			service := &Service{Store: &store, Enabled: !c.off, TermsVersion: domain.CurrentTermsVersion}
			if !c.noPort {
				service.Distance = func(context.Context, string, float64, float64) (float64, bool, error) {
					measured = true
					return c.meters, c.pinned, c.err
				}
			}
			got, err := service.Presence(context.Background(), idA, c.station, c.at)
			if got != c.want || !errors.Is(err, c.wantErr) || measured != c.measured || store.calls != c.storeRead {
				t.Fatalf("band %q, error %v, measured %v, reads %d", got, err, measured, store.calls)
			}
		})
	}
	var none *Service
	if got, err := none.Presence(context.Background(), idA, idB, here); got != "" || err != nil {
		t.Fatal(got, err)
	}
}
