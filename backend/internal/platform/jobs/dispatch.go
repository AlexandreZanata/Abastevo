package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"
)

// Handler executes one claimed job. Version gates the payload envelope;
// unknown versions fail safely toward DEAD instead of running blind.
type Handler interface {
	Kind() string
	Version() int
	Handle(ctx context.Context, job Job) error
}

// Backoff is an optional Handler capability: the wait before the next retry
// after the given attempt (the first is 1). Zero keeps the dispatcher default.
type Backoff interface {
	RetryDelay(attempts int32) time.Duration
}

// postponed is a handler result that says "not now" instead of "failed".
type postponed struct {
	cause error
	delay time.Duration
}

func (p postponed) Error() string { return p.cause.Error() }
func (p postponed) Unwrap() error { return p.cause }

// Postpone wraps a handler error that is not about the job, like a resource
// held by another process: the job runs again after delay and the attempt is
// given back, so waiting never parks it. The cause must end by itself.
func Postpone(cause error, delay time.Duration) error {
	return postponed{cause: cause, delay: delay}
}

// Postponed reports whether a handler asked for a later run, and when.
func Postponed(err error) (time.Duration, bool) {
	var later postponed
	if errors.As(err, &later) {
		return later.delay, true
	}
	return 0, false
}

// Dispatcher claims jobs and runs their registered handlers. Unknown kinds
// and version mismatches fail toward DEAD with a reason; handler errors
// retry with backoff until the cap, then park. Cancellation stops between
// jobs; in-flight handlers observe the context, and a job interrupted by it
// goes back to the queue with its attempt.
type Dispatcher struct {
	Queue      *Queue
	Handlers   map[string]Handler
	WorkerID   string
	LeaseTTL   time.Duration
	RetryDelay time.Duration
	// Kind isolates one serial execution slot; empty claims any allowed kind.
	Kind string
	// ExcludedKinds reserves selected kinds for independent dispatchers.
	ExcludedKinds []string
	// Log receives operator records; nil keeps the dispatcher silent.
	Log Logger
	// Admit reserves capacity before the handler starts. Refusals give back the attempt.
	Admit func(kind string) (release func(), ok bool)
	wake  chan struct{}
}

// Logger is the part of the process logger a dispatcher needs.
type Logger interface {
	Info(ctx context.Context, code, msg string, args ...any)
	Warn(ctx context.Context, code, msg string, args ...any)
}

func (d *Dispatcher) warn(ctx context.Context, code, msg string, args ...any) {
	if d.Log != nil {
		d.Log.Warn(ctx, code, msg, args...)
	}
}

func (d *Dispatcher) leaseTTL() time.Duration {
	if d.LeaseTTL > 0 {
		return d.LeaseTTL
	}
	return 5 * time.Minute
}

func (d *Dispatcher) retryDelay() time.Duration {
	if d.RetryDelay > 0 {
		return d.RetryDelay
	}
	return time.Minute
}

// RunOnce claims and handles a single job of any registered kind,
// reporting whether work was found.
func (d *Dispatcher) RunOnce(ctx context.Context) (bool, error) {
	job, err := d.Queue.claim(ctx, d.Kind, d.WorkerID, d.leaseTTL(), d.ExcludedKinds)
	if err != nil {
		if errors.Is(err, ErrNoJob) {
			return false, nil
		}
		return false, err
	}
	started := time.Now()
	end, err := d.run(ctx, job)
	if errors.Is(err, ErrStaleLease) {
		return true, nil // Logged by settle; the new owner reports the job.
	}
	d.report(ctx, job, end, time.Since(started))
	return true, err
}

// run handles one claimed job and stores how it ended.
func (d *Dispatcher) run(ctx context.Context, job Job) (outcome, error) {
	// A kind or version that this worker does not know may belong to the next
	// release, whose worker is arriving: wait as after any other failure.
	handler, ok := d.Handlers[job.Kind]
	if !ok {
		return d.fail(ctx, job, d.retryDelay(), "unknown kind: "+job.Kind)
	}
	var envelope struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(job.Payload, &envelope); err != nil || envelope.Version != handler.Version() {
		return d.fail(ctx, job, d.retryDelay(), fmt.Sprintf("unsupported payload version for %s", job.Kind))
	}
	if d.Admit != nil {
		done, ok := d.Admit(job.Kind)
		if !ok {
			return d.postpone(ctx, job, 15*time.Second, "waiting for worker memory")
		}
		defer done()
	}
	handling, release := d.keepLease(ctx, job)
	handlerErr := d.handle(handling, handler, job)
	release()
	if handlerErr != nil {
		if ctx.Err() != nil {
			return d.postpone(ctx, job, 0, "worker shutdown: "+handlerErr.Error())
		}
		if delay, ok := Postponed(handlerErr); ok {
			return d.postpone(ctx, job, delay, handlerErr.Error())
		}
		delay := d.retryDelay()
		if backoff, ok := handler.(Backoff); ok {
			if own := backoff.RetryDelay(job.Attempts); own > 0 {
				delay = own
			}
		}
		return d.fail(ctx, job, delay, handlerErr.Error())
	}
	return d.settle(ctx, job, outcome{result: resultDone}, func(ctx context.Context) error {
		return d.Queue.Complete(ctx, job.ID, job.LeaseToken)
	})
}

// handle runs the handler and turns a panic into a failed attempt: one bad
// input must not end the process, and with it every other lane.
func (d *Dispatcher) handle(ctx context.Context, handler Handler, job Job) (err error) {
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("handler panic: %v", cause)
			d.warn(ctx, "jobs.handler-panic", "a job handler panicked; the attempt failed and the worker continues",
				slog.String("job_type", job.Kind), slog.String("job_id", job.ID),
				slog.String("error", SafeError(err)), slog.String("stack", panicStack()))
		}
	}()
	return handler.Handle(ctx, job)
}

// panicStack returns the frames of the current panic, bounded for one record.
// Frames hold function names, code positions and raw words, never text values.
func panicStack() string {
	stack := debug.Stack()
	if len(stack) > 4096 {
		stack = stack[:4096]
	}
	return string(stack)
}

// keepLease renews the lease while a handler runs, so a long job is never
// claimed twice and an expired lease means a dead worker. The returned
// context ends when another worker took the job over; release stops the
// renewal and must be called before the outcome is stored.
func (d *Dispatcher) keepLease(ctx context.Context, job Job) (handling context.Context, release func()) {
	handling, abandon := context.WithCancelCause(ctx)
	// Shutdown does not stop the renewal: the handler may still be finishing.
	renewing, stopRenewing := context.WithCancel(context.WithoutCancel(ctx))
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		every := d.leaseTTL() / 3
		var backoff OutageBackoff
		for wait := every; pause(renewing, wait); {
			attempt, cancel := context.WithTimeout(renewing, settleTimeout)
			err := d.Queue.Renew(attempt, job.ID, job.LeaseToken, d.leaseTTL())
			cancel()
			switch {
			case err == nil:
				backoff.Reset()
				wait = every
			case renewing.Err() != nil:
				return
			case errors.Is(err, ErrStaleLease):
				abandon(ErrStaleLease)
				return
			default:
				wait = min(backoff.Next(), every)
			}
		}
	}()
	return handling, func() {
		stopRenewing()
		<-finished
		abandon(nil)
	}
}

func (d *Dispatcher) fail(ctx context.Context, job Job, delay time.Duration, reason string) (outcome, error) {
	var status string
	end, err := d.settle(ctx, job, outcome{result: resultRetry, retryIn: delay, cause: reason}, func(ctx context.Context) (err error) {
		status, err = d.Queue.Fail(ctx, job.ID, job.LeaseToken, delay, reason)
		return err
	})
	if err == nil && status == "dead" {
		end.result, end.retryIn = resultDead, 0
	}
	return end, err
}

func (d *Dispatcher) postpone(ctx context.Context, job Job, delay time.Duration, reason string) (outcome, error) {
	return d.settle(ctx, job, outcome{result: resultPostponed, retryIn: delay, cause: reason}, func(ctx context.Context) error {
		return d.Queue.Postpone(ctx, job.ID, job.LeaseToken, delay, reason)
	})
}

// settleTimeout bounds one attempt to store an outcome, also after shutdown.
const settleTimeout = 5 * time.Second

// settle stores the outcome of a finished job. Signal cancellation stops
// claims and handlers, but cannot cancel the fenced acknowledgment of an
// effect already completed or interrupted. While the database is away the
// outcome is retried for one lease, because losing it repeats the effect. A
// superseded lease is not a failure of this process: the job has a new owner.
func (d *Dispatcher) settle(ctx context.Context, job Job, end outcome, store func(context.Context) error) (outcome, error) {
	deadline := time.Now().Add(d.leaseTTL())
	var backoff OutageBackoff
	for {
		attempt, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
		err := store(attempt)
		cancel()
		if err == nil {
			return end, nil
		}
		if errors.Is(err, ErrStaleLease) {
			d.warn(ctx, "jobs.lease-superseded", "another worker owns this job; its outcome here is dropped",
				slog.String("job_type", job.Kind), slog.String("job_id", job.ID))
			return end, err
		}
		if time.Now().After(deadline) || !pause(ctx, backoff.Next()) {
			return outcome{result: resultUnstored, cause: end.cause}, err
		}
	}
}

// OutageBackoff spaces the retries of a step whose database is away: one
// second, doubling to thirty. The zero value is ready to use.
type OutageBackoff struct{ last time.Duration }

// Next returns the wait before the next retry.
func (b *OutageBackoff) Next() time.Duration {
	switch {
	case b.last == 0:
		b.last = time.Second
	case b.last < 16*time.Second:
		b.last *= 2
	default:
		b.last = 30 * time.Second
	}
	return b.last
}

// Reset starts the sequence again after a success.
func (b *OutageBackoff) Reset() { b.last = 0 }

// pause waits and reports whether the context is still live.
func pause(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// Run drains the queue until the context cancels. A queue error never ends
// it: the worker shares a pod with the public API, so an exit would remove
// both. The error is logged and the claim retried with a growing wait.
func (d *Dispatcher) Run(ctx context.Context) error {
	var backoff OutageBackoff
	failures := 0
	idle := time.Second
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.Queue == nil || d.WorkerID == "" {
			return errors.New("jobs: dispatcher needs a queue and a worker id")
		}
		found, err := d.RunOnce(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failures++
			wait := backoff.Next()
			d.warn(ctx, "jobs.queue-unavailable", "job queue is unavailable; the worker keeps running and retries",
				slog.String("worker_id", d.WorkerID), slog.Int("failures", failures),
				slog.String("retry_in", wait.String()), slog.String("error", SafeError(err)))
			pause(ctx, wait)
			continue
		}
		backoff.Reset()
		failures = 0
		if found {
			idle = time.Second
			continue
		}
		if d.wake == nil {
			pause(ctx, time.Second)
			continue
		}
		timer := time.NewTimer(idle)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-d.wake:
			timer.Stop()
			idle = time.Second
		case <-timer.C:
			idle = nextIdle(idle)
		}
	}
}
