//go:build integration

package adapters_test

import (
	"testing"
	"time"
)

func TestFiscalProbeAccounting(t *testing.T) {
	var counts probeStats
	for i := 1; i <= 100; i++ {
		counts.add(probeSample{elapsed: time.Duration(i) * time.Millisecond, code: 200, queries: 2})
	}
	counts.add(probeSample{elapsed: time.Second, code: 503, queries: 3})
	if len(counts.times) != 101 || counts.failures != 1 || counts.errors5xx != 1 || counts.queries != 203 ||
		counts.percentile(50) != 51*time.Millisecond || counts.percentile(95) != 96*time.Millisecond || counts.percentile(99) != 100*time.Millisecond {
		t.Fatal("probe counts or ranks")
	}
	counts.add(probeSample{code: 0})
	if counts.failures != 2 || counts.errors5xx != 1 {
		t.Fatal("dropped arrival hidden")
	}
}
