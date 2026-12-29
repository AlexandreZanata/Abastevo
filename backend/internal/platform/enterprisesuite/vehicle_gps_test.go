package enterprisesuite

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

func TestVehicleGPSConfigRequiresPrivateBoundFile(t *testing.T) {
	const id = "a3000000-0000-4000-8000-000000000001"
	valid := strings.ReplaceAll(`{
  "purpose":"vehicle-gps-v2","organization_id":"ID","connection_id":"ID",
  "approval_id":"ID","approval_revision":1,"credential_ref":"ID",
  "asset_id":"ID","provider_code":"synthetic-test","key_hex":"KEY",
  "database":{"user":"synthetic","password":"private-fixture","name":"synthetic","port":5432}
 }`, "ID", id)
	valid = strings.Replace(valid, "KEY", strings.Repeat("a5", 32), 1)
	dir := t.TempDir()
	path := filepath.Join(dir, "binding.json")
	write := func(value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	reject := func(name string) {
		t.Helper()
		_, err := readVehicleGPSConfig(name)
		if err == nil || strings.Contains(err.Error(), "private-fixture") || strings.Contains(err.Error(), dir) {
			t.Fatal("unsafe configuration or diagnostic")
		}
	}
	for _, bad := range []string{
		valid + "{}",
		strings.Replace(valid, "vehicle-gps-v2", "quality-v1", 1),
		strings.Replace(valid, `"approval_revision":1`, `"approval_revision":0`, 1),
		strings.Replace(valid, `"credential_ref":"`+id+`"`, `"credential_ref":""`, 1),
		strings.Replace(valid, `"organization_id"`, `"unapproved_field"`, 1),
		strings.Replace(valid, `"connection_id"`, `"connection_id":"`+id+`","connection_id"`, 1),
		strings.Replace(valid, `"port"`, `"host":"outside.invalid","port"`, 1),
		strings.Replace(valid, "private-fixture", "", 1),
		strings.Replace(valid, strings.Repeat("a5", 32), strings.Repeat("00", 32), 1),
		strings.Replace(valid, strings.Repeat("a5", 32), "abcd", 1),
		valid + strings.Repeat(" ", 16<<10),
	} {
		write(bad)
		reject(path)
	}
	write(valid)
	if _, err := readVehicleGPSConfig(path); err != nil {
		t.Fatal("valid private configuration refused")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	reject(link)
	reject(dir)
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	reject(path)
}

func TestVehicleGPSWirePreservesSignedBytesAndBoundsInput(t *testing.T) {
	tag := strings.Repeat("12", 32)
	payload := []byte("{\n  \"schema_version\" : 2\n}\n")
	wire := append([]byte(tag+"\n"), payload...)
	sig, raw, err := readVehicleGPSBatch(bytes.NewReader(wire))
	if err != nil || sig != tag || !bytes.Equal(raw, payload) {
		t.Fatal("changed signed message")
	}
	for _, bad := range []string{"", tag + "\n", tag + " {}", tag + "\r\n{}", strings.Repeat("x", 64) + "\n{}", tag + "\n" + strings.Repeat(" ", orgapi.MaxBodyBytes+1)} {
		if _, _, err := readVehicleGPSBatch(strings.NewReader(bad)); err == nil {
			t.Fatal("malformed message accepted")
		}
	}
}
