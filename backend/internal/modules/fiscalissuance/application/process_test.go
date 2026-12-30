package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

const processOrg = "7b0e2a54-0000-4000-8000-000000000021"

type memoryJournal struct {
	jobs  []string
	pages []string
	due   error
	step  func(context.Context, ProcessJob) (dispatch.State, error)
	wait  map[string]bool
}

func (*memoryJournal) Family() string { return "MEMORY" }
func (m *memoryJournal) Due(_ context.Context, after string, limit int) (out []ProcessJob, err error) {
	m.pages = append(m.pages, after)
	org, _ := kernel.ParseOrgID(processOrg)
	scope, _ := kernel.NewOrgScope(org)
	for _, id := range m.jobs {
		if id > after && len(out) < limit {
			out = append(out, ProcessJob{Principal: Principal{Scope: scope}, OperationID: id, Stage: dispatch.Reserved, Ready: !m.wait[id]})
		}
	}
	return out, m.due
}
func (m *memoryJournal) Step(ctx context.Context, j ProcessJob) (dispatch.State, error) {
	return m.step(ctx, j)
}

type memoryLeases map[string]bool

func (l memoryLeases) Take(_ context.Context, name string) (func(), bool, error) {
	if l[name] {
		return nil, false, nil
	}
	l[name] = true
	return func() { delete(l, name) }, true, nil
}

func newProcess(j *memoryJournal, log *bytes.Buffer) *Process {
	return &Process{Journals: []ProcessJournal{j}, Leases: memoryLeases{}, Log: slog.New(slog.NewTextHandler(log, nil)),
		Poll: time.Second, Batch: 2, StepTimeout: 5 * time.Second}
}

// B-BR-FIS-241. One broken attempt neither stops nor hides the others, the
// page is bounded and a lease that somebody holds is not work.
func TestProcessVisitsEveryJobOnce(t *testing.T) {
	var log bytes.Buffer
	var stepped []string
	j := &memoryJournal{jobs: []string{"a", "b", "c", "d", "e", "f"}, wait: map[string]bool{"e": true}}
	j.step = func(_ context.Context, job ProcessJob) (dispatch.State, error) {
		stepped = append(stepped, job.OperationID)
		switch job.OperationID {
		case "a":
			return "", errors.New("private detail 123")
		case "b":
			return "", ErrLegalDenied
		case "c":
			return dispatch.Review, nil
		}
		return dispatch.Matched, nil
	}
	p := newProcess(j, &log)
	p.Leases = memoryLeases{"MEMORY:" + processOrg + ":f": true}
	got, err := p.Once(t.Context())
	want := ProcessCounts{Seen: 6, Waiting: 1, Busy: 1, Stepped: 2, Refused: 1, Failed: 1, Matched: 1, Review: 1}
	if err != nil || got["MEMORY"] != want || strings.Join(stepped, "") != "abcd" || strings.Join(j.pages, ",") != ",b,d,f" {
		t.Fatal(got, stepped, j.pages, err)
	}
	if text := log.String(); strings.Contains(text, "private") || strings.Contains(text, processOrg) || !strings.Contains(text, "review=1") {
		t.Fatal("log holds more than counts", text)
	}
}

// B-BR-FIS-241. A stop signal waits for the step in progress and starts no
// other one.
func TestProcessStopsAfterCurrentStep(t *testing.T) {
	var log bytes.Buffer
	ctx, stop := context.WithCancel(t.Context())
	steps := 0
	j := &memoryJournal{jobs: []string{"a", "b"}}
	j.step = func(work context.Context, _ ProcessJob) (dispatch.State, error) {
		steps++
		stop()
		if work.Err() != nil {
			t.Error("the current step lost its context")
		}
		if _, bounded := work.Deadline(); !bounded {
			t.Error("step without a deadline")
		}
		return dispatch.Matched, nil
	}
	if err := newProcess(j, &log).Run(ctx); err != nil || steps != 1 || !strings.Contains(log.String(), "stopped") {
		t.Fatal(err, steps, log.String())
	}
}

func TestProcessLogsOnlyChanges(t *testing.T) {
	var log bytes.Buffer
	j := &memoryJournal{jobs: []string{"a"}, step: func(context.Context, ProcessJob) (dispatch.State, error) { return "", errors.New("x") }}
	p := newProcess(j, &log)
	last := p.round(t.Context(), nil)
	for range 5 {
		last = p.round(t.Context(), last)
	}
	if n := strings.Count(log.String(), "\n"); n != 1 {
		t.Fatal("unchanged counts were repeated", n)
	}
	j.due = errors.New("private detail")
	if got := p.round(t.Context(), last)["MEMORY"]; got != (ProcessCounts{Failed: 1}) || strings.Contains(log.String(), "private") {
		t.Fatal("unreadable journal", got)
	}
}

func TestProcessRefusesUnboundedSettings(t *testing.T) {
	var log bytes.Buffer
	for i, change := range []func(*Process){
		func(p *Process) { p.Leases = nil }, func(p *Process) { p.Log = nil }, func(p *Process) { p.Journals = nil },
		func(p *Process) { p.Poll = 0 }, func(p *Process) { p.Poll = time.Hour }, func(p *Process) { p.Batch = 0 },
		func(p *Process) { p.Batch = 101 }, func(p *Process) { p.StepTimeout = 0 }, func(p *Process) { p.StepTimeout = time.Hour },
		func(p *Process) { p.Journals = append(p.Journals, p.Journals[0]) },
	} {
		p := newProcess(&memoryJournal{}, &log)
		change(p)
		if err := p.Run(t.Context()); !errors.Is(err, ErrInvalid) {
			t.Error(fmt.Sprint("setting ", i, " accepted"))
		}
	}
}
