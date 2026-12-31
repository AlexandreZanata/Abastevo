package application

import (
	"context"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model counts minutes from this instant.
var leanEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func leanMinute(at int64) time.Time { return leanEpoch.Add(time.Duration(at) * time.Minute) }

func TestLeanContractValidateObservation(t *testing.T) {
	type photo struct {
		Found, Ready, Mine, Taken bool
		Expires                   int64
	}
	type in struct {
		Now, Received    int64
		Blocked, Station bool
		Link, Site       string
		Photo            *photo
	}
	type out struct {
		State, Reason string
		Jobs          int64
	}
	const own, other = "6b1f4c1e-0b8c-4a57-9d0e-3f3a53a1f001", "6b1f4c1e-0b8c-4a57-9d0e-3f3a53a1f002"
	decide := func(c in, capture string) out {
		store := newFakeValidateStore()
		evidence, supersedes := "", ""
		if c.Photo != nil {
			evidence = "6b1f4c1e-0b8c-4a57-9d0e-3f3a53a1f003"
		}
		obs := validateObs("station", evidence, "", leanMinute(c.Received))
		obs.PhotoCaptureID = capture
		earlier := func(id, owner string) string {
			target := obs
			target.ID, target.ContributorRef = id, owner
			store.obs[id] = target
			return id
		}
		switch c.Link {
		case "self":
			supersedes = obs.ID
		case "own":
			supersedes = earlier(own, obs.ContributorRef)
		case "foreign":
			supersedes = earlier(other, "tok-c2")
		}
		obs.SupersedesID = supersedes
		store.obs[obs.ID] = obs
		deps := validateDeps(store, leanMinute(c.Now))
		deps.Trust = func(context.Context, string) (bool, error) { return c.Blocked, nil }
		deps.StationExists = func(context.Context, string) (bool, error) { return c.Station, nil }
		deps.StationLocation = func(context.Context, string) (string, bool, error) {
			return c.Site, c.Site != string(SiteUnknown), nil
		}
		deps.Evidence = func(context.Context, string) (EvidenceState, error) {
			st := EvidenceState{Found: c.Photo.Found, Ready: c.Photo.Ready, OwnerRef: "tok-c2"}
			if c.Photo.Mine {
				st.OwnerRef = obs.ContributorRef
			}
			if c.Photo.Expires != 0 {
				st.ExpiresAt = leanMinute(c.Photo.Expires)
			}
			return st, nil
		}
		claim := func(shared bool) error {
			if shared != (capture != "") {
				t.Errorf("%+v: the photo was bound by the other lane", c)
			}
			if c.Photo.Taken {
				return ErrEvidenceInUse
			}
			return nil
		}
		deps.ClaimEvidence = func(context.Context, string, string, string) error { return claim(false) }
		deps.ClaimPhotoEvidence = func(context.Context, domain.Observation) error { return claim(true) }
		state, err := Validate(context.Background(), deps, obs.ID, "job-1")
		if err != nil && err != ErrPending {
			t.Fatal(err)
		}
		answer := out{State: state, Jobs: int64(len(store.jobs))}
		decisions := store.decisions[obs.ID]
		if last := decisions[len(decisions)-1]; len(last.ReasonCodes) == 1 {
			answer.Reason = last.ReasonCodes[0]
		}
		// A retry changes nothing that is decided.
		if again, _ := Validate(context.Background(), deps, obs.ID, "job-2"); again != state || len(store.jobs) != int(answer.Jobs) {
			t.Errorf("%+v: a retry answers %s", c, again)
		}
		if state != domain.StateValidating && len(store.decisions[obs.ID]) != len(decisions) {
			t.Errorf("%+v: a retry added a decision", c)
		}
		return answer
	}
	leancontract.Replay(t, "core/validate-observation", func(c in) out {
		answer := decide(c, "")
		// A photo that one capture shares between products is bound by another call; the decision is the same.
		if shared := decide(c, "capture"); c.Photo != nil && shared != answer {
			t.Errorf("%+v: the shared photo gives %+v", c, shared)
		}
		return answer
	})
}

func TestLeanContractProximity(t *testing.T) {
	type claim struct{ Accuracy, Distance float64 }
	type in struct {
		Site  StationSite
		Claim *claim
	}
	type out struct {
		Band  string
		Risks []string
	}
	leancontract.Replay(t, "core/proximity", func(c in) out {
		input := BandInput{ReceivedAt: leanEpoch, StationSite: c.Site, HasPhoto: true}
		if c.Claim != nil {
			input.Claim = &PositionClaim{AccuracyM: c.Claim.Accuracy, DistanceM: c.Claim.Distance}
		}
		bands := DeriveBands(input, leanEpoch)
		return out{Band: bands.Proximity, Risks: append([]string{}, bands.RiskCodes...)}
	})
}
