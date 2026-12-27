// Package local is the command of the server: a socket inside the container of
// the API (B-BR-DEF-02, -12). It works without the database and without the
// network, and it is the only place that shows an address.
package local

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

// Path is where the API of this container listens. The file is only for the
// user of the container.
func Path() string { return filepath.Join(os.TempDir(), "abastevo-defense.sock") }

const talkTime = 10 * time.Second

// Commands.
const (
	Stop    = "stop"
	Status  = "status"
	Clients = "clients"
)

// Watch is the running defence.
type Watch interface {
	Stop(ctx context.Context) (everywhere bool)
	State() (mode domain.Mode, why string, read time.Time)
}

// Server answers the command.
type Server struct {
	Watch  Watch
	Engine *domain.Engine
	Now    func() time.Time
}

// Run listens on path until ctx ends.
func (s Server) Run(ctx context.Context, path string) error {
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		_ = c.Close()
		return errors.New("defense: another process already answers the command")
	}
	_ = os.Remove(path)
	listener, err := (&net.ListenConfig{}).Listen(ctx, "unix", path)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	defer func() { _ = listener.Close() }()
	if err := os.Chmod(path, 0o600); err != nil {
		return err
	}
	for {
		c, err := listener.Accept()
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, net.ErrClosed) {
			return err
		}
		if err != nil { // no free file for a moment: the way to stop has to come back
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Second):
			}
			continue
		}
		s.talk(ctx, c) // one at a time
	}
}

func (s Server) talk(ctx context.Context, c net.Conn) {
	defer func() { _ = recover(); _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(talkTime))
	line, err := bufio.NewReader(io.LimitReader(c, 64)).ReadString('\n')
	if err != nil {
		return
	}
	switch strings.TrimSpace(line) {
	case Stop:
		if s.Watch.Stop(ctx) {
			_, _ = fmt.Fprintln(c, "stopped: this server now, and every other one within seconds")
		} else {
			_, _ = fmt.Fprintln(c, "stopped: ONLY this server, until it restarts. The database did not take the change: run the command on each server.")
		}
	case Status:
		mode, why, read := s.Watch.State()
		snap := s.Engine.Snapshot(s.Now())
		reading := "never"
		if !read.IsZero() {
			reading = read.UTC().Format(time.RFC3339)
		}
		_, _ = fmt.Fprintf(c, "mode: %s (%s)\nlast reading of the choice: %s\nopen incidents: %d\nslowed clients: %d\n", mode, why, reading, snap.OpenHere, len(snap.Holds))
	case Clients:
		_, _ = fmt.Fprintln(c, "NAME\tADDRESS\tRULE\tCOUNT\tSTATE")
		for _, a := range s.Engine.Addresses() {
			_, _ = fmt.Fprintf(c, "%s\t%s\t%s\t%d\t%s\n", a.Ref, a.Address, a.Rule, a.Count, a.State)
		}
	default:
		_, _ = fmt.Fprintln(c, "unknown command")
	}
}

// Ask sends one command and copies the answer to out.
func Ask(ctx context.Context, path, command string, out io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, talkTime)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		return errors.New("the defence of this server does not answer: it is off by configuration, or the API is not running")
	}
	defer func() { _ = c.Close() }()
	deadline, _ := ctx.Deadline()
	_ = c.SetDeadline(deadline)
	if _, err := fmt.Fprintln(c, command); err != nil {
		return err
	}
	n, err := io.Copy(out, c)
	if err == nil && n == 0 {
		err = errors.New("the defence gave no answer")
	}
	return err
}
