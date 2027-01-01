package metrics

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Stage totals are per request, not per query. Concurrent database spans
// are additive, so their sum can exceed elapsed wall time.
type Stage int

const (
	Acquire Stage = iota
	Query
	response
	total
)

var stageNames = [...]string{"acquire", "sql", "response", "total"}
var stageFamilies = [...]string{"tracking", "reports", "company", "stations", "community", "other", "sync"}
var latencyBounds = [...]float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 20}

func familyOf(path string) int {
	switch {
	case strings.HasPrefix(path, "/v1/orgs/"):
		switch {
		case strings.HasSuffix(path, "/sync/operations"):
			return 6
		case strings.Contains(path, "/tracking/"), strings.Contains(path, "/location/"), strings.Contains(path, "/trackers/"):
			return 0
		case strings.Contains(path, "/reports/"), strings.Contains(path, "/exports/"):
			return 1
		default:
			return 2
		}
	case strings.HasPrefix(path, "/v1/reports/"):
		return 1
	case strings.HasPrefix(path, "/v1/stations"), strings.HasPrefix(path, "/v1/quality/"):
		return 3
	case strings.HasPrefix(path, "/v1/community/"), strings.HasPrefix(path, "/v1/forum/"):
		return 4
	default:
		return 5
	}
}

type timingKey struct{}
type RequestTime struct{ durations [len(stageNames)]atomic.Int64 }

func Timing(ctx context.Context) *RequestTime {
	t, _ := ctx.Value(timingKey{}).(*RequestTime)
	return t
}

func (t *RequestTime) Add(stage Stage, d time.Duration) {
	if t != nil && d >= 0 {
		t.durations[stage].Add(int64(max(d, time.Nanosecond)))
	}
}

type histogram struct {
	counts [len(latencyBounds) + 1]uint64
	sum    float64
}

type latencyMetrics struct {
	mu     sync.Mutex
	series [len(stageFamilies)][len(stageNames)]histogram
}

func (l *latencyMetrics) record(path string, t *RequestTime) {
	f := familyOf(path)
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range stageNames {
		seconds := time.Duration(t.durations[i].Load()).Seconds()
		if seconds == 0 {
			continue
		}
		h := &l.series[f][i]
		bin := 0
		for bin < len(latencyBounds) && seconds > latencyBounds[bin] {
			bin++
		}
		h.counts[bin]++
		h.sum += seconds
	}
}
func (l *latencyMetrics) expose(b *strings.Builder) {
	l.mu.Lock()
	snapshot := l.series
	l.mu.Unlock()
	header := false
	for i, f := range stageFamilies {
		for j, s := range stageNames {
			h := snapshot[i][j]
			if h.sum == 0 {
				continue
			}
			if !header {
				b.WriteString("# HELP http_stage_seconds Cumulative time in a stage per HTTP request that used it.\n# TYPE http_stage_seconds histogram\n")
				header = true
			}
			labels := fmt.Sprintf(`family="%s",stage="%s"`, f, s)
			var sum uint64
			for k, upper := range latencyBounds {
				sum += h.counts[k]
				fmt.Fprintf(b, "http_stage_seconds_bucket{%s,le=\"%g\"} %d\n", labels, upper, sum)
			}
			sum += h.counts[len(latencyBounds)]
			fmt.Fprintf(b, "http_stage_seconds_bucket{%s,le=\"+Inf\"} %d\nhttp_stage_seconds_count{%s} %d\nhttp_stage_seconds_sum{%s} %g\n", labels, sum, labels, sum, labels, h.sum)
		}
	}
}
