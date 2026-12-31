package domain

import (
	"testing"
	"time"
)

func TestAssignmentCoverageMergesAdjacencyOverlapsAndClipsToShift(t *testing.T) {
	at := func(hour int) time.Time { return time.Date(2026, 10, 1, hour, 0, 0, 0, time.UTC) }
	coverage, err := AssignmentCoverage(at(1), at(10), []ShiftInterval{{at(0), at(2)}, {at(2), at(4)}, {at(2), at(3)}, {at(6), at(8)}, {at(7), at(13)}})
	if err != nil || coverage.CoveredBy != 5 || len(coverage.Gaps) != 1 || coverage.Gaps[0] != (ShiftInterval{at(4), at(6)}) {
		t.Fatal(coverage, err)
	}
	if _, err := AssignmentCoverage(at(1), at(10), []ShiftInterval{{at(3), at(1)}}); err == nil {
		t.Fatal("invalid interval admitted")
	}
	if coverage, err := AssignmentCoverage(at(0), at(8), nil); err != nil || coverage.CoveredBy != 0 || len(coverage.Gaps) != 1 {
		t.Fatal(coverage, err)
	}
}
