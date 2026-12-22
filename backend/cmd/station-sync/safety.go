package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// passing marks a refusal that may end by itself in seconds: a deployment
// restarts the API, and load1 has short peaks. The limits stay the same.
type passing struct{ error }

func (p passing) Unwrap() error { return p.error }

// passingLimit is how long a passing refusal may last during a run. The API is
// away for some 20 seconds in a deployment.
const passingLimit = 2 * time.Minute

// budget refuses work that would squeeze the shared host. The RAM reserve is
// 3/8 of the host's memory: the 12 GiB it was sized with on a 32 GiB host,
// 6 GiB on the current 16 GiB one.
func budget(availableKiB, totalKiB uint64, load float64, cpus int, freeBytes uint64) error {
	if totalKiB == 0 || availableKiB > totalKiB {
		return fmt.Errorf("host memory telemetry invalid")
	}
	if availableKiB < totalKiB/8*3 {
		return fmt.Errorf("host available RAM below 3/8 reserve")
	}
	if math.IsNaN(load) || math.IsInf(load, 0) || load < 0 || cpus < 1 || load > float64(cpus)*0.65 {
		return passing{fmt.Errorf("host load1 exceeds conservative 0.65 x CPU-count reserve")}
	}
	if freeBytes < 50*1024*1024*1024 {
		return fmt.Errorf("host disk below 50GiB reserve")
	}
	return nil
}
func safety(ctx context.Context, root string, client *http.Client) error {
	memory, err := os.Open("/proc/meminfo")
	if err != nil {
		return fmt.Errorf("host memory telemetry unavailable")
	}
	defer memory.Close()
	var available, total uint64
	scan := bufio.NewScanner(memory)
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) != 3 || fields[2] != "kB" {
			continue
		}
		var target *uint64
		switch fields[0] {
		case "MemAvailable:":
			target = &available
		case "MemTotal:":
			target = &total
		default:
			continue
		}
		if *target, err = strconv.ParseUint(fields[1], 10, 64); err != nil {
			return fmt.Errorf("host memory telemetry invalid")
		}
	}
	if scan.Err() != nil || available == 0 || total == 0 {
		return fmt.Errorf("host memory telemetry missing")
	}
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return fmt.Errorf("host load telemetry unavailable")
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return fmt.Errorf("host load telemetry missing")
	}
	load, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return fmt.Errorf("host load telemetry invalid")
	}
	var disk syscall.Statfs_t
	if err = syscall.Statfs(root, &disk); err != nil {
		return fmt.Errorf("host disk telemetry unavailable")
	}
	if err = budget(available, total, load, runtime.NumCPU(), disk.Bavail*uint64(disk.Bsize)); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+config.OwnedHost+"/health/ready", nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "abastevo-rst-qualified/1")
	response, err := client.Do(request)
	if err != nil {
		return passing{fmt.Errorf("abastevo HTTPS readiness unavailable")}
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return passing{fmt.Errorf("abastevo HTTPS readiness refused")}
	}
	return nil
}

// waitForBudget re-runs the host safety check until it passes or the bounded
// wait expires. A transient spike at the scheduled minute defers the refresh
// instead of failing it; a persistent refusal still fails closed with the
// last reason. Later refusals belong to guard.
func waitForBudget(ctx context.Context, check func(context.Context) error, wait, interval time.Duration, observe func(error)) error {
	deadline := time.Now().Add(wait)
	for {
		err := check(ctx)
		if err == nil {
			return nil
		}
		if !time.Now().Add(interval).Before(deadline) {
			return err
		}
		observe(err)
		select {
		case <-ctx.Done():
			return err
		case <-time.After(interval):
		}
	}
}

// guard repeats the host safety check while a refresh runs and returns the
// refusal that must stop it. Memory, disk and telemetry stop it at once, and a
// passing refusal only when no check succeeds for the limit.
func guard(ctx context.Context, check func(context.Context) error, interval, limit time.Duration, observe func(error)) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var since time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		err := check(ctx)
		if ctx.Err() != nil {
			return nil
		}
		var short passing
		switch {
		case err == nil:
			since = time.Time{}
			continue
		case !errors.As(err, &short):
			return err
		case since.IsZero():
			since = time.Now()
			observe(err)
		}
		if time.Since(since) >= limit {
			return err
		}
	}
}

func memoryPeak() any {
	raw, err := os.ReadFile("/sys/fs/cgroup/memory.peak")
	if err != nil {
		return nil
	}
	value, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return nil
	}
	return value
}
