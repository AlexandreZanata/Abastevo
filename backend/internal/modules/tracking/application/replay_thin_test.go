package application_test

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
)

var replayStart = time.Date(2026, 11, 18, 6, 0, 0, 0, time.UTC)

func replayPoint(i int, at time.Time, speed int32) app.ReplayPoint {
	return app.ReplayPoint{Sequence: int64(i + 1), At: at, ReceivedAt: at.Add(time.Second), Lat: int32(-235505200 + i), Lon: -466333080, Accuracy: 8, Speed: &speed}
}

func byTime(points []app.ReplayPoint) []app.ReplayPoint {
	out := slices.Clone(points)
	slices.SortStableFunc(out, func(a, b app.ReplayPoint) int { return a.At.Compare(b.At) })
	return out
}

func hasInstant(points []app.ReplayPoint, at time.Time) bool {
	return slices.ContainsFunc(points, func(p app.ReplayPoint) bool { return p.At.Equal(at) })
}

// EMP-GPS-009: a trip within the limit is answered whole.
func TestReplayWithinTheLimitKeepsEveryPoint(t *testing.T) {
	var v app.ReplayView
	for i := range 50 {
		v.Points = append(v.Points, replayPoint(i, replayStart.Add(time.Duration(i)*3*time.Second), 1500))
	}
	want := slices.Clone(v.Points)
	if v.Thin(50); v.OmittedCount != 0 || !reflect.DeepEqual(v.Points, want) {
		t.Fatal("a short trip lost points", v.OmittedCount, len(v.Points))
	}
}

// EMP-GPS-009, BR-GPS-023/024: a thinned track is a part of the stored one, in
// the same order. It never opens a silence that a reader would take for a gap,
// and it keeps the points where a gap or a stop begins and ends.
func TestThinnedReplayKeepsTheShapeOfTheTrack(t *testing.T) {
	const limit = 900
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 391))
		v := app.ReplayView{Session: &app.TrackSession{}}
		at, coarse := replayStart, false
		for i := 0; len(v.Points) < 4000; {
			run, step, speed := 20+r.IntN(400), 3*time.Second, int32(900+r.IntN(1500))
			switch r.IntN(4) {
			case 0: // stands
				run, step, speed = 1+r.IntN(20), 120*time.Second, 0
			case 1: // stands for a few seconds
				run, speed = 1+r.IntN(4), 0
			}
			switch r.IntN(12) {
			case 0: // no signal
				v.Gaps = append(v.Gaps, app.ReplayGap{From: at, To: at.Add(10 * time.Minute)})
				at = at.Add(10 * time.Minute)
			case 1: // a pause between two fixes
				v.Session.Transitions = append(v.Session.Transitions, app.TrackTransition{State: "SUSPENDED", At: at.Add(time.Second)}, app.TrackTransition{State: "RECORDING", At: at.Add(2 * time.Second)})
			case 3: // a reported gap between two fixes
				v.Gaps = append(v.Gaps, app.ReplayGap{From: at, To: at.Add(step)})
			case 2:
				coarse = !coarse
			}
			for range run {
				at = at.Add(step)
				p := replayPoint(i, at, speed)
				if p.Coarse = coarse; r.IntN(300) == 0 {
					p.Speed = nil
				}
				v.Points = append(v.Points, p)
				i++
			}
		}
		// Part of the trip arrived late, after newer points.
		cut := r.IntN(1000)
		v.Points = append(slices.Clone(v.Points[cut:]), v.Points[:cut]...)
		before := slices.Clone(v.Points)
		v.Thin(limit)

		if len(v.Points) > limit || v.OmittedCount != len(before)-len(v.Points) {
			t.Fatalf("seed %d: %d points, %d omitted of %d", seed, len(v.Points), v.OmittedCount, len(before))
		}
		next := 0
		for _, p := range v.Points {
			for next < len(before) && !reflect.DeepEqual(before[next], p) {
				next++
			}
			if next == len(before) {
				t.Fatalf("seed %d: a point was invented, changed or moved", seed)
			}
			next++
		}
		all, kept := byTime(before), byTime(v.Points)
		if !kept[0].At.Equal(all[0].At) || !kept[len(kept)-1].At.Equal(all[len(all)-1].At) {
			t.Fatalf("seed %d: an end of the track is missing", seed)
		}
		for i := 1; i < len(all); i++ {
			a, b := all[i-1], all[i]
			paused := slices.ContainsFunc(v.Session.Transitions, func(t app.TrackTransition) bool { return t.At.After(a.At) && t.At.Before(b.At) })
			reported := slices.ContainsFunc(v.Gaps, func(g app.ReplayGap) bool { return g.From.Before(b.At) && g.To.After(a.At) })
			standing := func(p app.ReplayPoint) bool { return p.Speed != nil && *p.Speed == 0 }
			if (b.At.Sub(a.At) > domain.GapThreshold || a.Coarse != b.Coarse || paused || reported || standing(a) != standing(b)) && (!hasInstant(kept, a.At) || !hasInstant(kept, b.At)) {
				t.Fatalf("seed %d: a side of a gap or a stop is missing at %s", seed, b.At)
			}
		}
		for i := 1; i < len(kept); i++ {
			if kept[i].At.Sub(kept[i-1].At) > domain.GapThreshold && slices.ContainsFunc(all, func(p app.ReplayPoint) bool { return p.At.After(kept[i-1].At) && p.At.Before(kept[i].At) }) {
				t.Fatalf("seed %d: thinning opened a gap at %s", seed, kept[i].At)
			}
		}
	}
}

// The limit holds also for a trip that is nothing but starts and stops, and for
// one that stood for weeks.
func TestThinnedReplayNeverPassesTheLimit(t *testing.T) {
	for name, make := range map[string]func(i int) app.ReplayPoint{
		"starts and stops": func(i int) app.ReplayPoint {
			return replayPoint(i, replayStart.Add(time.Duration(i)*3*time.Second), int32(i%2)*800)
		},
		"weeks standing": func(i int) app.ReplayPoint {
			return replayPoint(i, replayStart.Add(time.Duration(i)*120*time.Second), 0)
		},
		"only gaps": func(i int) app.ReplayPoint {
			return replayPoint(i, replayStart.Add(time.Duration(i)*10*time.Minute), 1200)
		},
	} {
		t.Run(name, func(t *testing.T) {
			var v app.ReplayView
			for i := range app.MaxReplayPoints*2 + 1 {
				v.Points = append(v.Points, make(i))
			}
			all := v.Points
			v.Thin(app.MaxReplayPoints)
			if len(v.Points) > app.MaxReplayPoints || len(v.Points) < app.MaxReplayPoints/3 || v.OmittedCount != len(all)-len(v.Points) {
				t.Fatal("points", len(v.Points), v.OmittedCount)
			}
			if !v.Points[0].At.Equal(all[0].At) || !v.Points[len(v.Points)-1].At.Equal(all[len(all)-1].At) {
				t.Fatal("an end of the track is missing")
			}
			for i := 1; i < len(v.Points); i++ {
				if !v.Points[i].At.After(v.Points[i-1].At) {
					t.Fatal("a point is repeated or out of order", i)
				}
			}
		})
	}
}
