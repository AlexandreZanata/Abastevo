package metrics

import (
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

// MaxSeriesPerMetric caps the series one metric may hold: a mislabeled
// caller fails loudly instead of growing memory with request data.
const MaxSeriesPerMetric = 512

var (
	ErrBadName       = errors.New("metrics: invalid metric or label name")
	ErrCardinality   = errors.New("metrics: series cap exceeded")
	namePattern      = regexp.MustCompile(`^[a-z_:][a-z0-9_:]*$`)
	reservedCounters = map[string]bool{"metrics_dropped_total": true, "http_stage_seconds": true, "http_stage_seconds_sum": true, "http_stage_seconds_count": true, "http_stage_seconds_bucket": true}
)

func validName(s string) bool { return namePattern.MatchString(s) }

// Registry owns every metric. The zero value is unusable; build with
// NewRegistry.
type Registry struct {
	mu       sync.Mutex
	counters map[string]*Counter
	gauges   map[string]*Gauge
	funcs    map[string]*GaugeFunc
	dropped  int64
	stages   latencyMetrics
}

// NewRegistry builds an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		counters: map[string]*Counter{},
		gauges:   map[string]*Gauge{},
		funcs:    map[string]*GaugeFunc{},
	}
}

// Counter is a monotonically increasing total partitioned by labels.
type Counter struct{ seriesSet }

// Gauge is a point-in-time value partitioned by labels.
type Gauge struct{ seriesSet }

// A metric has a fixed label order. Retain only an owned key and the
// rendered labels per series. Never keep a caller's map between requests.
type seriesSet struct {
	name, help string
	labels     []string
	mu         sync.Mutex
	index      map[string]int
	samples    []sample
}

type sample struct {
	labels string
	value  float64
}

func newSeriesSet(name, help string, labels []string) seriesSet {
	return seriesSet{name: name, help: help, labels: append([]string(nil), labels...), index: make(map[string]int)}
}

// GaugeFunc evaluates once per scrape: cheap readers only (pool stats,
// queue depth), never blocking I/O inside the scrape path beyond a
// bounded query.
type GaugeFunc struct {
	name string
	help string
	kind string
	fn   func() float64
}

func checkName(name string, labels []string) error {
	if !validName(name) || reservedCounters[name] {
		return fmt.Errorf("%w: %q", ErrBadName, name)
	}
	seen := map[string]bool{}
	for _, l := range labels {
		if !validName(l) || seen[l] {
			return fmt.Errorf("%w: %q", ErrBadName, l)
		}
		seen[l] = true
	}
	return nil
}

// update checks values even for a known series. Lengths distinguish adjacent
// values without reserving any delimiter. The common HTTP key fits on the
// stack. Longer keys grow normally and are never truncated.
func (s *seriesSet) update(r *Registry, values map[string]string, n float64, add bool) error {
	if len(values) != len(s.labels) {
		return fmt.Errorf("%w: label arity", ErrBadName)
	}
	var buf [128]byte
	key := buf[:0]
	for _, name := range s.labels {
		v, ok := values[name]
		if !ok || strings.ContainsAny(v, "\n\"\\") {
			return fmt.Errorf("%w: label value", ErrBadName)
		}
		key = binary.AppendUvarint(key, uint64(len(v)))
		key = append(key, v...)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if i, ok := s.index[string(key)]; ok {
		if add {
			s.samples[i].value += n
		} else {
			s.samples[i].value = n
		}
		return nil
	}
	if len(s.samples) >= MaxSeriesPerMetric {
		r.refuse()
		return ErrCardinality
	}
	s.index[string(key)] = len(s.samples)
	// A counter always starts at positive zero. A gauge stores even the
	// sign of its first sample verbatim.
	if add && n == 0 {
		n = 0
	}
	s.samples = append(s.samples, sample{labels: formatLabels(values), value: n})
	return nil
}

// Counter registers (or returns) a counter with fixed label names.
func (r *Registry) Counter(name, help string, labels ...string) (*Counter, error) {
	if err := checkName(name, labels); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.counters[name]; ok {
		if strings.Join(c.labels, ",") != strings.Join(labels, ",") {
			return nil, fmt.Errorf("%w: redefined labels", ErrBadName)
		}
		return c, nil
	}
	c := &Counter{newSeriesSet(name, help, labels)}
	r.counters[name] = c
	return c, nil
}

// Gauge registers (or returns) a gauge with fixed label names.
func (r *Registry) Gauge(name, help string, labels ...string) (*Gauge, error) {
	if err := checkName(name, labels); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if g, ok := r.gauges[name]; ok {
		if strings.Join(g.labels, ",") != strings.Join(labels, ",") {
			return nil, fmt.Errorf("%w: redefined labels", ErrBadName)
		}
		return g, nil
	}
	g := &Gauge{newSeriesSet(name, help, labels)}
	r.gauges[name] = g
	return g, nil
}

// GaugeFunc registers a scrape-time gauge.
func (r *Registry) GaugeFunc(name, help string, fn func() float64) (*GaugeFunc, error) {
	return r.scrapeFunc(name, help, "gauge", fn)
}

// CounterFunc registers a total that something else counts, such as the
// connection pool; fn must never go back while the process lives.
func (r *Registry) CounterFunc(name, help string, fn func() float64) (*GaugeFunc, error) {
	return r.scrapeFunc(name, help, "counter", fn)
}

func (r *Registry) scrapeFunc(name, help, kind string, fn func() float64) (*GaugeFunc, error) {
	if err := checkName(name, nil); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if g, ok := r.funcs[name]; ok {
		return g, nil
	}
	g := &GaugeFunc{name: name, help: help, kind: kind, fn: fn}
	r.funcs[name] = g
	return g, nil
}

// Dropped counts series refused by the cardinality cap.
func (r *Registry) Dropped() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dropped
}

func (r *Registry) refuse() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dropped++
}

// Inc adds one to the named series, dropping (and counting) series
// past the cap instead of growing memory.
func (c *Counter) Inc(r *Registry, values map[string]string) error {
	return c.Add(r, 1, values)
}

// Add adds n to the named series.
func (c *Counter) Add(r *Registry, n float64, values map[string]string) error {
	return c.update(r, values, n, true)
}

// Set replaces the named series value.
func (g *Gauge) Set(r *Registry, v float64, values map[string]string) error {
	return g.update(r, values, v, false)
}
