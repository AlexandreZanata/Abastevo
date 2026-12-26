package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	syncer "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/registrysync"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

func TestSafetyReserveBoundaries(t *testing.T) {
	const gib = 1024 * 1024 // KiB per GiB
	if err := budget(12*gib, 32*gib, 5.2, 8, 50*1024*1024*1024); err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct {
		mem   uint64
		total uint64
		load  float64
		cpu   int
		disk  uint64
	}{{1, 32 * gib, 0, 8, 1 << 40}, {12*gib - 1, 32 * gib, 0, 8, 1 << 40}, {16 * gib, 32 * gib, 5.21, 8, 1 << 40}, {16 * gib, 32 * gib, 0, 0, 1 << 40}, {16 * gib, 32 * gib, 0, 8, 1}, {1, 0, 0, 8, 1 << 40}, {33 * gib, 32 * gib, 0, 8, 1 << 40}} {
		if budget(v.mem, v.total, v.load, v.cpu, v.disk) == nil {
			t.Fatalf("unsafe budget accepted: %+v", v)
		}
	}
}

// The RAM reserve keeps the ratio it was sized with (12 GiB of a 32 GiB host),
// so the same tools run on the 4 vCPU / 16 GB host with a 6 GiB reserve.
func TestSafetyRAMReserveScalesWithHostMemory(t *testing.T) {
	const gib = 1024 * 1024
	if err := budget(6*gib, 16*gib, 2.6, 4, 50*1024*1024*1024); err != nil {
		t.Fatalf("16 GiB host at its 6 GiB reserve refused: %v", err)
	}
	err := budget(6*gib-1, 16*gib, 0, 4, 1<<40)
	if err == nil || !strings.Contains(err.Error(), "RAM") {
		t.Fatalf("16 GiB host below its reserve accepted: %v", err)
	}
	if err := budget(2*gib, 16*gib, 2.61, 4, 1<<40); err == nil {
		t.Fatal("load above 0.65 x 4 CPUs accepted")
	}
}
func TestChildFailureRedactsSecretAndSourceText(t *testing.T) {
	t.Setenv("ANPFUEL_DATABASE_URL", "synthetic-secret-never-log")
	err := child(context.Background(), "synthetic_failure", "/nonexistent-owned-test-binary", nil, true)
	if err == nil || strings.Contains(err.Error(), os.Getenv("ANPFUEL_DATABASE_URL")) {
		t.Fatal("child failed without safe error")
	}
}

// A program that holds the edition says why with one known code. Anything else is
// a failure, which the next run repeats.
func TestChildRefusalIsAllowlisted(t *testing.T) {
	for script, want := range map[string]string{
		"echo refused=missing-column; exit 1":                  "missing-column",
		"echo refused=city-conflicts; exit 1":                  "city-conflicts",
		"echo refused=synthetic-private-value; exit 1":         "",
		"echo refused=missing-column >&2; exit 1":              "",
		"echo input=1000 refused=unreadable-csv; exit 2":       "unreadable-csv",
		"echo refused=missing-column refused=../../etc; false": "missing-column",
	} {
		err := child(context.Background(), "synthetic", "/bin/sh", []string{"-c", script}, false)
		var refusal syncer.Refusal
		if err == nil || errors.As(err, &refusal) != (want != "") || refusal.Reason != want {
			t.Errorf("%s: %v", script, err)
		}
	}
	if err := child(context.Background(), "synthetic", "/bin/sh", []string{"-c", "echo refused=missing-column"}, false); err != nil {
		t.Error("a program that ended well refused nothing", err)
	}
}

// Stations that wait are told apart from every other failure of the verification.
func TestVerificationTellsWhatWaits(t *testing.T) {
	loader := filepath.Join(t.TempDir(), "loader")
	for said, want := range map[string]error{"echo unpublished=1; exit 1": syncer.ErrUnpublished, "echo unpublished=0; exit 1": nil, "exit 1": nil} {
		if err := os.WriteFile(loader, []byte("#!/bin/sh\n"+said+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		_, err := verifyPublication(t.Context(), loader, "/synthetic")
		if err == nil || errors.Is(err, syncer.ErrUnpublished) != (want != nil) {
			t.Errorf("%s: %v", said, err)
		}
	}
	if err := os.WriteFile(loader, []byte("#!/bin/sh\necho kept_cities=2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if kept, err := verifyPublication(t.Context(), loader, "/synthetic"); err != nil || kept != 2 {
		t.Error(kept, err)
	}
}

// What the refresh records is a code that the list of the sources explains.
func TestEveryRecordedReasonHasASentence(t *testing.T) {
	codes := append(syncer.Reasons(), refusals...)
	for _, args := range [][]string{
		verdictArgs(syncer.Verdict{Source: syncer.RegistrySource}, 0),
		verdictArgs(syncer.Verdict{Source: syncer.RegistrySource}, 2),
		verdictArgs(syncer.Verdict{Source: syncer.RegistrySource, Held: true, Reason: "row-drop"}, 2),
	} {
		codes = append(codes, args[5])
	}
	if got := codes[len(codes)-3:]; !slices.Equal(got, []string{"", "kept-cities", "row-drop"}) {
		t.Errorf("recorded with %q", got)
	}
	for _, code := range codes {
		if code != "" && sourcehealth.Sentence(code) == code {
			t.Errorf("%s has no sentence", code)
		}
	}
	for _, id := range []string{syncer.RegistrySource, syncer.CitiesSource, syncer.NamesSource} {
		if !slices.ContainsFunc(sourcehealth.Sources(), func(s sourcehealth.Source) bool { return s.ID == id }) {
			t.Errorf("%s is in no list", id)
		}
	}
}

func TestChildCountersAreBoundedAndAllowlisted(t *testing.T) {
	var output countsBuffer
	_, _ = output.Write([]byte("accepted=7 preserved_curated=2 secret=synthetic-private-value source_key=04218406000104 accepted=invalid\n"))
	result := output.counts()
	if len(result) != 2 || result["accepted"] != 7 || result["preserved_curated"] != 2 {
		t.Fatalf("unsafe counters %+v", result)
	}
	_, _ = output.Write([]byte(strings.Repeat("X", 10000)))
	if output.Len() != 4096 {
		t.Fatal("child output exceeded cap")
	}
}

func TestWaitForBudgetDefersTransientRefusal(t *testing.T) {
	calls := 0
	var refusals []string
	check := func(context.Context) error {
		calls++
		if calls < 3 {
			return errors.New("host load1 exceeds conservative 0.65 x CPU-count reserve")
		}
		return nil
	}
	err := waitForBudget(context.Background(), check, time.Second, time.Millisecond, func(err error) { refusals = append(refusals, err.Error()) })
	if err != nil || calls != 3 || len(refusals) != 2 {
		t.Fatalf("transient refusal not deferred: err=%v calls=%d refusals=%d", err, calls, len(refusals))
	}
}

func TestWaitForBudgetFailsClosedAfterBoundedWait(t *testing.T) {
	refused := errors.New("host available RAM below 12GiB reserve")
	calls := 0
	started := time.Now()
	err := waitForBudget(context.Background(), func(context.Context) error { calls++; return refused }, 20*time.Millisecond, 5*time.Millisecond, func(error) {})
	if !errors.Is(err, refused) || calls < 2 || time.Since(started) > time.Second {
		t.Fatalf("persistent refusal not returned after bounded wait: err=%v calls=%d", err, calls)
	}
}

func TestWaitForBudgetStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := waitForBudget(ctx, func(context.Context) error { return errors.New("refused") }, time.Minute, time.Second, func(error) {})
	if err == nil {
		t.Fatal("cancelled wait accepted")
	}
}

func TestWaitForBudgetZeroWaitChecksOnce(t *testing.T) {
	calls := 0
	err := waitForBudget(context.Background(), func(context.Context) error { calls++; return errors.New("refused") }, 0, time.Millisecond, func(error) {})
	if err == nil || calls != 1 {
		t.Fatalf("zero wait must check exactly once: err=%v calls=%d", err, calls)
	}
}

// A deployment restarts the API for some seconds and load1 has short peaks.
// Neither may throw away a running monthly build; a refusal that lasts does.
func TestGuardStopsOnlyWhenAPassingRefusalLasts(t *testing.T) {
	refused := passing{errors.New("abastevo HTTPS readiness refused")}
	calls, seen := 0, 0
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := guard(ctx, func(context.Context) error {
		calls++
		switch {
		case calls == 2, calls == 3, calls == 5:
			return refused
		case calls == 8:
			cancel()
		}
		return nil
	}, time.Millisecond, time.Minute, func(error) { seen++ })
	if err != nil || calls != 8 || seen != 2 {
		t.Fatalf("a passing refusal stopped the run: err=%v calls=%d seen=%d", err, calls, seen)
	}
	calls = 0
	err = guard(context.Background(), func(context.Context) error { calls++; return refused }, time.Millisecond, 20*time.Millisecond, func(error) {})
	if !errors.Is(err, refused) || calls < 2 {
		t.Fatalf("a lasting refusal did not stop the run: err=%v calls=%d", err, calls)
	}
}

func TestGuardStopsAtOnceWithoutMemoryOrDisk(t *testing.T) {
	const gib = 1024 * 1024
	for name, breach := range map[string]error{
		"memory": budget(1*gib, 16*gib, 0, 4, 1<<40), "disk": budget(12*gib, 16*gib, 0, 4, 1<<30), "telemetry": budget(1, 0, 0, 4, 1<<40),
	} {
		calls := 0
		err := guard(context.Background(), func(context.Context) error { calls++; return breach }, time.Millisecond, time.Hour, func(error) {})
		if breach == nil || !errors.Is(err, breach) || calls != 1 {
			t.Fatalf("%s: err=%v calls=%d", name, err, calls)
		}
	}
	var short passing
	if err := budget(12*gib, 16*gib, 2.61, 4, 1<<40); !errors.As(err, &short) {
		t.Fatal("a load peak is not a passing refusal", err)
	}
}
