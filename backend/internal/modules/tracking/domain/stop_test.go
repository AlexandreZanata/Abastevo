package domain

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestStopCheckpointMatchesFullScanWithLateSegments(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rng := rand.New(rand.NewPCG(795, 503))
	var fixes []StopSample
	var state StopCheckpoint
	var rebuilt int
	for i := 1; i <= 700; i++ {
		// Variable intervals include paused recording and gaps. Late fixes cross
		// the active cluster, the preceding boundary and older, unrelated trips.
		at := start.Add(time.Duration(i*240) * time.Second)
		if i%11 == 0 {
			at = at.Add(-time.Duration(1+rng.IntN(i*240)) * time.Second)
		}
		lat := int32(i/120*60000 + rng.IntN(3000))
		if i > 360 && i < 500 {
			lat += int32(rng.IntN(30000))
		}
		incoming := StopSample{TrackFix: TrackFix{At: at, Lat: lat, Accuracy: 5, Coarse: i%17 == 0}, Seq: int32(i), Ord: 1}
		fixes = append(fixes, incoming)
		slices.SortFunc(fixes, func(a, b StopSample) int { return a.At.Compare(b.At) })
		next, ok := state.Advance([]StopSample{incoming})
		if !ok {
			next = RebuildStop(fixes)
			rebuilt++
		}
		state = next
		raw := make([]TrackFix, len(fixes))
		for j, f := range fixes {
			raw[j] = f.TrackFix
		}
		now := fixes[len(fixes)-1].At
		want, err := EvaluateLongStop("t", "s", "u", raw, now, 3600)
		got, gotErr := state.Alert("t", "s", "u", now, 3600)
		if err != gotErr || !reflect.DeepEqual(got, want) {
			t.Fatalf("step %d mismatch got %+v want %+v", i, got, want)
		}
	}
	if rebuilt >= 350 {
		t.Fatal("unexpected rebuild frequency", rebuilt)
	}
}

func BenchmarkLongStopBatch(b *testing.B) {
	for _, n := range []int{10, 9600} {
		name := "start"
		if n > 10 {
			name = "8h"
		}
		start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		all := make([]StopSample, n+1)
		raw := make([]TrackFix, n+1)
		for j := range all {
			raw[j] = TrackFix{At: start.Add(time.Duration(j) * 3 * time.Second), Lat: int32(j % 1000), Accuracy: 8}
			all[j] = StopSample{TrackFix: raw[j], Seq: int32(j + 1), Ord: 1}
		}
		state := RebuildStop(all[:n])
		b.Run(name+"/full", func(b *testing.B) {
			for b.Loop() {
				_, _ = EvaluateLongStop("t", "s", "u", raw, raw[n].At, 3600)
			}
		})
		b.Run(name+"/append", func(b *testing.B) {
			for b.Loop() {
				next, ok := state.Advance(all[n:])
				if !ok {
					b.Fatal("rescanned")
				}
				_, _ = next.Alert("t", "s", "u", raw[n].At, 3600)
			}
		})
	}
}
func TestAdvanceEarlierFixAndLaterMovementDoesNotShiftTheBoundary(t *testing.T) {
	sample := func(index int32, lat int32) StopSample {
		return StopSample{TrackFix: TrackFix{At: time.Unix(int64(index)*60, 0), Lat: lat, Accuracy: 8}, Seq: index, Ord: 1}
	}
	old := []StopSample{sample(2, 50000), sample(3, 0)}
	incoming := []StopSample{sample(1, 50000), sample(4, 50000)}
	state, ok := RebuildStop(old).Advance(incoming)
	if !ok || state.Boundary.Seq != 3 || state.Anchor.Seq != 4 {
		t.Fatalf("old fix shifted latest cluster %+v", state)
	}
}
