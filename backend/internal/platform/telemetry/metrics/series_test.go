package metrics

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
)

// B-BR-011: repeated request counters must keep their label set private and
// bounded without allocating a copy of the same labels on every observation.
func TestKnownRequestSeriesReusesLabels(t *testing.T) {
	reg := NewRegistry()
	requests, _ := reg.Counter("requests", "total", "method", "route", "class")
	duration, _ := reg.Counter("duration", "total", "method", "route", "class")
	record := func() {
		values := map[string]string{"method": "GET", "route": "/v1/stations/{station_id}/profile", "class": "2xx"}
		if requests.Inc(reg, values) != nil || duration.Add(reg, 0.5, values) != nil {
			t.Fatal("valid labels refused")
		}
	}
	record()
	if n := testing.AllocsPerRun(100, record); n > 0 {
		t.Fatalf("repeated observation allocated %.1f objects", n)
	}
}

func TestSeriesOwnLabelsAndRejectInvalidUpdates(t *testing.T) {
	reg := NewRegistry()
	c, _ := reg.Counter("total", "count", "z", "y", "b", "a")
	g, _ := reg.Gauge("depth", "depth", "z", "y", "b", "a")
	values := map[string]string{"z": "", "a": "request", "y": "POST", "b": strings.Repeat("x", 500)}
	if c.Inc(reg, values) != nil || g.Set(reg, 8, values) != nil {
		t.Fatal("first use")
	}
	values["z"] = "next"
	if c.Add(reg, 2.25, values) != nil || g.Set(reg, 6, values) != nil {
		t.Fatal("new series")
	}
	if g.Set(reg, 0, values) != nil {
		t.Fatal("replace gauge")
	}
	for _, bad := range []string{"\n", "\\", "\""} {
		values["b"] = bad
		if c.Inc(reg, values) == nil || g.Set(reg, 0, values) == nil {
			t.Fatal("invalid value accepted")
		}
	}
	delete(values, "b")
	values["wrong"] = "x"
	if c.Add(reg, 1, values) == nil || g.Set(reg, 0, values) == nil {
		t.Fatal("incorrect label name")
	}
	out := reg.Expose()
	for _, want := range []string{"total" + fmt.Sprintf(`{a="request",b="%s",y="POST",z=""} 1`, strings.Repeat("x", 500)), `z="next"} 2.25`, `z=""} 8`, `z="next"} 0`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if reg.Dropped() != 0 {
		t.Fatal("bad input counted as a series rejection")
	}
}

func TestFirstCounterAddsToZeroAndGaugePreservesSign(t *testing.T) {
	reg := NewRegistry()
	c, _ := reg.Counter("total", "requests")
	g, _ := reg.Gauge("depth", "queue")
	neg := math.Copysign(0, -1)
	if c.Add(reg, neg, nil) != nil || g.Set(reg, neg, nil) != nil {
		t.Fatal("zero refused")
	}
	out := reg.Expose()
	if !strings.Contains(out, "\ntotal 0\n") || !strings.Contains(out, "\ndepth -0\n") {
		t.Fatal(out)
	}
}

func TestScrapesWhileCountersFillAndReachTheCap(t *testing.T) {
	reg := NewRegistry()
	c, _ := reg.Counter("total", "requests", "route")
	g, _ := reg.Gauge("depth", "queue", "route")
	var wg sync.WaitGroup
	const writers = 4
	var first sync.WaitGroup
	first.Add(writers)
	resume := make(chan struct{})
	for range writers {
		wg.Go(func() {
			for i := range MaxSeriesPerMetric {
				labels := map[string]string{"route": fmt.Sprintf("r%d", i)}
				rejected := c.Inc(reg, labels) != nil || g.Set(reg, float64(i), labels) != nil
				if i == 0 {
					first.Done()
					<-resume
				}
				if rejected {
					t.Error("series inside budget rejected")
					return
				}
			}
		})
	}
	first.Wait()
	firstScrape := reg.Expose()
	close(resume)
	if !strings.Contains(firstScrape, fmt.Sprintf("total{route=\"r0\"} %d\n", writers)) {
		t.Error("missing first increments")
	}
	for range 3 {
		_ = reg.Expose()
	}
	wg.Wait()
	extra := map[string]string{"route": "extra"}
	if c.Inc(reg, extra) != ErrCardinality || g.Set(reg, 0, extra) != ErrCardinality || reg.Dropped() != 2 {
		t.Fatal("cap not enforced")
	}
	known := map[string]string{"route": "r0"}
	if c.Add(reg, 0.5, known) != nil || g.Set(reg, -1, known) != nil {
		t.Fatal("existing series lost after cap")
	}
	out := reg.Expose()
	for i := range MaxSeriesPerMetric {
		requests, depth := float64(writers), i
		if i == 0 {
			requests += 0.5
			depth = -1
		}
		if !strings.Contains(out, fmt.Sprintf("total{route=\"r%d\"} %v\n", i, requests)) || !strings.Contains(out, fmt.Sprintf("depth{route=\"r%d\"} %v\n", i, depth)) {
			t.Fatalf("wrong series for %d", i)
		}
	}
}

func BenchmarkRequestMetrics(b *testing.B) {
	reg := NewRegistry()
	n, _ := reg.Counter("requests", "total", "method", "route", "class")
	sec, _ := reg.Counter("duration", "time", "method", "route", "class")
	for _, path := range []string{"/v1/stations/{station_id}/profile", "/v1/orgs/{org_id}/vehicles/{vehicle_id}/fuelings"} {
		b.Run(path, func(b *testing.B) {
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					values := map[string]string{"method": "GET", "route": path, "class": "2xx"}
					_ = n.Inc(reg, values)
					_ = sec.Add(reg, 0.001, values)
				}
			})
		})
	}
}

func BenchmarkMetricsScrape(b *testing.B) {
	reg := NewRegistry()
	c, _ := reg.Counter("requests", "total", "method", "route", "class")
	for i := range MaxSeriesPerMetric {
		_ = c.Inc(reg, map[string]string{"method": "GET", "route": fmt.Sprintf("/fixture/%d/{id}", i), "class": "2xx"})
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = reg.Expose()
	}
}
