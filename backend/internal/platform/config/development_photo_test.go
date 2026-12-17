package config

import (
	"testing"
	"time"
)

func TestDevelopmentPhotoPreviewConfiguration(t *testing.T) {
	until := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	for _, tc := range []struct {
		env, host, deadline string
		allowed             bool
	}{
		{"development", "localhost", until, true},
		{"staging", "abastevo.com.br", until, true},
		{"production", "abastevo.com.br", until, false},
		{"staging", "api.abastevo.com.br", until, false},
		{"staging", "teste.abastevo.com.br", until, false},
		{"development", "localhost", "invalid", false},
		{"development", "localhost", time.Now().Add(8 * 24 * time.Hour).Format(time.RFC3339), false},
	} {
		cfg, err := load(envFunc(map[string]string{keyEnv: tc.env, keyCanonicalHost: tc.host,
			keyDatabaseURL:                    "postgres://test:test@localhost:5434/test?sslmode=disable",
			"ANPFUEL_DEV_PHOTO_PREVIEW_UNTIL": tc.deadline}))
		if (err == nil) != tc.allowed {
			t.Fatalf("env=%s host=%s allowed=%v err=%v", tc.env, tc.host, tc.allowed, err)
		}
		if tc.allowed && cfg.DevelopmentPhotoPreviewUntil.IsZero() {
			t.Fatal("missing deadline")
		}
	}
	cfg, err := load(envFunc(nil))
	if err != nil || !cfg.DevelopmentPhotoPreviewUntil.IsZero() {
		t.Fatal("must default off")
	}
}

// B-BR-DRIVER-PHOTO-06: the owned storage Service keeps its relay without a
// preview deadline; production and other buckets never relay.
func TestPrivateStorageRelay(t *testing.T) {
	owned := Config{Env: EnvStaging, DevelopmentStorageService: true, R2: &R2Config{Bucket: "abastevo-dev-photos"}}
	if !owned.PrivateStorageRelay() {
		t.Fatal("owned storage service must relay without a preview deadline")
	}
	// The live VPS runs the storage beside the API without the Service flag.
	host := Config{Env: EnvStaging, CanonicalHost: OwnedHost, R2: &R2Config{Bucket: "abastevo-dev-photos"}}
	if !host.PrivateStorageRelay() {
		t.Fatal("the owned host must relay its private bucket")
	}
	preview := Config{Env: EnvDevelopment, DevelopmentPhotoPreviewUntil: time.Now().Add(time.Hour), R2: &R2Config{Bucket: "abastevo-dev-photos"}}
	if !preview.PrivateStorageRelay() {
		t.Fatal("bounded preview must keep relaying")
	}
	for name, cfg := range map[string]Config{
		"none":       {Env: EnvStaging, CanonicalHost: "teste.abastevo.com.br", R2: &R2Config{Bucket: "abastevo-dev-photos"}},
		"production": {Env: EnvProduction, DevelopmentStorageService: true, R2: &R2Config{Bucket: "abastevo-dev-photos"}},
		"bucket":     {Env: EnvStaging, DevelopmentStorageService: true, R2: &R2Config{Bucket: "other"}},
		"no-storage": {Env: EnvStaging, DevelopmentStorageService: true},
	} {
		if cfg.PrivateStorageRelay() {
			t.Fatal("unsafe relay", name)
		}
	}
}
