package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// Dispatcher claims jobs and runs their registered handlers. Unknown kinds
// and version mismatches fail toward DEAD with a reason; handler errors
// retry with backoff until the cap, then park. Cancellation stops between
// jobs; in-flight handlers observe the context.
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
	handler, ok := d.Handlers[job.Kind]
	if !ok {
		if _, ferr := d.Queue.Fail(ctx, job.ID, job.LeaseToken, 0, "unknown kind: "+job.Kind); ferr != nil {
			return true, ferr
		}
		return true, nil
	}
	var envelope struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(job.Payload, &envelope); err != nil || envelope.Version != handler.Version() {
		if _, ferr := d.Queue.Fail(ctx, job.ID, job.LeaseToken, 0,
			fmt.Sprintf("unsupported payload version for %s", job.Kind)); ferr != nil {
			return true, ferr
		}
		return true, nil
	}
	handlerErr := handler.Handle(ctx, job)
	// Signal cancellation stops claims and handlers, but cannot cancel the
	// fenced acknowledgment of an effect already completed or interrupted.
	ackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if handlerErr != nil {
		delay := d.retryDelay()
		if backoff, ok := handler.(Backoff); ok {
			if own := backoff.RetryDelay(job.Attempts); own > 0 {
				delay = own
			}
		}
		if _, ferr := d.Queue.Fail(ackCtx, job.ID, job.LeaseToken, delay, handlerErr.Error()); ferr != nil {
			return true, ferr
		}
		return true, nil
	}
	if err := d.Queue.Complete(ackCtx, job.ID, job.LeaseToken); err != nil {
		return true, err
	}
	return true, nil
}

// Run drains the queue until the context cancels.
func (d *Dispatcher) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		found, err := d.RunOnce(ctx)
		if err != nil {
			return err
		}
		if !found {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
	}
}
