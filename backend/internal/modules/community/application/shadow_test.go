package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
)

// shadowFixture seeds two independent supporters of one price, so v2
// publishes it as MEDIUM.
func shadowFixture() (*fakeRecompute, time.Time) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	f := newFakeRecompute()
	a := recomputeObs("aaaaaaaa-0000-0000-0000-000000000001", "ref-1", now.Add(-time.Hour))
	b := recomputeObs("aaaaaaaa-0000-0000-0000-000000000002", "ref-2", now.Add(-time.Hour))
	a.EvidenceID = "bbbbbbbb-0000-0000-0000-000000000001"
	f.obs[a.ID] = a
	f.anchors = []domain.Observation{a, b}
	f.photos[a.EvidenceID] = PhotoInfo{Found: true, Validated: true, MediaKey: "f0f0f0f0f0f0f0f0"}
	return f, now
}

func TestShadowCountsAndNeverChangesThePublishedVerdict(t *testing.T) {
	f, now := shadowFixture()
	plain, err := Recompute(context.Background(), recomputePorts(f, now), "aaaaaaaa-0000-0000-0000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	var observations, evidence []string
	var logged []ShadowCounts
	shadow := &Shadow{
		Clock: func() time.Time { return now },
		Moderation: func(_ context.Context, o, e []string) (bool, error) {
			observations, evidence = o, e
			return true, nil
		},
		Log: func(c ShadowCounts) { logged = append(logged, c) },
	}
	ports := recomputePorts(f, now)
	ports.Shadow = shadow.Observe
	got, err := Recompute(context.Background(), ports, "aaaaaaaa-0000-0000-0000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	if got.Verdict != plain.Verdict || got.AmountMilli != plain.AmountMilli || got.Confidence != plain.Confidence {
		t.Fatalf("published = %+v, want %+v", got, plain)
	}
	for _, saved := range f.saved {
		if saved.result.AlgorithmVersion != domain.ConsensusCommunity || saved.result.Verdict != domain.VerdictPrice ||
			saved.result.Confidence != domain.ConfMedium {
			t.Fatalf("saved = %+v, want only the v2 verdict", saved.result)
		}
	}
	if len(f.saved) != 2 {
		t.Fatalf("saves = %d, want one per recomputation", len(f.saved))
	}
	if len(observations) != 2 || len(evidence) != 1 {
		t.Fatalf("reader targets = %v %v", observations, evidence)
	}
	if len(logged) != 1 || logged[0] != (ShadowCounts{Evaluated: 1, WouldChange: 1, WouldDispute: 1}) {
		t.Fatalf("logged = %+v", logged)
	}
}

// Two photo keys one bit apart are two photographs for v2 and one for v3.
func TestShadowCountsNearDuplicatePhotosAsLowerConfidence(t *testing.T) {
	f, now := shadowFixture()
	third := recomputeObs("aaaaaaaa-0000-0000-0000-000000000003", "ref-3", now.Add(-time.Hour))
	f.anchors = append(f.anchors, third)
	second := &f.anchors[1]
	second.EvidenceID = "bbbbbbbb-0000-0000-0000-000000000002"
	f.photos[second.EvidenceID] = PhotoInfo{Found: true, Validated: true, MediaKey: "f0f0f0f0f0f0f0f1"}
	f.tiers["ref-1"], f.tiers["ref-2"] = "ESTABLISHED", "ESTABLISHED"
	var logged []ShadowCounts
	shadow := &Shadow{
		Clock:      func() time.Time { return now },
		Moderation: func(context.Context, []string, []string) (bool, error) { return false, nil },
		Log:        func(c ShadowCounts) { logged = append(logged, c) },
	}
	ports := recomputePorts(f, now)
	ports.Shadow = shadow.Observe
	if _, err := RecomputeKey(context.Background(), ports, priceKeyOf(f.obs["aaaaaaaa-0000-0000-0000-000000000001"])); err != nil {
		t.Fatal(err)
	}
	if len(f.saved) != 1 || f.saved[0].result.Confidence != domain.ConfHigh {
		t.Fatalf("saved = %+v, want the v2 verdict as HIGH", f.saved)
	}
	if len(logged) != 1 || logged[0] != (ShadowCounts{Evaluated: 1, WouldChange: 1, WouldLowerConfidence: 1}) {
		t.Fatalf("logged = %+v", logged)
	}
}

func TestShadowFailureNeverFailsTheRecomputation(t *testing.T) {
	f, now := shadowFixture()
	var logged []ShadowCounts
	shadow := &Shadow{
		Clock:      func() time.Time { return now },
		Moderation: func(context.Context, []string, []string) (bool, error) { return false, errors.New("boom") },
		Log:        func(c ShadowCounts) { logged = append(logged, c) },
	}
	ports := recomputePorts(f, now)
	ports.Shadow = shadow.Observe
	if _, err := RecomputeKey(context.Background(), ports, priceKeyOf(f.obs["aaaaaaaa-0000-0000-0000-000000000001"])); err != nil {
		t.Fatalf("recompute = %v", err)
	}
	if len(logged) != 1 || logged[0] != (ShadowCounts{Failed: 1}) {
		t.Fatalf("logged = %+v", logged)
	}
}

func TestShadowSlowReaderIsCutOff(t *testing.T) {
	shadow := &Shadow{
		Clock: time.Now, Timeout: 10 * time.Millisecond,
		Moderation: func(ctx context.Context, _, _ []string) (bool, error) {
			<-ctx.Done()
			return false, ctx.Err()
		},
		Log: func(ShadowCounts) {},
	}
	shadow.Observe(context.Background(), shadowInput(time.Now()))
	if shadow.counts.Failed != 1 {
		t.Fatalf("counts = %+v", shadow.counts)
	}
}

func TestShadowLogsFirstThenHourlyAndOnFlush(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	var logged []ShadowCounts
	shadow := &Shadow{
		Clock:      func() time.Time { return now },
		Moderation: func(context.Context, []string, []string) (bool, error) { return false, nil },
		Log:        func(c ShadowCounts) { logged = append(logged, c) },
	}
	observe := func() { shadow.Observe(context.Background(), shadowInput(now)) }
	shadow.Flush()
	observe()
	observe()
	now = now.Add(time.Hour)
	observe()
	observe()
	shadow.Flush()
	shadow.Flush()
	want := []ShadowCounts{{Evaluated: 1}, {Evaluated: 3}, {Evaluated: 4}}
	if len(logged) != len(want) {
		t.Fatalf("logged = %+v", logged)
	}
	for i := range want {
		if logged[i] != want[i] {
			t.Errorf("line %d = %+v, want %+v", i, logged[i], want[i])
		}
	}
}

// shadowInput is one anchored key whose published verdict matches v3.
func shadowInput(now time.Time) ShadowInput {
	anchor := recomputeObs("aaaaaaaa-0000-0000-0000-000000000009", "ref-9", now)
	key := priceKeyOf(anchor)
	return ShadowInput{
		Key: key, Anchors: []domain.Observation{anchor}, Now: now,
		Published: domain.Result{Verdict: domain.VerdictUnknown},
	}
}
