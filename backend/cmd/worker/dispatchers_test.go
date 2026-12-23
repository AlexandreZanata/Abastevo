package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	documentpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/adapters"
	enterprisejobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/adapters/jobs"
	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	orgexport "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type dispatcherHandler string

func (h dispatcherHandler) Kind() string                         { return string(h) }
func (dispatcherHandler) Version() int                           { return 1 }
func (dispatcherHandler) Handle(context.Context, jobs.Job) error { return nil }

func TestWorkerReservesExactlyFourSerialSafetySlots(t *testing.T) {
	handlers := map[string]jobs.Handler{}
	for _, kind := range []string{"evidence-sweep", "account-erasure-reconcile", "privacy-training-reconcile", "privacy-training-sweep", "payment-inbox"} {
		handlers[kind] = dispatcherHandler(kind)
	}
	dispatchers, err := workerDispatchers(nil, handlers)
	if err != nil || len(dispatchers) != 6 {
		t.Fatal(dispatchers, err)
	}
	general := dispatchers[0]
	if general.Kind != "" || len(general.ExcludedKinds) != 19 {
		t.Fatal("general dispatcher can steal safety work", general)
	}
	seen := map[string]bool{}
	for _, d := range dispatchers[1:] {
		if d.Kind == "" || seen[d.Kind] || len(d.ExcludedKinds) != 0 {
			t.Fatal("duplicate/foreign slot", d)
		}
		seen[d.Kind] = true
	}
	for _, kind := range general.ExcludedKinds {
		if !seen[kind] && kind != "quality-import" && kind != "quality-discovery" && kind != "quality-revalidate" && kind != "quality-recompute" && kind != "quality-sanctions-import" && kind != "quality-sanctions-discovery" && kind != "quality-enforcement-import" && kind != "quality-enforcement-discovery" && kind != orgexport.BuildKind && kind != orgexport.CleanupKind && kind != documentpg.SafetyKind &&
			kind != enterprisejobs.BuildKind && kind != enterprisejobs.ReconcileKind && kind != enterprisejobs.RefreshKind {
			t.Fatal("safety work lost its slot", kind)
		}
	}
	if !seen["payment-inbox"] {
		t.Fatal("payment work lost its isolated slot")
	}
	delete(handlers, "evidence-sweep")
	if _, err := workerDispatchers(nil, handlers); err == nil {
		t.Fatal("missing safety handler accepted")
	}
}

func TestWorkerDispatcherCancellationJoinsEveryLoop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Nil queues are safe only because every loop must observe cancellation
	// before claiming. Returning proves all five results were joined.
	dispatchers := make([]*jobs.Dispatcher, 5)
	for i := range dispatchers {
		dispatchers[i] = &jobs.Dispatcher{}
	}
	if err := runDispatchers(ctx, dispatchers); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := runDispatchers(context.Background(), nil); err == nil {
		t.Fatal("empty worker set accepted")
	}
	if err := runDispatchers(context.Background(), []*jobs.Dispatcher{nil}); err == nil {
		t.Fatal("nil worker accepted")
	}
}

func TestWorkerNativeSlotsAreExplicitAndIndependent(t *testing.T) {
	handlers := map[string]jobs.Handler{}
	for _, kind := range []string{"evidence-sweep", "account-erasure-reconcile", "privacy-training-reconcile", "privacy-training-sweep", "payment-inbox", "quality-import", "quality-discovery", "quality-revalidate", "quality-recompute", "quality-sanctions-import", "quality-sanctions-discovery"} {
		handlers[kind] = dispatcherHandler(kind)
	}
	disabled, e := workerDispatchers(nil, handlers)
	if e != nil || len(disabled) != 6 {
		t.Fatal("source handler implicitly claimed work", disabled, e)
	}
	enabled, e := workerDispatchers(nil, handlers, "quality-import", "quality-revalidate", "quality-recompute", "quality-sanctions-import", "quality-sanctions-discovery")
	if e != nil || len(enabled) != 11 || enabled[6].Kind != "quality-import" || enabled[7].Kind != "quality-revalidate" || enabled[8].Kind != "quality-recompute" || enabled[9].Kind != "quality-sanctions-import" || enabled[10].Kind != "quality-sanctions-discovery" {
		t.Fatal("native slot", enabled, e)
	}
	if len(enabled[0].ExcludedKinds) != 19 {
		t.Fatal("general worker can claim source jobs")
	}
	for _, kinds := range [][]string{{"foreign"}, {"quality-import", "quality-import"}} {
		if _, e := workerDispatchers(nil, handlers, kinds...); e == nil {
			t.Fatal("invalid source slots accepted")
		}
	}
	delete(handlers, "quality-import")
	if _, e := workerDispatchers(nil, handlers, "quality-import"); e == nil {
		t.Fatal("missing enabled native handler accepted")
	}
}

// While ANP does not answer, each past week holds its worker for a minute, eight
// times. Photo checks and price validation run on the general worker.
func TestPastWeeksNeverHoldTheGeneralWorker(t *testing.T) {
	handlers := map[string]jobs.Handler{officialjobs.HistoryImportKind: dispatcherHandler(officialjobs.HistoryImportKind)}
	for _, kind := range []string{"evidence-sweep", "account-erasure-reconcile", "privacy-training-reconcile", "privacy-training-sweep", "payment-inbox"} {
		handlers[kind] = dispatcherHandler(kind)
	}
	dispatchers, err := workerDispatchers(nil, handlers, officialjobs.HistoryImportKind)
	if err != nil {
		t.Fatal(err)
	}
	if last := dispatchers[len(dispatchers)-1]; last.Kind != officialjobs.HistoryImportKind || !slices.Contains(dispatchers[0].ExcludedKinds, officialjobs.HistoryImportKind) {
		t.Fatalf("no own worker for the past weeks: %+v", dispatchers)
	}
}

func TestEnterpriseExportBuildIsIsolated(t *testing.T) {
	handlers := map[string]jobs.Handler{}
	for _, kind := range []string{
		"evidence-sweep", "account-erasure-reconcile",
		"privacy-training-reconcile", "privacy-training-sweep", "payment-inbox",
		enterprisejobs.BuildKind,
	} {
		handlers[kind] = dispatcherHandler(kind)
	}
	dispatchers, err := workerDispatchers(nil, handlers, enterprisejobs.BuildKind)
	if err != nil {
		t.Fatal(err)
	}
	if len(dispatchers) != 7 {
		t.Fatalf("dispatchers = %d, want general + four safety + payment inbox + export build", len(dispatchers))
	}
	excluded := false
	for _, kind := range dispatchers[0].ExcludedKinds {
		if kind == enterprisejobs.BuildKind {
			excluded = true
		}
	}
	if !excluded {
		t.Fatal("general dispatcher can claim the export build")
	}
	if dispatchers[6].Kind != enterprisejobs.BuildKind {
		t.Fatalf("dedicated dispatcher = %+v", dispatchers[6])
	}
}

func TestEnterprisePortalRefreshIsIsolated(t *testing.T) {
	handlers := map[string]jobs.Handler{}
	for _, kind := range []string{
		"evidence-sweep", "account-erasure-reconcile",
		"privacy-training-reconcile", "privacy-training-sweep", "payment-inbox",
		enterprisejobs.RefreshKind,
	} {
		handlers[kind] = dispatcherHandler(kind)
	}
	dispatchers, err := workerDispatchers(nil, handlers, enterprisejobs.RefreshKind)
	if err != nil {
		t.Fatal(err)
	}
	if len(dispatchers) != 7 {
		t.Fatalf("dispatchers = %d, want general + four safety + payment inbox + refresh", len(dispatchers))
	}
	excluded := false
	for _, kind := range dispatchers[0].ExcludedKinds {
		if kind == enterprisejobs.RefreshKind {
			excluded = true
		}
	}
	if !excluded {
		t.Fatal("general dispatcher can claim the portal refresh")
	}
	if dispatchers[6].Kind != enterprisejobs.RefreshKind {
		t.Fatalf("dedicated refresh dispatcher = %+v", dispatchers[6])
	}
}

// EMP-RPT-001, BR-RPT-009: organization export work never runs on the
// general dispatcher; when enabled each kind has its own serial slot, and
// while disabled queued jobs wait without charging attempts.
func TestOrganizationExportJobsRunOnTheirOwnSerialSlots(t *testing.T) {
	handlers := map[string]jobs.Handler{}
	for _, kind := range []string{"evidence-sweep", "account-erasure-reconcile", "privacy-training-reconcile", "privacy-training-sweep", "payment-inbox", orgexport.BuildKind, orgexport.CleanupKind} {
		handlers[kind] = dispatcherHandler(kind)
	}
	disabled, err := workerDispatchers(nil, handlers)
	if err != nil || len(disabled) != 6 {
		t.Fatal("export handlers implicitly claimed work", err)
	}
	waiting := map[string]bool{}
	for _, kind := range disabled[0].ExcludedKinds {
		waiting[kind] = true
	}
	if !waiting[orgexport.BuildKind] || !waiting[orgexport.CleanupKind] {
		t.Fatal("general dispatcher can claim organization export work")
	}
	enabled, err := workerDispatchers(nil, handlers, orgexport.BuildKind, orgexport.CleanupKind)
	if err != nil || len(enabled) != 8 || enabled[6].Kind != orgexport.BuildKind || enabled[7].Kind != orgexport.CleanupKind {
		t.Fatal("export slots", err)
	}
	enabledHandlers, err := exportWorkerHandlers(workerExportConfig{})
	if err != nil || len(enabledHandlers) != 0 {
		t.Fatal("export handlers composed without the enterprise switch", err)
	}
}

// EMP-DOC-014, EDR-170: document safety work never runs on the general
// dispatcher; it has its own serial slot when composed, and production
// composes it without a document bucket as none, so queued jobs wait.
func TestDocumentSafetyJobsRunOnTheirOwnSerialSlot(t *testing.T) {
	handlers := map[string]jobs.Handler{}
	for _, kind := range []string{"evidence-sweep", "account-erasure-reconcile", "privacy-training-reconcile", "privacy-training-sweep", "payment-inbox", documentpg.SafetyKind} {
		handlers[kind] = dispatcherHandler(kind)
	}
	disabled, err := workerDispatchers(nil, handlers)
	if err != nil || len(disabled) != 6 {
		t.Fatal("document safety handler implicitly claimed work", err)
	}
	waiting := false
	for _, kind := range disabled[0].ExcludedKinds {
		waiting = waiting || kind == documentpg.SafetyKind
	}
	if !waiting {
		t.Fatal("general dispatcher can claim document safety work")
	}
	enabled, err := workerDispatchers(nil, handlers, documentpg.SafetyKind)
	if err != nil || len(enabled) != 7 || enabled[6].Kind != documentpg.SafetyKind || len(enabled[6].ExcludedKinds) != 0 {
		t.Fatal("document safety slot", err)
	}
	for _, config := range []workerDocumentConfig{{}, {Enabled: true}} {
		if composed, err := documentWorkerHandlers(config); err != nil || len(composed) != 0 {
			t.Fatal("document safety handler composed without the switch and a bucket", err)
		}
	}
}

// The export and the portal live on the disk of one server. A second worker, or
// one with these switches off, has no handler for them: if its general lane took
// the job, three attempts later the job would be dead for the worker that has.
func TestWorkerWithoutTheExportLeavesItsJobsQueued(t *testing.T) {
	handlers := map[string]jobs.Handler{}
	for _, kind := range []string{"evidence-sweep", "account-erasure-reconcile", "privacy-training-reconcile", "privacy-training-sweep", "payment-inbox"} {
		handlers[kind] = dispatcherHandler(kind)
	}
	general := func(native ...string) []string {
		t.Helper()
		dispatchers, err := workerDispatchers(nil, handlers, native...)
		if err != nil {
			t.Fatal(err)
		}
		return dispatchers[0].ExcludedKinds
	}
	for _, kind := range []string{enterprisejobs.BuildKind, enterprisejobs.ReconcileKind, enterprisejobs.RefreshKind} {
		if !slices.Contains(general(), kind) {
			t.Errorf("a worker without a handler for %s would claim it", kind)
		}
	}
	// With the export on, the check runs in the general lane as before.
	handlers[enterprisejobs.BuildKind] = dispatcherHandler(enterprisejobs.BuildKind)
	handlers[enterprisejobs.ReconcileKind] = dispatcherHandler(enterprisejobs.ReconcileKind)
	excluded := general(enterprisejobs.BuildKind)
	if slices.Contains(excluded, enterprisejobs.ReconcileKind) || !slices.Contains(excluded, enterprisejobs.RefreshKind) {
		t.Errorf("export on, portal off: general lane excludes %v", excluded)
	}
}
