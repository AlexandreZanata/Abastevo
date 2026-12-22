package config

import (
	"strings"
	"testing"
)

func TestUsageCountsStayInTheOwnDatabaseUnlessAnotherIsNamed(t *testing.T) {
	cfg, err := load(envFunc(nil))
	if err != nil || cfg.UsageDatabaseURL != "" {
		t.Fatalf("default: set=%t %v", cfg.UsageDatabaseURL != "", err)
	}
	// The server that accepts writes, wherever it is: the own one first.
	const both = "postgres://app:s3cret@db.internal:5432,10.0.0.1:5432/abastevo?sslmode=disable&target_session_attrs=read-write"
	cfg, err = load(envFunc(map[string]string{keyUsageDatabaseURL: both}))
	if err != nil || cfg.UsageDatabaseURL != both || cfg.DatabaseURL != devDatabaseURL {
		t.Fatalf("named: %v", err)
	}
	if line := cfg.LogValue().String(); strings.Contains(line, "s3cret") || !strings.Contains(line, "usage_db_configured=true") {
		t.Fatal(line)
	}
	for _, bad := range []string{"s3cret", "http://app:s3cret@db.internal/abastevo", "postgres:///s3cret"} {
		_, err := load(envFunc(map[string]string{keyUsageDatabaseURL: bad}))
		if err == nil || !strings.Contains(err.Error(), keyUsageDatabaseURL) || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("refusal of a bad DSN: %v", err)
		}
	}
}
