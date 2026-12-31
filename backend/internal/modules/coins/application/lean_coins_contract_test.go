package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanStore answers every use case, so a stored answer means that the service asked it exactly once.
type leanStore struct {
	*countingStore
	joined *bool
}

func (s leanStore) LedgerPage(context.Context, Principal, int64, int) ([]LedgerEntry, error) {
	s.hit("ledger")
	return nil, nil
}

func (s leanStore) VisitPage(context.Context, Principal, VisitCursor, int) ([]VisitView, error) {
	s.hit("visits")
	return nil, nil
}

func (s leanStore) SetGuardian(context.Context, Principal, bool, time.Time) (Membership, error) {
	s.hit("guardian")
	return Membership{}, nil
}

func (s leanStore) Release(context.Context, time.Time, int) (ReleaseResult, error) {
	s.hit("release")
	return ReleaseResult{}, nil
}

func (s leanStore) Forget(context.Context, time.Time, int) (int, error) {
	s.hit("forget")
	return 0, nil
}

func (s leanStore) Joined(context.Context, string) (bool, error) {
	if s.joined == nil {
		return false, errors.New("broken")
	}
	return *s.joined, nil
}

func leanService(store leanStore, present, enabled, terms bool) *Service {
	service := &Service{Enabled: enabled, NewID: func() (string, error) { return idD, nil }}
	if present {
		service.Store = store
	}
	if terms {
		service.TermsVersion = "coins-terms-v2"
	}
	return service
}

func TestLeanContractProgramDoor(t *testing.T) {
	type in struct {
		Store, Enabled, Terms, Good bool
		Action, Who, Version        string
	}
	leancontract.Replay(t, "coins/program-door", func(c in) string {
		ctx, store := t.Context(), leanStore{countingStore: &countingStore{}}
		s := leanService(store, c.Store, c.Enabled, c.Terms)
		p := map[string]Principal{"nobody": {}, "session": {AccountID: idA, FamilyID: idB},
			"signed": {AccountID: idA, FamilyID: idB, ContributorID: idC, KeyID: idD}}[c.Who]
		version := map[string]string{"current": "coins-terms-v2", "old": "coins-terms-v1", "malformed": "V 2"}[c.Version]
		id, batch := idA, 10
		if !c.Good {
			id, batch = "not-an-id", 0
		}
		var err error
		switch c.Action {
		case "wallet":
			_, err = s.Wallet(ctx, p)
		case "ledger":
			_, err = s.Ledger(ctx, p, 0, batch)
		case "visits":
			_, err = s.Visits(ctx, p, VisitCursor{}, batch)
		case "join":
			_, err = s.Join(ctx, p, id, version)
		case "leave":
			_, err = s.Leave(ctx, p)
		case "guardian":
			_, err = s.SetGuardian(ctx, p, true)
		case "redeem":
			_, err = s.Redeem(ctx, p, id, domain.OfferWeek)
		case "record":
			_, err = s.RecordValidated(ctx, anyTx{}, id)
		case "postponed":
			_, err = s.RecordPostponed(ctx, anyTx{}, id)
		case "decide":
			_, err = s.Decide(ctx, anyTx{}, Decision{VisitID: id, Action: Approve, Reviewer: "team"})
		case "suspend":
			err = s.SetSuspension(ctx, anyTx{}, SuspensionChange{AccountID: id, Days: 1})
		case "settle":
			_, err = s.Settle(ctx, batch)
		case "release":
			_, err = s.Release(ctx, batch)
		case "forget":
			_, err = s.Forget(ctx, batch)
		default:
			t.Fatal("unknown action", c.Action)
		}
		if (err != nil && len(store.calls) != 0) || len(store.calls) > 1 {
			t.Fatalf("%+v: refused with %v after storage was asked %v", c, err, store.calls)
		}
		for name, known := range map[string]error{"unauthorized": domain.ErrUnauthorized, "invalid": domain.ErrInvalid,
			"unavailable": domain.ErrUnavailable, "off": domain.ErrOff, "outdated": domain.ErrTermsOutdated} {
			if errors.Is(err, known) {
				return name
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		if len(store.calls) == 0 {
			return "nothing"
		}
		return "stored"
	})
}

func TestLeanContractPresenceDoor(t *testing.T) {
	type in struct {
		Store, Enabled, Terms, Ids, Verified bool
		Joined                               *bool
		Accuracy, Distance                   int64
		Measure                              string
	}
	type out struct {
		Band             string
		Failed, Measured bool
	}
	leancontract.Replay(t, "coins/presence-door", func(c in) (answer out) {
		s := leanService(leanStore{countingStore: &countingStore{}, joined: c.Joined}, c.Store, c.Enabled, c.Terms)
		if c.Measure != "absent" {
			s.Distance = func(context.Context, string, float64, float64) (float64, bool, error) {
				answer.Measured = true
				if c.Measure == "fails" {
					// A port that fails with a distance must not be believed.
					return 0, true, errors.New("broken")
				}
				return float64(c.Distance) / 4, c.Measure == "metres", nil
			}
		}
		station := idB
		if !c.Ids {
			station = "not-an-id"
		}
		band, err := s.Presence(t.Context(), idA, station, Position{Fix: domain.Fix{Verified: c.Verified,
			AccuracyM: float64(c.Accuracy) / 4}, Latitude: -15.6, Longitude: -56.1})
		answer.Band, answer.Failed = string(band), err != nil
		return answer
	})
}
