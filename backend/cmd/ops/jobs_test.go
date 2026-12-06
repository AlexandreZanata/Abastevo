package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const (
	deadA = "a77a1bb3-fa13-47df-b7df-b87d1fb66bde"
	deadB = "B8C29CAF-2A3F-4958-9FE2-9C1EFDEB7154"
)

type fakeDeadStore struct {
	rows  []platformjobs.DeadJob
	acks  map[string]error
	calls []string
}

func (f *fakeDeadStore) ListDead(_ context.Context, limit int32) ([]platformjobs.DeadJob, error) {
	if int(limit) < len(f.rows) {
		return f.rows[:limit], nil
	}
	return f.rows, nil
}

func (f *fakeDeadStore) AcknowledgeDead(_ context.Context, id, reason, operator string) error {
	f.calls = append(f.calls, id+"|"+reason+"|"+operator)
	return f.acks[id]
}

func getenvOperator(key string) string {
	if key == "ANPFUEL_OPERATOR_ID" {
		return "ops-env"
	}
	return ""
}

func TestParseAckDeadArgs(t *testing.T) {
	a, err := parseAckDeadArgs([]string{"--reason", " summary, never a station file ", deadA, deadB, deadA}, getenvOperator)
	if err != nil {
		t.Fatalf("parse = %v", err)
	}
	if a.reason != "summary, never a station file" || a.operator != "ops-env" {
		t.Errorf("args = %+v", a)
	}
	if len(a.ids) != 2 || a.ids[1] != strings.ToLower(deadB) {
		t.Errorf("ids = %v, want two lower-cased unique ids", a.ids)
	}
	for name, args := range map[string][]string{
		"no reason":    {deadA},
		"short reason": {"--reason", " x ", deadA},
		"no ids":       {"--reason", "reviewed"},
		"bad id":       {"--reason", "reviewed", "drop table"},
	} {
		if _, err := parseAckDeadArgs(args, getenvOperator); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := parseAckDeadArgs([]string{"--reason", "reviewed", deadA}, getenvNone); err == nil {
		t.Error("anonymous acknowledgement accepted")
	}
}

func TestParseDeadListArgs(t *testing.T) {
	if limit, err := parseDeadListArgs(nil); err != nil || limit != defaultDeadListLimit {
		t.Errorf("default limit = %d, %v", limit, err)
	}
	for _, args := range [][]string{{"--limit", "0"}, {"--limit", "1001"}, {"extra"}} {
		if _, err := parseDeadListArgs(args); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
	if err := run([]string{"jobs", "purge"}, getenvNone); err == nil {
		t.Error("unknown jobs command accepted")
	}
}

func TestAcknowledgeDeadJobsConvergesAndReportsNotDead(t *testing.T) {
	notDead := "4f0c0d43-9a43-4a3b-9b8e-2b7c1d1e0f00"
	store := &fakeDeadStore{acks: map[string]error{
		deadB:   platformjobs.ErrAlreadyAcknowledged,
		notDead: platformjobs.ErrNotDead,
	}}
	var out bytes.Buffer
	err := acknowledgeDeadJobs(context.Background(), &out, store, ackDeadArgs{
		reason: "reviewed", operator: "ops-a", ids: []string{deadA, deadB, notDead},
	})
	if err == nil || !strings.Contains(err.Error(), "1 of 3") {
		t.Errorf("err = %v, want one of three not acknowledged", err)
	}
	want := "acknowledged " + deadA + "\nalready acknowledged " + deadB + "\nnot dead " + notDead + "\n"
	if out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
	if len(store.calls) != 3 || store.calls[0] != deadA+"|reviewed|ops-a" {
		t.Errorf("calls = %v", store.calls)
	}

	broken := &fakeDeadStore{acks: map[string]error{deadA: errors.New("connection reset")}}
	if err := acknowledgeDeadJobs(context.Background(), &out, broken, ackDeadArgs{
		reason: "reviewed", operator: "ops-a", ids: []string{deadA, deadB},
	}); err == nil || len(broken.calls) != 1 {
		t.Errorf("database error = %v after %d calls, want a stop at the first", err, len(broken.calls))
	}
}

func TestPrintDeadJobsFlattensErrors(t *testing.T) {
	store := &fakeDeadStore{rows: []platformjobs.DeadJob{{
		ID: deadA, Kind: "anp-import", Attempts: 3,
		LastError: "anp: essential columns\nnot found:\t" + strings.Repeat("x", 300),
		CreatedAt: time.Date(2026, 10, 26, 16, 43, 0, 0, time.UTC),
	}}}
	var out bytes.Buffer
	if err := printDeadJobs(context.Background(), &out, store, 5); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("lines = %q", lines)
	}
	cols := strings.Split(lines[1], "\t")
	if len(cols) != 5 || cols[3] != "2026-10-26T16:43:00Z" {
		t.Errorf("row = %q", lines[1])
	}
	if !strings.HasPrefix(cols[4], "anp: essential columns not found: xxx") || len([]rune(cols[4])) != deadErrorWidth {
		t.Errorf("error column = %q (%d runes)", cols[4], len([]rune(cols[4])))
	}
}
