package e2e

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"sync"
	"time"
)

// report is T outside `go test`.
type report struct {
	ctx      context.Context
	out      io.Writer
	name     string
	mu       sync.Mutex
	failed   bool
	cleanups []func()
}

func (r *report) Helper()                  {}
func (r *report) Context() context.Context { return r.ctx }
func (r *report) Cleanup(f func())         { r.cleanups = append(r.cleanups, f) }
func (r *report) Logf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fmt.Fprintf(r.out, "  %s: %s\n", r.name, fmt.Sprintf(format, args...))
}
func (r *report) Errorf(format string, args ...any) {
	r.Logf(format, args...)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failed = true
}
func (r *report) Fatalf(format string, args ...any) {
	r.Errorf(format, args...)
	runtime.Goexit()
}

// Run runs one check outside `go test` and reports whether it passed. A crash
// is a failure, never the end of the other checks.
func Run(ctx context.Context, out io.Writer, name string, check func(T)) bool {
	ctx, cancel := context.WithCancel(ctx)
	r := &report{ctx: ctx, out: out, name: name}
	start, done := time.Now(), make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if crash := recover(); crash != nil {
				r.Errorf("crashed: %v", crash)
			}
			cancel()
			for i := len(r.cleanups) - 1; i >= 0; i-- {
				r.cleanups[i]()
			}
		}()
		check(r)
	}()
	<-done
	r.mu.Lock()
	defer r.mu.Unlock()
	verdict := "ok  "
	if r.failed {
		verdict = "FAIL"
	}
	fmt.Fprintf(out, "%s %s (%.1fs)\n", verdict, name, time.Since(start).Seconds())
	return !r.failed
}
