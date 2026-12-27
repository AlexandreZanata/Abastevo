package domain

import (
	"math"
	"math/bits"
	"time"
)

// window counts events of the last span with two buckets: the full current one
// and the part of the previous one that the span still covers.
type window struct {
	start    int64 // number of the current bucket since the epoch
	current  uint32
	previous uint32
}

func (w *window) roll(now time.Time, span time.Duration) {
	bucket := now.UnixNano() / int64(span)
	switch {
	case bucket == w.start:
	case bucket == w.start+1:
		w.start, w.previous, w.current = bucket, w.current, 0
	default: // a long pause, or a clock that went back
		w.start, w.previous, w.current = bucket, 0, 0
	}
}

func (w *window) add(now time.Time, span time.Duration, n uint32) {
	w.roll(now, span)
	if w.current <= math.MaxUint32-n {
		w.current += n
	}
}

func (w *window) total(now time.Time, span time.Duration) int {
	w.roll(now, span)
	left := 1 - float64(now.UnixNano()%int64(span))/float64(span)
	return int(w.current) + int(float64(w.previous)*left)
}

// sketchSize registers estimate how many different values were seen, with an
// error near 9 %, in a fixed size whatever the number of values.
const sketchSize = 128

type registers [sketchSize]uint8

// sketch is a HyperLogLog over the last one to two spans: a client cannot
// start from zero by waiting for the turn of the hour.
type sketch struct {
	start    int64
	current  registers
	previous registers
}

func (s *sketch) roll(now time.Time, span time.Duration) {
	bucket := now.UnixNano() / int64(span)
	switch {
	case bucket == s.start:
	case bucket == s.start+1:
		s.start, s.previous, s.current = bucket, s.current, registers{}
	default:
		*s = sketch{start: bucket}
	}
}

// add takes a well mixed 64-bit hash of the value and tells whether the
// estimate can have changed.
func (s *sketch) add(now time.Time, span time.Duration, hash uint64) bool {
	s.roll(now, span)
	register := hash % sketchSize
	rank := uint8(bits.LeadingZeros64(hash|(sketchSize-1))) + 1
	if rank <= s.current[register] {
		return false
	}
	s.current[register] = rank
	return true
}

// total weighs the previous span by the part of it that is still covered.
func (s *sketch) total(now time.Time, span time.Duration) int {
	s.roll(now, span)
	left := 1 - float64(now.UnixNano()%int64(span))/float64(span)
	both := s.current
	for i, rank := range s.previous {
		both[i] = max(both[i], rank)
	}
	fresh := s.current.estimate()
	return int(math.Round(fresh + (both.estimate()-fresh)*left))
}

func (r registers) estimate() float64 {
	sum, empty := 0.0, 0
	for _, rank := range r {
		sum += math.Exp2(-float64(rank))
		if rank == 0 {
			empty++
		}
	}
	const m = float64(sketchSize)
	estimate := 0.7213 / (1 + 1.079/m) * m * m / sum
	if estimate <= 2.5*m && empty > 0 { // few values: count the empty registers
		estimate = m * math.Log(m/float64(empty))
	}
	return estimate
}
