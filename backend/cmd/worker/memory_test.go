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
