// Package loadshed keeps one kind of anonymous read from taking the whole
// process. Each room runs a fixed number of requests at once; the next ones
// wait shortly in a bounded queue and are then refused before they cost any
// database work. A request without a room is never refused here.
package loadshed

import (
	"net/http"
	"sync/atomic"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// maxQueue bounds the memory of the readers waiting for one room. It is long
// on purpose: a reader who waits costs less than one who is refused at once
// and repeats the request.
const maxQueue = 1024

// retryAfterSeconds spaces the next attempt of a refused reader.
const retryAfterSeconds = "2"

type room struct {
	slots   chan struct{}
	waiting atomic.Int64
}

// Shedder admits requests to their rooms.
type Shedder struct {
	rooms  map[string]*room
	wait   time.Duration
	pick   func(*http.Request) string
	refuse func(room string)
}

// New bounds each named room to its slots. wait is the longest a request
// queues. pick names the room of a request, empty for none. refused, when not
// nil, observes every refusal.
func New(slots map[string]int, wait time.Duration, pick func(*http.Request) string, refused func(room string)) *Shedder {
	s := &Shedder{rooms: map[string]*room{}, wait: wait, pick: pick, refuse: refused}
	for name, count := range slots {
		s.rooms[name] = &room{slots: make(chan struct{}, count)}
	}
	return s
}

// Middleware runs a request in its room or answers 503 with Retry-After.
func (s *Shedder) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := s.pick(r)
		place := s.rooms[name]
		if place == nil {
			next.ServeHTTP(w, r)
			return
		}
		if !place.enter(r, s.wait) {
			if s.refuse != nil {
				s.refuse(name)
			}
			w.Header().Set("Retry-After", retryAfterSeconds)
			httpapi.WriteError(w, r, http.StatusServiceUnavailable, "request.overloaded", "too many readers right now, try again shortly", nil)
			return
		}
		defer place.leave()
		next.ServeHTTP(w, r)
	})
}

// enter takes a slot, in arrival order, or reports that the room is too busy.
func (p *room) enter(r *http.Request, wait time.Duration) bool {
	select {
	case p.slots <- struct{}{}:
		return true
	default:
	}
	if p.waiting.Add(1) > maxQueue {
		p.waiting.Add(-1)
		return false
	}
	defer p.waiting.Add(-1)
	limit := time.NewTimer(wait)
	defer limit.Stop()
	select {
	case p.slots <- struct{}{}:
		return true
	case <-limit.C:
		return false
	case <-r.Context().Done():
		return false
	}
}

func (p *room) leave() { <-p.slots }
