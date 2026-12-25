package application

import (
	"context"
	"sync"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
)

// Shadow measurement of consensus-community-v3
// (docs/backend/community-pricing.md): it computes v3 beside the
// published v2 verdict and keeps counts only.
const (
	shadowTimeout     = 2 * time.Second
	shadowLogInterval = time.Hour
)

// ShadowInput is what one saved recomputation used.
type ShadowInput struct {
	Key       domain.PriceKey
	Anchors   []domain.Observation
	Votes     []domain.Vote
	Published domain.Result
	Now       time.Time
}

// ShadowCounts are evaluations since the process started, not distinct
// prices. They carry no identifier.
type ShadowCounts struct {
	Evaluated            int
	WouldChange          int
	WouldDispute         int
	WouldLowerConfidence int
	Failed               int
}

// Shadow accumulates the counts. It is safe for concurrent jobs.
type Shadow struct {
	Clock func() time.Time
	// Moderation reports a substantiated unresolved case on any of the
	// eligible anchors or their photos.
	Moderation func(ctx context.Context, observationIDs, evidenceIDs []string) (bool, error)
	Log        func(ShadowCounts)
	// Timeout bounds the reader; zero means the default.
	Timeout time.Duration

	mu       sync.Mutex
	counts   ShadowCounts
	logged   ShadowCounts
	loggedAt time.Time
}

// Observe evaluates one saved recomputation. Errors are only counted.
func (s *Shadow) Observe(ctx context.Context, in ShadowInput) {
	result, err := s.evaluate(ctx, in)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.counts.Failed++
	} else {
		s.count(in.Published, result)
	}
	if now := s.Clock(); s.loggedAt.IsZero() || now.Sub(s.loggedAt) >= shadowLogInterval {
		s.write(now)
	}
}

// Flush logs what is not written yet, for worker shutdown.
func (s *Shadow) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.counts != s.logged {
		s.write(s.Clock())
	}
}

func (s *Shadow) write(now time.Time) {
	s.Log(s.counts)
	s.logged, s.loggedAt = s.counts, now
}

func (s *Shadow) evaluate(ctx context.Context, in ShadowInput) (domain.Result, error) {
	moderation := false
	if len(in.Anchors) > 0 {
		observations := make([]string, 0, len(in.Anchors))
		evidence := make([]string, 0, len(in.Anchors))
		for _, a := range in.Anchors {
			observations = append(observations, a.ID)
			if a.EvidenceID != "" {
				evidence = append(evidence, a.EvidenceID)
			}
		}
		timeout := s.Timeout
		if timeout <= 0 {
			timeout = shadowTimeout
		}
		readCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		var err error
		moderation, err = s.Moderation(readCtx, observations, evidence)
		if err != nil {
			return domain.Result{}, err
		}
	}
	return domain.Compute(in.Key, in.Votes, in.Now, domain.Options{Version: domain.ConsensusShadow, ModerationOpen: moderation})
}

func (s *Shadow) count(published, shadow domain.Result) {
	s.counts.Evaluated++
	if shadow.Verdict == published.Verdict && shadow.AmountMilli == published.AmountMilli &&
		shadow.Confidence == published.Confidence {
		return
	}
	s.counts.WouldChange++
	switch {
	case shadow.Verdict == domain.VerdictDisputed && published.Verdict != domain.VerdictDisputed:
		s.counts.WouldDispute++
	case shadow.Verdict == domain.VerdictPrice && published.Verdict == domain.VerdictPrice &&
		confidenceRank(shadow.Confidence) < confidenceRank(published.Confidence):
		s.counts.WouldLowerConfidence++
	}
}

func confidenceRank(confidence string) int {
	switch confidence {
	case domain.ConfHigh:
		return 3
	case domain.ConfMedium:
		return 2
	case domain.ConfLow:
		return 1
	default:
		return 0
	}
}
