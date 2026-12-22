//go:build integration

package jobs

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// recordedLog keeps the codes of the records a dispatcher wrote.
type recordedLog struct {
	mu    sync.Mutex
	codes []string
	args  [][]any
}

func (l *recordedLog) add(code string, args []any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.codes, l.args = append(l.codes, code), append(l.args, args)
}
func (l *recordedLog) Info(_ context.Context, code, _ string, args ...any) { l.add(code, args) }
func (l *recordedLog) Warn(_ context.Context, code, _ string, args ...any) { l.add(code, args) }
func (l *recordedLog) count(code string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, have := range l.codes {
		if have == code {
			n++
		}
	}
	return n
}

// stolenLease lets another worker claim the job while the handler runs.
type stolenLease struct {
	pool *pgxpool.Pool
	err  error
}

func (stolenLease) Kind() string { return "stolen" }
func (stolenLease) Version() int { return 1 }
func (h stolenLease) Handle(ctx context.Context, job Job) error {
	if _, err := h.pool.Exec(ctx, `UPDATE job_queue SET lease_token = lease_token + 1, worker_id = 'other' WHERE id = $1`, job.ID); err != nil {
		return err
	}
	return h.err
}

func TestSupersededLeaseIsLoggedAndKeepsTheNewOwner(t *testing.T) {
	d, pool := freshDispatcher(t, nil)
	for name, result := range map[string]error{"completed": nil, "failed": errors.New("late failure")} {
		log := &recordedLog{}
		d.Log, d.Handlers = log, map[string]Handler{"stolen": stolenLease{pool: pool, err: result}}
		enqueueRaw(t, pool, "stolen", `{"version":1}`, name)
		if found, err := d.RunOnce(context.Background()); !found || err != nil {
			t.Fatalf("%s: found=%v err=%v, want the stale lease tolerated", name, found, err)
		}
		if log.count("jobs.lease-superseded") != 1 {
			t.Errorf("%s: records = %v", name, log.codes)
		}
		var status, worker string
		if err := pool.QueryRow(context.Background(), `SELECT status, worker_id FROM job_queue WHERE dedupe_key = $1`, name).Scan(&status, &worker); err != nil {
			t.Fatal(err)
		}
		if status != "leased" || worker != "other" {
			t.Errorf("%s: stale outcome overwrote the owner: %s/%s", name, status, worker)
		}
	}
}

func TestFailureTextThatPostgresRefusesStillEndsTheAttempt(t *testing.T) {
	var calls int
	d, pool := freshDispatcher(t, map[string]Handler{
		"raw": scriptHandler{kind: "raw", version: 1, calls: &calls, fail: errors.New("bad bytes \x00 \xff\xfe end")},
	})
	enqueueRaw(t, pool, "raw", `{"version":1}`, "raw")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if found, err := d.RunOnce(ctx); !found || err != nil {
		t.Fatal(found, err)
	}
	var status, reason string
	if err := pool.QueryRow(context.Background(), `SELECT status, last_error FROM job_queue WHERE dedupe_key='raw'`).Scan(&status, &reason); err != nil {
		t.Fatal(err)
	}
	if status != "dead" || !strings.HasPrefix(reason, "bad bytes") || !strings.HasSuffix(reason, "end") {
		t.Fatalf("status=%s reason=%q", status, reason)
	}
}
