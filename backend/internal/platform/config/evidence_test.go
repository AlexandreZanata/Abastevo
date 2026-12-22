package config

import (
	"strings"
	"testing"
)

func TestEvidenceIntakeBudgetRequiresExplicitBound(t *testing.T) {
	for raw, want := range map[string]int{
		"": 0, "0": 0,
		// Deployments older than the split of the bounds still carry 4.
		"1": MinEvidencePendingPhotos, "4": MinEvidencePendingPhotos,
		"2500": 2500, "3840": MaxEvidencePendingPhotos,
	} {
		cfg, err := load(envFunc(map[string]string{keyEvidenceMaxPending: raw}))
		if err != nil {
			t.Fatal(raw, err)
		}
		if cfg.EvidenceMaxPendingPhotos != want {
			t.Fatalf("%q opens %d places, want %d", raw, cfg.EvidenceMaxPendingPhotos, want)
		}
	}
	for _, raw := range []string{"-1", "3841", "untrusted-value", "2147483648"} {
		_, err := load(envFunc(map[string]string{keyEvidenceMaxPending: raw}))
		if err == nil || !strings.Contains(err.Error(), keyEvidenceMaxPending) || strings.Contains(err.Error(), raw) {
			t.Fatal("invalid budget or raw value leaked", err)
		}
	}
}
