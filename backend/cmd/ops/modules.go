package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/modulehealth"
)

var errModulesUsage = errors.New("usage: ops modules check [--module NAME] | list | probe --base https://HOST [--module NAME]")

// runModules is the check of the contracts by hand and after a release
// (B-BR-MODULE-08). No command writes.
func runModules(args []string) error {
	if len(args) == 0 {
		return errModulesUsage
	}
	flags := flag.NewFlagSet("modules", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	module := flags.String("module", "", "only this module")
	base := flags.String("base", "", "address of the API")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return errModulesUsage
	}
	contracts := modulehealth.Contracts()
	if *module != "" {
		contracts = slices.DeleteFunc(contracts, func(c modulehealth.Contract) bool { return c.Module != *module })
		if len(contracts) == 0 {
			return fmt.Errorf("no contract has the module %q", *module)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	switch args[0] {
	case "list":
		for _, c := range contracts {
			fmt.Fprintf(os.Stdout, "%-20s paths=%d jobs=%d checks=%d probes=%d\n", c.Module, len(c.Paths), len(c.Jobs), len(c.Checks), len(c.Probes))
		}
		return nil
	case "probe":
		return probeModules(ctx, contracts, *base, os.Stdout)
	case "check":
		pool, _, err := openPool(ctx)
		if err != nil {
			return err
		}
		defer pool.Close()
		looker := modulehealth.Looker{Pool: pool.Underlying(), Contracts: contracts, Now: time.Now}
		found, err := looker.Inspect(ctx)
		if err != nil {
			return err
		}
		return tellFindings(found, *module, os.Stdout)
	default:
		return errModulesUsage
	}
}

func tellFindings(found []modulehealth.Finding, module string, out io.Writer) error {
	broken := 0
	for _, one := range found {
		if module != "" && one.Module != module {
			continue
		}
		if one.Level == modulehealth.Broken {
			broken++
		}
		fmt.Fprintf(out, "%-9s %s/%s %dms %s\n", one.Level, one.Module, one.Signal, one.Took.Milliseconds(), one.Detail)
	}
	if broken > 0 {
		return fmt.Errorf("%d contracts are broken", broken)
	}
	return nil
}

// probeModules asks the safe addresses one after the other, slowly and without an
// account: it must never be noticed by the people who use the service.
func probeModules(ctx context.Context, contracts []modulehealth.Contract, base string, out io.Writer) error {
	address, err := url.Parse(base)
	local := address != nil && slices.Contains([]string{"127.0.0.1", "localhost"}, address.Hostname())
	// After a query or a fragment the path of a probe would be part of it, and one
	// page would answer for every module.
	if err != nil || address.Host == "" || address.User != nil || strings.ContainsAny(base, "?#") || (address.Scheme != "https" && !local) {
		return errModulesUsage
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	wrong := 0
	for _, c := range contracts {
		for _, probe := range c.Probes {
			want := probe.Status
			if want == 0 {
				want = http.StatusOK
			}
			status, took, err := ask(ctx, client, strings.TrimRight(base, "/")+probe.Path)
			verdict := "ok"
			if err != nil || status != want {
				verdict = "WRONG"
				wrong++
			}
			fmt.Fprintf(out, "%-5s %s %s status=%d want=%d %dms\n", verdict, c.Module, probe.Path, status, want, took.Milliseconds())
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
	if wrong > 0 {
		return fmt.Errorf("%d addresses did not answer as declared", wrong)
	}
	return nil
}

func ask(ctx context.Context, client *http.Client, address string) (int, time.Duration, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, 0, err
	}
	request.Header.Set("User-Agent", "abastevo-module-probe/1")
	start := time.Now()
	response, err := client.Do(request)
	if err != nil {
		return 0, time.Since(start), err
	}
	defer response.Body.Close()
	_, err = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	return response.StatusCode, time.Since(start), err
}
