package main

import (
	"os"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync"

	enterprisejobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/adapters/jobs"
	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
)

// These are admission weights, not measurements of simultaneous peaks.
// Leave room for the runtime, small control jobs and the renewal loops.
func memoryWeight(kind string) uint64 {
	switch kind {
	case enterprisejobs.RefreshKind:
		return 720 << 20
	case enterprisejobs.BuildKind:
		return 640 << 20
	case "verify-evidence", "anp-import":
		return 192 << 20
	case officialjobs.HistoryImportKind:
		return 96 << 20
	case "org-export-build":
		return 64 << 20
	}
	return 0
}

type memoryBudget struct {
	mu        sync.Mutex
	reserved  uint64
	available func() uint64
}

func (b *memoryBudget) admit(kind string) (func(), bool) {
	weight := memoryWeight(kind)
	if weight == 0 {
		return func() {}, true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// Check both the planned overlap and actual free capacity. Do not deduct
	// reservations twice when another job already holds its working set.
	// A national build weighs the peak of the whole container, what the process
	// already holds included. Alone it starts: nothing else would free that.
	alone := b.reserved == 0 && (kind == enterprisejobs.RefreshKind || kind == enterprisejobs.BuildKind)
	if b.reserved+weight > 928<<20 || !alone && b.available() < weight {
		return nil, false
	}
	b.reserved += weight
	return func() {
		b.mu.Lock()
		b.reserved -= weight
		b.mu.Unlock()
	}, true
}

// unreclaimable reads a cgroup v2 memory.stat. The kernel gives file cache and
// reclaimable slab, the names of the files seen, back under pressure.
func unreclaimable(stat string) uint64 {
	var anon, kernel, slab uint64
	for line := range strings.SplitSeq(stat, "\n") {
		k, v, _ := strings.Cut(line, " ")
		n, _ := strconv.ParseUint(v, 10, 64)
		switch k {
		case "anon":
			anon = n
		case "kernel":
			kernel = n
		case "slab_reclaimable":
			slab = n
		}
	}
	return anon + kernel - min(slab, kernel)
}

// workerHeadroom reads the worker container, not the host. File cache can
// be reclaimed during publication. Already free Go spans can be reused.
// Without cgroup v2 the 1 GiB worker envelope still applies to the Go heap.
func workerHeadroom() uint64 {
	const root = "/sys/fs/cgroup/"
	samples := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}, {Name: "/memory/classes/heap/free:bytes"}}
	metrics.Read(samples)
	resident := samples[0].Value.Uint64() - samples[1].Value.Uint64()
	free := samples[2].Value.Uint64()
	limit := uint64(1 << 30)
	if raw, err := os.ReadFile(root + "memory.max"); err == nil {
		if maxMem, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64); err == nil {
			// A larger enclosing cgroup also accounts for other processes.
			// Compare its real usage against its own limit, then clamp the
			// result to the worker's independent one-GiB budget.
			limit = maxMem
			if stats, err := os.ReadFile(root + "memory.stat"); err == nil {
				resident = max(resident, unreclaimable(string(stats)))
			}
		}
	}
	used := resident - min(free, resident)
	goUsed := samples[0].Value.Uint64() - samples[1].Value.Uint64() - free
	return min(limit-min(used, limit), (1<<30)-min(goUsed, 1<<30))
}
