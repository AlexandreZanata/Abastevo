// Package e2e holds one end-to-end journey per Abastevo product. A journey
// talks to the real API over HTTP as a customer, a visitor or an employee
// does, and checks the values of the answers. Providers (Stripe, Google, Play,
// FCM, AdMob, SMTP) are simulated by Provider, so a run reaches nothing outside
// the machine.
//
// Two runners share the journeys: the process test in cmd/api, and cmd/e2e,
// which takes its addresses from E2E_* values.
package e2e

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// T is the part of testing.TB that a journey uses, so a journey also runs
// outside `go test`. Fatalf must not return.
type T interface {
	Helper()
	Logf(format string, args ...any)
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
	Cleanup(func())
	Context() context.Context
}

// Target is one running stack: an API and a worker started with Stack.Env.
type Target struct {
	// API is the address that receives the requests, without a final slash.
	API string
	// Stack holds the secrets and the simulators that the API was started with.
	Stack *Stack
	// Operator does what an operator does beside the API.
	Operator Operator
	// Contract checks answers of the commercial API.
	Contract *Contract
	// AfterStop holds the checks of the journeys that need the API to stop. The
	// runner that owns the API calls them once it has.
	AfterStop []func(T)
}

// Journey is one product used from start to end.
type Journey struct {
	Name string
	Run  func(T, *Target)
}

// Journeys lists every product journey. They share one stack and run in this
// order; each one makes its own accounts.
func Journeys() []Journey {
	return []Journey{
		{"commercial API", commercialAPI},
		{"Revendas", revendas},
		{"Pauta", pauta},
		{"e-mail account", emailAccount},
		{"key account", keyAccount},
		{"forum", forum},
		{"rewarded ads", rewardedAds},
		{"Abastevo Coins", abastevoCoins},
		{"Play subscription", playPremium},
		{"Google account", googleAccount},
		{"Empresas export", companyExport},
		{"back office", backoffice},
		{"roads and map", roadsAndMap},
		{"notices", notices},
	}
}

// WaitReady waits until the API is ready and answers from the seeded database.
// An address with other data is not the stack of this run, so nothing is
// written to it.
func (target *Target) WaitReady(ctx context.Context) error {
	client := &http.Client{Timeout: requestTimeout}
	read := func(path string) (int, string) {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.API+path, nil)
		if err != nil {
			return 0, err.Error()
		}
		request.Host = target.Stack.Host
		response, err := client.Do(request)
		if err != nil {
			return 0, err.Error()
		}
		defer response.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		return response.StatusCode, string(raw)
	}
	for last := "no answer"; ; {
		status, body := read("/health/ready")
		if status == http.StatusOK {
			if status, body = read("/v1/stations/" + stationOne); status == http.StatusOK && strings.Contains(body, "Posto Ensaio 1") {
				return nil
			}
			return errors.New("e2e: the API answers from another database")
		}
		if ctx.Err() == nil {
			last = fmt.Sprintf("%d %.300s", status, body)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("e2e: the API is not ready: %s", last)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

var errProduction = errors.New("e2e: the journeys never run against production")

// CheckAddress refuses an address that is not a plain http(s) origin and every
// name of the production service. A journey creates accounts, spends quotas and
// sends payment events, so production is out of bounds whatever the caller says.
func CheckAddress(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return fmt.Errorf("e2e: %q is not an http origin", raw)
	}
	return CheckHost(u.Hostname())
}

// CheckHost refuses the production host names, with or without a port.
func CheckHost(host string) error {
	name := strings.ToLower(strings.TrimSpace(host))
	if cut := strings.LastIndex(name, ":"); cut >= 0 && !strings.Contains(name[:cut], ":") {
		name = name[:cut]
	}
	name = strings.TrimRight(name, ".")
	if name == "" {
		return errors.New("e2e: empty host name")
	}
	for _, production := range []string{"abastevo.com.br", "abastevo.com"} {
		if name == production || strings.HasSuffix(name, "."+production) {
			return errProduction
		}
	}
	return nil
}
