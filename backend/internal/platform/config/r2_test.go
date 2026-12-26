package config

import (
	"strings"
	"testing"
)

func r2Vars(vars map[string]string) map[string]string {
	return vars
}

func TestR2UnsetDisablesStorage(t *testing.T) {
	cfg, err := load(envFunc(r2Vars(map[string]string{})))
	if err != nil {
		t.Fatalf("load = %v", err)
	}
	if cfg.R2 != nil {
		t.Errorf("R2 = %+v, want disabled", cfg.R2)
	}
}

func TestR2FullConfigParses(t *testing.T) {
	cfg, err := load(envFunc(r2Vars(map[string]string{
		keyR2Endpoint: "https://xxx.r2.cloudflarestorage.com",
		keyR2Bucket:   "anpfuel-quarantine",
		keyR2Access:   "access-id",
		keyR2Secret:   "secret-value-32-bytes-long-placeholder",
	})))
	if err != nil {
		t.Fatalf("load = %v", err)
	}
	if cfg.R2 == nil {
		t.Fatal("R2 missing")
	}
	if cfg.R2.Region != "auto" || cfg.R2.Bucket != "anpfuel-quarantine" {
		t.Errorf("R2 = %+v", cfg.R2)
	}
	if cfg.R2.SecretAccessKey != "secret-value-32-bytes-long-placeholder" {
		t.Error("secret not retained")
	}
}

func TestR2LoopbackHTTPAllowed(t *testing.T) {
	_, err := load(envFunc(r2Vars(map[string]string{
		keyR2Endpoint: "http://127.0.0.1:9000",
		keyR2Bucket:   "anpfuel-quarantine",
		keyR2Access:   "minioadmin",
		keyR2Secret:   "minioadmin-secret-value-long-enough",
	})))
	if err != nil {
		t.Errorf("loopback endpoint rejected: %v", err)
	}
}

func TestR2PartialAndInsecureRefuse(t *testing.T) {
	secret := "super-secret-value-never-logged"
	cases := map[string]map[string]string{
		"endpoint-only": {
			keyR2Endpoint: "https://xxx.r2.cloudflarestorage.com",
		},
		"missing-secret": {
			keyR2Endpoint: "https://xxx.r2.cloudflarestorage.com",
			keyR2Bucket:   "anpfuel-quarantine",
			keyR2Access:   "access-id",
		},
		"plain-http": {
			keyR2Endpoint: "http://objects.example.com",
			keyR2Bucket:   "anpfuel-quarantine",
			keyR2Access:   "access-id",
			keyR2Secret:   secret,
		},
		"credentials-in-url": {
			keyR2Endpoint: "https://user:pass@xxx.r2.cloudflarestorage.com",
			keyR2Bucket:   "anpfuel-quarantine",
			keyR2Access:   "access-id",
			keyR2Secret:   secret,
		},
	}
	for name, vars := range cases {
		if name == "plain-http" || name == "credentials-in-url" {
			vars[keyR2Secret] = secret
		}
		_, err := load(envFunc(vars))
		if err == nil {
			t.Errorf("%s accepted", name)
			continue
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("%s error leaks secret: %v", name, err)
		}
	}
}

func TestR2LogValueHidesSecret(t *testing.T) {
	cfg, err := load(envFunc(r2Vars(map[string]string{
		keyR2Endpoint: "https://xxx.r2.cloudflarestorage.com",
		keyR2Bucket:   "anpfuel-quarantine",
		keyR2Access:   "access-id",
		keyR2Secret:   "super-secret-value-never-logged",
	})))
	if err != nil {
		t.Fatal(err)
	}
	rendered := cfg.LogValue().String()
	if strings.Contains(rendered, "super-secret-value-never-logged") {
		t.Errorf("LogValue leaks secret: %s", rendered)
	}
}

func TestR2InternalEndpointIsOptionalAndStaysInternal(t *testing.T) {
	loadInternal := func(value string) (*R2Config, error) {
		cfg, err := load(envFunc(r2Vars(map[string]string{
			keyR2Endpoint: "https://photos.example.invalid", keyR2Bucket: "private-photos",
			keyR2Access: "access-id", keyR2Secret: "secret-value-32-bytes-long-placeholder", keyR2Internal: value,
		})))
		return cfg.R2, err
	}
	for raw, want := range map[string]string{
		"":                             "",
		"http://photo-storage:9000":    "http://photo-storage:9000",
		"http://photo-storage:9000/":   "http://photo-storage:9000",
		"https://photos.internal:9443": "https://photos.internal:9443",
	} {
		r2, err := loadInternal(raw)
		if err != nil || r2.InternalEndpoint != want || r2.Endpoint != "https://photos.example.invalid" {
			t.Errorf("%q = %+v, %v", raw, r2, err)
		}
	}
	for _, raw := range []string{
		"http://photos.example.invalid", "http://203.0.113.7:9000", "http://2130706433:9000", "http://[::1]:9000",
		"http://user:secret@photo-storage:9000", "http://photo-storage:9000/bucket", "http://photo-storage?x=1",
		"http://photo-storage:9000#x", "http://-photo:9000", "http://:9000", "photo-storage:9000", "ftp://photo-storage", "https://",
	} {
		if _, err := loadInternal(raw); err == nil {
			t.Errorf("%q accepted", raw)
		} else if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "photo-storage") {
			t.Errorf("error repeats the value: %v", err)
		}
	}
	// Alone it is a half-configured storage, like every other key.
	if _, err := load(envFunc(r2Vars(map[string]string{keyR2Internal: "http://photo-storage:9000"}))); err == nil {
		t.Error("internal endpoint accepted without storage")
	}
}

func externalVars(changes map[string]string) map[string]string {
	vars := map[string]string{
		keyStorageEndpoint: "https://s3.example-region-1.example.invalid", keyStorageBucket: "photos-elsewhere",
		keyStorageRegion: "example-region-1", keyStorageAccess: "external-id", keyStorageSecret: "external-secret-never-shown",
	}
	for name, value := range changes {
		vars[name] = value
	}
	return vars
}

func ownVars() map[string]string {
	return map[string]string{
		keyR2Endpoint: "https://photos.example.invalid", keyR2Bucket: "abastevo-dev-photos", keyR2Region: "own-region",
		keyR2Access: "own-id", keyR2Secret: "own-secret-never-shown", keyR2Internal: "http://photo-storage:9000",
	}
}

// Without the external block nothing changes, and an empty value is absent,
// as an optional Secret leaves it.
func TestExternalStorageIsOffUntilItsBlockIsSet(t *testing.T) {
	vars := ownVars()
	for _, name := range storageKeys {
		vars[name] = ""
	}
	cfg, err := load(envFunc(vars))
	if err != nil {
		t.Fatal(err)
	}
	want := R2Config{Endpoint: "https://photos.example.invalid", InternalEndpoint: "http://photo-storage:9000",
		Bucket: "abastevo-dev-photos", Region: "own-region", AccessKeyID: "own-id", SecretAccessKey: "own-secret-never-shown"}
	if *cfg.R2 != want {
		t.Errorf("R2 = %+v", cfg.R2)
	}
}

// The external block replaces the other one as a whole. An internal address
// that stayed would send requests signed for the service to the own storage.
func TestExternalStorageReplacesTheWholeOwnBlock(t *testing.T) {
	want := R2Config{Endpoint: "https://s3.example-region-1.example.invalid", Bucket: "photos-elsewhere",
		Region: "example-region-1", AccessKeyID: "external-id", SecretAccessKey: "external-secret-never-shown"}
	broken := ownVars()
	delete(broken, keyR2Secret)
	for name, own := range map[string]map[string]string{"alone": {}, "beside the own block": ownVars(), "beside a broken own block": broken} {
		vars := externalVars(own)
		vars[keyStorageEndpoint] += "/"
		vars["ANPFUEL_DEV_STORAGE_SERVICE"] = "true"
		cfg, err := load(envFunc(vars))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if cfg.R2 == nil || *cfg.R2 != want {
			t.Fatalf("%s: %+v", name, cfg.R2)
		}
		if cfg.PrivateStorageRelay() {
			t.Errorf("%s: the API relays requests for a service it does not own", name)
		}
		if text := cfg.LogValue().String(); strings.Contains(text, "never-shown") || !strings.Contains(text, "photos-elsewhere") {
			t.Errorf("%s: log = %s", name, text)
		}
	}
}

func TestExternalStorageRefusesAnIncompleteOrUnsafeBlock(t *testing.T) {
	refused := map[string][]string{
		keyStorageEndpoint: {"", "http://s3.example.invalid", "s3.example.invalid", "ftp://s3.example.invalid", "https://",
			"https://user:never-shown@s3.example.invalid", "https://s3.example.invalid/photos", "https://s3.example.invalid//",
			"https://s3.example.invalid?x=1", "https://s3.example.invalid?", "https://s3.example.invalid#x", "https://s3.example.invalid\n"},
		// The own bucket's name would turn the relay of the API on.
		keyStorageBucket: {"", "abastevo-dev-photos", "Photos", "ab", "photos/elsewhere", "-photos", "photos-", " photos-elsewhere"},
		keyStorageRegion: {"", " ", "example-region-1\n"},
		keyStorageAccess: {"", "external-id\n"},
		keyStorageSecret: {"", "external-secret-never-shown\n"},
	}
	for name, values := range refused {
		for _, value := range values {
			vars := externalVars(map[string]string{name: value})
			for own, set := range ownVars() {
				vars[own] = set
			}
			cfg, err := load(envFunc(vars))
			if err == nil {
				t.Errorf("%s=%q accepted: %+v", name, value, cfg.R2)
			} else if !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "never-shown") {
				t.Errorf("%s=%q: %v", name, value, err)
			}
		}
	}
	for _, value := range []string{"http://127.0.0.1:9000", "http://localhost:9000", "http://[::1]:9000"} {
		if _, err := load(envFunc(externalVars(map[string]string{keyStorageEndpoint: value}))); err != nil {
			t.Errorf("loopback emulator %q: %v", value, err)
		}
	}
}

// The commands that compare two storages need both blocks and no database.
func TestLoadStoragesReturnsBothBlocks(t *testing.T) {
	read := func(vars map[string]string) (*R2Config, *R2Config, error) {
		return LoadStorages(func(name string) string { return vars[name] })
	}
	own, external, err := read(externalVars(ownVars()))
	if err != nil || own.Bucket != "abastevo-dev-photos" || own.InternalEndpoint != "http://photo-storage:9000" ||
		external.Bucket != "photos-elsewhere" || external.InternalEndpoint != "" {
		t.Errorf("both: %+v, %+v, %v", own, external, err)
	}
	if own, external, err = read(ownVars()); err != nil || own == nil || external != nil {
		t.Errorf("own only: %+v, %+v, %v", own, external, err)
	}
	if own, external, err = read(externalVars(nil)); err != nil || own != nil || external == nil {
		t.Errorf("external only: %+v, %+v, %v", own, external, err)
	}
	broken := externalVars(ownVars())
	delete(broken, keyR2Bucket)
	if _, _, err = read(broken); err == nil || !strings.Contains(err.Error(), keyR2Bucket) {
		t.Errorf("a command must not work with half of a block: %v", err)
	}
}
