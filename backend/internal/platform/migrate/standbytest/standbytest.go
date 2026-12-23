// Package standbytest gives integration tests a primary database with a real
// physical standby. It is for tests only and needs docker.
package standbytest

import (
	"context"
	"crypto/rand"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// image is the one that serves in every environment (infra/).
const image = "postgis/postgis:18-3.6@sha256:60f6ad1d21ea86a67d47780b9a0d1e1d200500f62b19293fa834d0dea80b8677"

// standbyPort is the port of the standby inside the container.
const standbyPort = "5433"

// Pair is one container that runs both servers on loopback ports.
type Pair struct {
	// Primary and Standby are superuser DSNs of the same database.
	Primary, Standby string

	container string
}

// Start runs a primary and copies it to a standby that follows it. The data
// stay in the memory of the container, which ends with the test.
func Start(t testing.TB) *Pair {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	secret := rand.Text()
	out, err := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "--memory", "1536m", "--cpus", "4", "--shm-size", "256m",
		"-p", "127.0.0.1::5432", "-p", "127.0.0.1::"+standbyPort, "--tmpfs", "/var/lib/postgresql:rw,size=1200m,mode=0777",
		"-e", "POSTGRES_PASSWORD="+secret, image).Output()
	if err != nil {
		t.Fatalf("start the database pair: %v", err)
	}
	p := &Pair{container: strings.TrimSpace(string(out))}
	t.Cleanup(func() {
		stop, release := context.WithTimeout(context.Background(), 30*time.Second)
		defer release()
		if err := exec.CommandContext(stop, "docker", "rm", "-f", p.container).Run(); err != nil {
			t.Errorf("stop the database pair: %v", err)
		}
	})
	p.Primary, p.Standby = p.dsn(t, secret, "5432"), p.dsn(t, secret, standbyPort)
	// The image starts the server twice; only the second time on the network.
	p.await(t, p.Primary, `SELECT NOT pg_is_in_recovery()`)
	p.command(t, "pg_basebackup -h 127.0.0.1 -U postgres -D /var/lib/postgresql/standby -R -X stream -c fast"+
		" && pg_ctl -D /var/lib/postgresql/standby -o '-p "+standbyPort+"' -l /tmp/standby.log -w start")
	p.await(t, p.Standby, `SELECT pg_is_in_recovery()`)
	return p
}

func (p *Pair) dsn(t testing.TB, secret, port string) string {
	t.Helper()
	address, err := exec.Command("docker", "port", p.container, port).Output()
	if err != nil {
		t.Fatalf("port of the database pair: %v", err)
	}
	first, _, _ := strings.Cut(strings.TrimSpace(string(address)), "\n")
	return fmt.Sprintf("postgres://postgres:%s@%s/postgres?sslmode=disable", secret, first)
}

// command runs a shell command as the owner of the databases.
func (p *Pair) command(t testing.TB, line string) {
	t.Helper()
	if out, err := exec.Command("docker", "exec", "-u", "postgres", p.container, "sh", "-c", line).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v: %s", line, err, out)
	}
}

// await repeats a question until the server at dsn answers true.
func (p *Pair) await(t testing.TB, dsn, question string, args ...any) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		yes, err := ask(t.Context(), dsn, question, args...)
		if yes {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s is still not true: %v", question, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func ask(ctx context.Context, dsn, question string, args ...any) (yes bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return false, err
	}
	defer conn.Close(context.Background())
	err = conn.QueryRow(ctx, question, args...).Scan(&yes)
	return yes, err
}

func (p *Pair) exec(t testing.TB, dsn, statement string) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(t.Context(), statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

// CatchUp waits until the standby shows everything the primary has committed.
func (p *Pair) CatchUp(t testing.TB) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), p.Primary)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	var position string
	if err := conn.QueryRow(t.Context(), "SELECT pg_current_wal_insert_lsn()::text").Scan(&position); err != nil {
		t.Fatal(err)
	}
	p.await(t, p.Standby, "SELECT pg_last_wal_replay_lsn() >= $1::text::pg_lsn", position)
}

// Pause stops the replay: the standby receives changes and does not show them.
func (p *Pair) Pause(t testing.TB) {
	t.Helper()
	p.exec(t, p.Standby, "SELECT pg_wal_replay_pause()")
	p.await(t, p.Standby, "SELECT pg_get_wal_replay_pause_state() = 'paused'")
}

// Resume continues a paused replay.
func (p *Pair) Resume(t testing.TB) {
	t.Helper()
	p.exec(t, p.Standby, "SELECT pg_wal_replay_resume()")
}

// RestartStandby cuts every connection of the standby.
func (p *Pair) RestartStandby(t testing.TB) {
	t.Helper()
	p.command(t, "pg_ctl -D /var/lib/postgresql/standby -o '-p "+standbyPort+"' -l /tmp/standby.log -m fast -w restart")
	p.await(t, p.Standby, `SELECT pg_is_in_recovery()`)
}

// Promote makes the standby a primary of its own.
func (p *Pair) Promote(t testing.TB) {
	t.Helper()
	p.exec(t, p.Standby, "SELECT pg_promote(true, 30)")
	p.await(t, p.Standby, "SELECT NOT pg_is_in_recovery()")
}
