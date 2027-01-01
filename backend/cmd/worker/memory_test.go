package main

import (
	"testing"

	enterprisejobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/adapters/jobs"
)

func TestMemoryBudgetProtectsControlAndPhotoLanes(t *testing.T) {
	available := uint64(900 << 20)
	b := memoryBudget{available: func() uint64 { return available }}
	release, ok := b.admit(enterprisejobs.RefreshKind)
	if !ok {
		t.Fatal("no progress")
	}
	if _, ok := b.admit(enterprisejobs.BuildKind); ok {
		t.Fatal("two national jobs")
	}
	for _, kind := range []string{"verify-evidence", "payment-inbox", "org-export-build", "org-tracking-silence"} {
		done, ok := b.admit(kind)
		if !ok {
			t.Fatal("starved", kind)
		}
		done()
	}
	available = 50 << 20
	if _, ok = b.admit("anp-import"); ok {
		t.Fatal("unbounded under pressure")
	}
	release()
	available = 800 << 20
	if _, ok = b.admit("anp-import"); !ok {
		t.Fatal("capacity not returned")
	}
}

// A national build weighs the peak of the whole container, and a worker at rest
// keeps part of that from its last build. Waiting for it to shrink never ends.
func TestANationalBuildAloneDoesNotWaitForTheRestingWorker(t *testing.T) {
	b := memoryBudget{available: func() uint64 { return 536 << 20 }}
	for _, kind := range []string{enterprisejobs.RefreshKind, enterprisejobs.BuildKind} {
		release, ok := b.admit(kind)
		if !ok {
			t.Fatal("waits for ever", kind)
		}
		release()
		photo, ok := b.admit("verify-evidence")
		if !ok {
			t.Fatal("no photo")
		}
		if _, ok := b.admit(kind); ok {
			t.Fatal("ignores the measured room beside another job", kind)
		}
		photo()
	}
	b.available = func() uint64 { return 191 << 20 }
	if _, ok := b.admit("verify-evidence"); ok {
		t.Fatal("a photo starts without room")
	}
}

// The names and folders of 150,000 pages stay cached after a build. The kernel
// counts them as its own memory and gives them back when a process asks.
func TestUnreclaimableLeavesOutWhatTheKernelGivesBack(t *testing.T) {
	const stat = "anon 415236096\nfile 458227712\nkernel 96468992\nkernel_stack 262144\npagetables 2097152\nslab_reclaimable 94371840\nslab_unreclaimable 524288\nslab 94896128\n"
	if got := unreclaimable(stat); got != 415236096+96468992-94371840 {
		t.Fatal(got)
	}
	if got := unreclaimable("anon 10\nkernel 4\nslab_reclaimable 9\n"); got != 10 {
		t.Fatal("below the anonymous memory", got)
	}
	if got := unreclaimable("anon 10\nkernel 4\n"); got != 14 {
		t.Fatal("older kernel", got)
	}
}
