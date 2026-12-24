package main

import (
	"slices"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// The joined worker has the handlers of both branches and the photo slot: with
// every switch on, each registered kind is claimed by exactly one dispatcher.
// TestEveryQueuedKindHasAHandler proves the other direction.
func TestEveryRegisteredKindHasExactlyOneDispatcher(t *testing.T) {
	files, packages := loadModule(t)
	registered := (&kindSource{files: files, packages: packages}).registeredKinds(t)

	handlers, native := map[string]jobs.Handler{}, []string{}
	for kind := range registered {
		handlers[kind] = dispatcherHandler(kind)
		if validNativeKind(kind) {
			native = append(native, kind)
		}
	}
	dispatchers, err := workerDispatchers(nil, handlers, native...)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"coins-visit", "coins-sweep", "verify-evidence", "account-erasure-reconcile", erasedAccountSurvivorsKind} {
		if !registered[kind] {
			t.Errorf("no handler for %s", kind)
		}
	}
	for kind := range registered {
		var claimers []string
		for _, d := range dispatchers {
			if d.Kind == kind || (d.Kind == "" && !slices.Contains(d.ExcludedKinds, kind)) {
				claimers = append(claimers, d.WorkerID)
			}
		}
		if len(claimers) != 1 {
			t.Errorf("%s is claimed by %v", kind, claimers)
		}
	}
}
