// Command e2e runs the product journeys of internal/e2e against an API and a
// worker that somebody else starts, for example the images of a release on a
// test machine.
//
// It seeds a freshly migrated database of its own, starts the simulated
// providers and writes stack.env. Start the API and the worker with those
// values, plus their database login and listening address; the command waits for
// them, runs every journey and ends with status 1 if one fails. The production
// hosts are refused, and nothing is written to an API that reads another
// database.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/e2e"
)

const usage = `Settings (required unless a default is given):
  E2E_API                     address of the API under test, http://127.0.0.1:8080
  E2E_DATABASE_URL            owner login of its freshly migrated, disposable database
  E2E_DIR                     directory for stack.env and the key files; the API and the worker run as this user
  E2E_STORAGE_ENDPOINT, E2E_STORAGE_BUCKET, E2E_STORAGE_REGION, E2E_STORAGE_ACCESS_KEY_ID, E2E_STORAGE_SECRET_ACCESS_KEY
                              disposable S3 storage, as this command reaches it
  E2E_HOST                    canonical host of the API (test.invalid)
  E2E_PROXIES                 networks from which the API sees this command (127.0.0.1/32)
  E2E_LISTEN, E2E_ADVERTISE   where the simulators listen (127.0.0.1) and the name that the API uses for them (localhost)
  E2E_PORTS                   their three ports: proxy, side service, mail (0,0,0: any)
  E2E_CONTRACT                commercial OpenAPI document (../contracts/openapi/commercial-v1.yaml)
  E2E_WAIT                    how long to wait for the API (5m)`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type settings struct {
	api, database, dir, contract string
	wait                         time.Duration
	stack                        e2e.StackOptions
}

// read refuses a production address before anything is opened or written.
func read(getenv func(string) string) (settings, error) {
	var missing []string
	need := func(name string) string {
		value := strings.TrimSpace(getenv(name))
		if value == "" {
			missing = append(missing, name)
		}
		return value
	}
	or := func(name, fallback string) string {
		if value := strings.TrimSpace(getenv(name)); value != "" {
			return value
		}
		return fallback
	}
	s := settings{api: strings.TrimRight(need("E2E_API"), "/"), database: need("E2E_DATABASE_URL"), dir: need("E2E_DIR"),
		contract: or("E2E_CONTRACT", filepath.Join("..", "contracts", "openapi", "commercial-v1.yaml"))}
	s.stack = e2e.StackOptions{
		ProviderOptions: e2e.ProviderOptions{Listen: getenv("E2E_LISTEN"), Advertise: getenv("E2E_ADVERTISE"),
			Storage: need("E2E_STORAGE_ENDPOINT"), Bucket: need("E2E_STORAGE_BUCKET")},
		Host: getenv("E2E_HOST"), Proxies: getenv("E2E_PROXIES"),
		StorageRegion: need("E2E_STORAGE_REGION"), StorageAccess: need("E2E_STORAGE_ACCESS_KEY_ID"), StorageSecret: need("E2E_STORAGE_SECRET_ACCESS_KEY"),
	}
	if len(missing) > 0 {
		return settings{}, fmt.Errorf("missing %s\n\n%s", strings.Join(missing, ", "), usage)
	}
	if err := e2e.CheckAddress(s.api); err != nil {
		return settings{}, fmt.Errorf("E2E_API: %w", err)
	}
	if s.stack.Host != "" {
		if err := e2e.CheckHost(s.stack.Host); err != nil {
			return settings{}, fmt.Errorf("E2E_HOST: %w", err)
		}
	}
	database, err := pgxpool.ParseConfig(s.database)
	if err != nil {
		return settings{}, errors.New("E2E_DATABASE_URL is not a PostgreSQL address")
	}
	if !strings.HasPrefix(database.ConnConfig.Host, "/") {
		if err := e2e.CheckHost(database.ConnConfig.Host); err != nil {
			return settings{}, fmt.Errorf("E2E_DATABASE_URL: %w", err)
		}
	}
	ports := strings.Split(or("E2E_PORTS", "0,0,0"), ",")
	if len(ports) != len(s.stack.Ports) {
		return settings{}, errors.New("E2E_PORTS needs three ports")
	}
	for i, raw := range ports {
		port, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 16)
		if err != nil {
			return settings{}, fmt.Errorf("E2E_PORTS: %q is not a port", raw)
		}
		s.stack.Ports[i] = int(port)
	}
	if s.wait, err = time.ParseDuration(or("E2E_WAIT", "5m")); err != nil {
		return settings{}, fmt.Errorf("E2E_WAIT: %w", err)
	}
	return s, nil
}

func run(ctx context.Context, getenv func(string) string, out io.Writer) error {
	s, err := read(getenv)
	if err != nil {
		return err
	}
	contract, err := e2e.LoadContract(s.contract)
	if err != nil {
		return fmt.Errorf("E2E_CONTRACT: %w", err)
	}
	pool, err := pgxpool.New(ctx, s.database)
	if err != nil {
		return errors.New("E2E_DATABASE_URL: no connection")
	}
	defer pool.Close()
	operator := e2e.Operator{Pool: pool}
	if err := operator.Seed(ctx); err != nil {
		return fmt.Errorf("seed the database: %w", err)
	}
	dir, err := filepath.Abs(s.dir)
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	stack, err := e2e.NewStack(ctx, dir, s.stack)
	if err != nil {
		return err
	}
	env := stack.Env()
	slices.Sort(env)
	path := filepath.Join(dir, "stack.env")
	if err := os.WriteFile(path, []byte(strings.Join(env, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(out, "start the API and the worker with %s; waiting for %s\n", path, s.api)

	target := &e2e.Target{API: s.api, Stack: stack, Operator: operator, Contract: contract}
	wait, cancel := context.WithTimeout(ctx, s.wait)
	defer cancel()
	if err := target.WaitReady(wait); err != nil {
		return err
	}
	var failed []string
	for _, journey := range e2e.Journeys() {
		if !e2e.Run(ctx, out, journey.Name, func(t e2e.T) { journey.Run(t, target) }) {
			failed = append(failed, journey.Name)
		}
	}
	if !e2e.Run(ctx, out, "isolation", func(t e2e.T) { stack.Provider.CheckIsolation(t) }) {
		failed = append(failed, "isolation")
	}
	fmt.Fprintf(out, "not checked here: %d check(s) that need this command to stop the API; go test ./cmd/api runs them\n", len(target.AfterStop))
	if len(failed) > 0 {
		return fmt.Errorf("failed: %s", strings.Join(failed, ", "))
	}
	return nil
}
