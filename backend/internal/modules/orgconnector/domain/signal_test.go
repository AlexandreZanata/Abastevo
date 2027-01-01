package domain

import "testing"

func TestSignalCoverageWeightsActiveSlotsAndNeedsTwoSamples(t *testing.T) {
	for _, row := range []struct {
		expected, received int64
		gaps, ratio        int64
		sufficient         bool
	}{
		{0, 0, 0, 0, false}, {90, 1, 89, 11, false}, {10, 8, 2, 800, true}, {8, 8, 0, 1000, true},
	} {
		signal, err := NewSignal(row.expected, row.received)
		if err != nil || signal.Missing != row.gaps || signal.CoveragePermille != row.ratio || signal.Sufficient != row.sufficient {
			t.Fatal(signal, err)
		}
	}
	if _, err := NewSignal(2, 3); err == nil {
		t.Fatal("accepted over-reported coverage")
	}
}
