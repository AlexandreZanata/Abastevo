package domain_test

import "testing"

// B-BR-EMP-593 bounds the work per aggregation independently of CPU speed.
// Throughput on a deployment host requires the separate VAL-37 load test.
func TestSyntheticFleetAggregationBudget(t *testing.T) {
	result := testing.Benchmark(BenchmarkSyntheticFleet1000VehiclesKPIAndFindings)
	if result.Extra["vehicles/op"] != 1000 || result.Extra["findings/op"] != 1 {
		t.Fatalf("incomplete synthetic aggregation: %v", result.Extra)
	}
	if result.AllocsPerOp() > 96 || result.AllocedBytesPerOp() > 2048 {
		t.Fatalf("aggregation exceeds 96 allocations or 2 KiB: %s, %s", result, result.MemString())
	}
}
