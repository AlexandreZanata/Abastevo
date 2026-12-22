//go:build integration

package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type reportedHandler struct{ result error }

func (reportedHandler) Kind() string                        { return "reported" }
func (reportedHandler) Version() int                        { return 1 }
func (h reportedHandler) Handle(context.Context, Job) error { return h.result }

// ends returns the fields of the job end records.
func (l *recordedLog) ends() []map[string]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]string
	for i, code := range l.codes {
		if code != "jobs.finished" {
			continue
		}
		fields := map[string]string{}
		for _, arg := range l.args[i] {
			attr := arg.(slog.Attr)
			fields[attr.Key] = attr.Value.String()
		}
		out = append(out, fields)
	}
	return out
}

// A failure was only a number of dead jobs, and a slow job was invisible.
func TestEveryJobEndIsLogged(t *testing.T) {
	const marker = "payload-marker-7731"
	d, pool := freshDispatcher(t, nil)
	for name, tc := range map[string]struct {
		handler  Handler
		payload  string
		dedupe   string
		attempts int32
		want     map[string]string
	}{
		"done":              {reportedHandler{}, "", "report-done", 3, map[string]string{"result": "done"}},
		"failed":            {reportedHandler{errors.New("source answered 503")}, "", "report-retry", 3, map[string]string{"result": "retry", "retry_in": "1s", "error": "source answered 503"}},
		"last attempt":      {reportedHandler{errors.New("GET https://source.example/a?sig=x failed for ana@example.com")}, "", "report-dead", 1, map[string]string{"result": "dead", "error": "GET [url] failed for [email]"}},
		"postponed":         {reportedHandler{Postpone(errors.New("lock is busy"), 2*time.Minute)}, "", "report-later", 3, map[string]string{"result": "postponed", "retry_in": "2m0s", "error": "lock is busy"}},
		"unknown kind":      {nil, "", "report-unknown", 1, map[string]string{"result": "dead", "error": "unknown kind: reported"}},
		"unknown version":   {reportedHandler{}, `{"version":9,"marker":"` + marker + `"}`, "report-version", 1, map[string]string{"result": "dead", "error": "unsupported payload version for reported"}},
		"scheduled success": {reportedHandler{}, "", "schedule:every-minute:2026", 3, nil},
		"scheduled failure": {reportedHandler{errors.New("sweep failed")}, "", "schedule:other-minute:2026", 3, map[string]string{"result": "retry", "retry_in": "1s", "error": "sweep failed"}},
	} {
		t.Run(name, func(t *testing.T) {
			log := &recordedLog{}
			d.Log, d.Handlers = log, map[string]Handler{}
			if tc.handler != nil {
				d.Handlers["reported"] = tc.handler
			}
			payload := tc.payload
			if payload == "" {
				payload = `{"version":1,"marker":"` + marker + `"}`
			}
			queued, err := Enqueue(t.Context(), pool, "reported", []byte(payload), tc.dedupe, tc.attempts, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			if found, err := d.RunOnce(t.Context()); !found || err != nil {
				t.Fatalf("run = %v %v", found, err)
			}
			if _, err := pool.Exec(t.Context(), "DELETE FROM job_queue"); err != nil {
				t.Fatal(err)
			}
			ends := log.ends()
			if tc.want == nil {
				if len(ends) != 0 {
					t.Fatalf("a quick scheduled run wrote %v", ends)
				}
				return
			}
			if len(ends) != 1 {
				t.Fatalf("%d records, want one", len(ends))
			}
			got := ends[0]
			if got["job_type"] != "reported" || got["job_id"] != queued.ID || got["attempt"] != "1" ||
				got["max_attempts"] != fmt.Sprint(tc.attempts) || got["duration_ms"] == "" {
				t.Errorf("record = %v", got)
			}
			for _, field := range []string{"result", "retry_in", "error"} {
				if got[field] != tc.want[field] {
					t.Errorf("%s = %q, want %q", field, got[field], tc.want[field])
				}
			}
			if strings.Contains(fmt.Sprint(got), marker) {
				t.Errorf("the record holds the payload: %v", got)
			}
		})
	}
}

func TestInterruptedJobIsLoggedAsPostponed(t *testing.T) {
	d, pool := freshDispatcher(t, nil)
	log := &recordedLog{}
	ctx, stop := context.WithCancel(context.Background())
	d.Log = log
	d.Handlers = map[string]Handler{"reported": interruptedHandler{stop}}
	if _, err := Enqueue(t.Context(), pool, "reported", []byte(`{"version":1}`), "schedule:x:1", 3, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if ends := log.ends(); len(ends) != 1 || ends[0]["result"] != "postponed" || ends[0]["retry_in"] != "" || !strings.HasPrefix(ends[0]["error"], "worker shutdown") {
		t.Fatalf("records = %v", ends)
	}
}

type interruptedHandler struct{ stop context.CancelFunc }

func (interruptedHandler) Kind() string { return "reported" }
func (interruptedHandler) Version() int { return 1 }
func (h interruptedHandler) Handle(ctx context.Context, _ Job) error {
	h.stop()
	return ctx.Err()
}
