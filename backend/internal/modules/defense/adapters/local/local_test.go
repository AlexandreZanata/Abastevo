package local

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/defensetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

type watch struct{ everywhere, stopped bool }

func (w *watch) Stop(context.Context) bool { w.stopped = true; return w.everywhere }
func (w *watch) State() (domain.Mode, string, time.Time) {
	return domain.Act, "chosen", time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
}

func serve(t *testing.T, w *watch) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s")
	engine := defensetest.Engine(t, time.Now(), domain.Act)
	for range defensetest.Flood {
		engine.Record(time.Now(), domain.Event{Client: domain.Exemptions{}.Client("203.0.113.9"), Region: "SP", Signals: domain.Read})
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- Server{Watch: w, Engine: engine, Now: time.Now}.Run(ctx, path) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-ended:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("the socket stays open")
		}
	})
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if info, err := os.Stat(path); err == nil && info.Mode().Perm() == 0o600 {
			return path
		}
		if time.Now().After(deadline) {
			t.Fatal("no private socket")
		}
	}
}

func ask(t *testing.T, path, command string) string {
	t.Helper()
	var out strings.Builder
	if err := Ask(context.Background(), path, command, &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestCommands(t *testing.T) {
	w := &watch{everywhere: true}
	path := serve(t, w)
	if got := ask(t, path, Status); !strings.Contains(got, "mode: act (chosen)") || !strings.Contains(got, "slowed clients: 1") || strings.Contains(got, "203.0") {
		t.Errorf("status: %s", got)
	}
	if got := ask(t, path, Clients); !strings.Contains(got, "\t203.0.113.9/32\tflood\t600\tslowed") {
		t.Errorf("clients: %s", got)
	}
	if got := ask(t, path, "resume"); !strings.Contains(got, "unknown command") || w.stopped {
		t.Errorf("resume: %s", got)
	}
	if got := ask(t, path, Stop); !w.stopped || !strings.Contains(got, "every other one") {
		t.Errorf("stop: %s", got)
	}
	w.everywhere = false
	if got := ask(t, path, Stop); !strings.Contains(got, "ONLY this server") {
		t.Errorf("stop without a database: %s", got)
	}
}

func TestASecondProcessDoesNotTakeTheSocket(t *testing.T) {
	path := serve(t, &watch{})
	if err := (Server{Watch: &watch{}, Now: time.Now}).Run(context.Background(), path); err == nil {
		t.Fatal("two processes answer")
	}
	ask(t, path, Status)
}

func TestNoAnswerIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s")
	if err := Ask(context.Background(), path, Stop, &strings.Builder{}); err == nil {
		t.Fatal("a command without a server looked good")
	}
	// The file of a process that died does not stop the next one.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := (Server{Watch: &watch{}, Now: time.Now}).Run(ctx, path); err != nil {
		t.Fatal(err)
	}
}
