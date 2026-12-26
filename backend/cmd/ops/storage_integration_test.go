//go:build integration

package main

import (
	"os"
	"strings"
	"testing"
)

// The disposable storage is shared, so the check may only touch its own files.
func TestStorageCheckOnTheDisposableStorage(t *testing.T) {
	vars := map[string]string{}
	for _, name := range []string{"ENDPOINT", "BUCKET", "REGION", "ACCESS_KEY_ID", "SECRET_ACCESS_KEY"} {
		value := os.Getenv("ANPFUEL_TEST_STORAGE_" + name)
		if value == "" {
			t.Fatalf("ANPFUEL_TEST_STORAGE_%s is required", name)
		}
		vars["ANPFUEL_STORAGE_"+name] = value
	}
	out, err := storageCommand(t, vars, "check")
	if err != nil || strings.Contains(out, "FAIL") || !strings.Contains(out, "ok   delete") {
		t.Fatalf("%v\n%s", err, out)
	}
	vars["ANPFUEL_STORAGE_SECRET_ACCESS_KEY"] = "another-secret"
	if out, err = storageCommand(t, vars, "check"); err == nil || !strings.Contains(out, "FAIL write") {
		t.Fatalf("another secret: %v\n%s", err, out)
	}
}
