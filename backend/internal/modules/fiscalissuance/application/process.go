package application

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

// ProcessJob is one open attempt of a journal. Principal is the person who
// reserved it.
type ProcessJob struct {
	Principal   Principal
	OperationID string
	Stage       dispatch.State
	Ready       bool
}

// ProcessJournal is one durable journal under the operator process
// (B-BR-FIS-241). NF-e and DPS implement it. A journal for another model or
// for events is one more implementation, without a change to the process.
type ProcessJournal interface {
	// Family names the journal in leases and logs: a short constant.
	Family() string
	// Due lists open attempts after a cursor, in identity order.
	Due(ctx context.Context, after string, limit int) ([]ProcessJob, error)
	// Step commits at most one intent and its observation. It must read the
	// stage again and must never send an attempt for the second time.
	Step(context.Context, ProcessJob) (dispatch.State, error)
}

// Leases gives one holder at a time the right to step a job. A lease that is
// lost can only waste work: the journal revision still fences every write.
type Leases interface {
	Take(ctx context.Context, name string) (release func(), taken bool, err error)
}

// ProcessCounts is everything that the process may say about its work.
type ProcessCounts struct {
	Seen, Waiting, Busy, Stepped, Refused, Failed int
	Matched, Rejected, Uncertain, Review          int
}

func (c ProcessCounts) attributes() []any {
	return []any{"seen", c.Seen, "waiting", c.Waiting, "busy", c.Busy, "stepped", c.Stepped, "refused", c.Refused, "failed", c.Failed,
		"matched", c.Matched, "rejected", c.Rejected, "uncertain", c.Uncertain, "review", c.Review}
}

const (
	minProcessPoll  = time.Second
	maxProcessPoll  = 5 * time.Minute
	maxProcessBatch = 100
)

// Process polls its journals and takes one step per ready job and round.
type Process struct {
	Journals []ProcessJournal
	Leases   Leases
	Log      *slog.Logger
	Poll     time.Duration
	Batch    int
	// StepTimeout bounds one step, also while the process stops.
	StepTimeout time.Duration
	cursors     map[string]string
}

func (r *Process) valid() bool {
	if r == nil || r.Leases == nil || r.Log == nil || len(r.Journals) == 0 || r.Poll < minProcessPoll || r.Poll > maxProcessPoll ||
		r.Batch < 1 || r.Batch > maxProcessBatch || r.StepTimeout < time.Second || r.StepTimeout > time.Minute {
		return false
	}
	names := map[string]bool{}
	for _, j := range r.Journals {
		if j == nil || j.Family() == "" || names[j.Family()] {
			return false
		}
		names[j.Family()] = true
	}
	return true
}

// Run works until ctx ends. A step that began is allowed to finish, so a
// normal stop never leaves a submission without its observation.
func (r *Process) Run(ctx context.Context) error {
	if !r.valid() {
		return ErrInvalid
	}
	var quiet map[string]ProcessCounts
	for ctx.Err() == nil {
		quiet = r.round(ctx, quiet)
		select {
		case <-ctx.Done():
		case <-time.After(r.Poll):
		}
	}
	r.Log.Info("fiscal process stopped")
	return nil
}

// Once visits every open job one time.
func (r *Process) Once(ctx context.Context) (map[string]ProcessCounts, error) {
	if !r.valid() {
		return nil, ErrInvalid
	}
	total := map[string]ProcessCounts{}
	for ctx.Err() == nil {
		for family, c := range r.round(ctx, nil) {
			total[family] = total[family].add(c)
		}
		open := false
		for _, cursor := range r.cursors {
			open = open || cursor != ""
		}
		if !open {
			break
		}
	}
	return total, nil
}

func (c ProcessCounts) add(o ProcessCounts) ProcessCounts {
	c.Seen, c.Waiting, c.Busy = c.Seen+o.Seen, c.Waiting+o.Waiting, c.Busy+o.Busy
	c.Stepped, c.Refused, c.Failed = c.Stepped+o.Stepped, c.Refused+o.Refused, c.Failed+o.Failed
	c.Matched, c.Rejected, c.Uncertain, c.Review = c.Matched+o.Matched, c.Rejected+o.Rejected, c.Uncertain+o.Uncertain, c.Review+o.Review
	return c
}

// round reads one page per journal. The log repeats a line only when its
// counts changed, so an idle or stuck process stays quiet.
func (r *Process) round(ctx context.Context, previous map[string]ProcessCounts) map[string]ProcessCounts {
	if r.cursors == nil {
		r.cursors = map[string]string{}
	}
	all := make(map[string]ProcessCounts, len(r.Journals))
	for _, j := range r.Journals {
		family := j.Family()
		counts := r.page(ctx, j)
		all[family] = counts
		if counts != previous[family] || counts.Stepped > 0 {
			r.Log.Info("fiscal process", append([]any{"family", family}, counts.attributes()...)...)
		}
	}
	return all
}

func (r *Process) page(ctx context.Context, j ProcessJournal) (c ProcessCounts) {
	family := j.Family()
	if ctx.Err() != nil {
		return c
	}
	read, cancel := context.WithTimeout(ctx, r.StepTimeout)
	jobs, err := j.Due(read, r.cursors[family], r.Batch)
	cancel()
	if err != nil {
		// Neither the error nor its text is safe to log.
		r.cursors[family] = ""
		if ctx.Err() == nil {
			c.Failed++
		}
		return c
	}
	r.cursors[family] = ""
	for i, job := range jobs {
		if ctx.Err() != nil {
			return c
		}
		c.Seen++
		r.step(ctx, j, job, &c)
		if i == len(jobs)-1 && len(jobs) >= r.Batch {
			r.cursors[family] = job.OperationID
		}
	}
	return c
}

func (r *Process) step(ctx context.Context, j ProcessJournal, job ProcessJob, c *ProcessCounts) {
	if !job.Ready {
		c.Waiting++
		return
	}
	// A stop signal ends the loop, not this step.
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.StepTimeout)
	defer cancel()
	release, taken, err := r.Leases.Take(work, j.Family()+":"+job.Principal.Scope.OrgID().String()+":"+job.OperationID)
	if err != nil {
		c.Failed++
		return
	}
	if !taken {
		c.Busy++
		return
	}
	defer release()
	stage, err := j.Step(work, job)
	switch {
	case errors.Is(err, ErrConflict):
		c.Busy++
		return
	case errors.Is(err, ErrLegalDenied), errors.Is(err, ErrForbidden):
		c.Refused++
		return
	case err != nil:
		c.Failed++
		return
	}
	c.Stepped++
	switch stage {
	case dispatch.Matched:
		c.Matched++
	case dispatch.Rejected:
		c.Rejected++
	case dispatch.Uncertain:
		c.Uncertain++
	case dispatch.Review:
		c.Review++
	}
}
