package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Pilot.lean.
func TestLeanEmp6PilotOperation(t *testing.T) {
	type in struct {
		Type        string
		Attachments int
		Payload     json.RawMessage
	}
	id := func(n int) string { return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n) }
	const origin = "https://api.example.invalid"
	binding, err := protocol.NewBinding(id(1), origin, id(65))
	if err != nil {
		t.Fatal(err)
	}
	leancontract.Replay(t, "emp6/pilot-operation", func(c in) bool {
		files := []map[string]any{}
		for n := range c.Attachments {
			files = append(files, map[string]any{"id": id(70 + n), "sha256": strings.Repeat("a", 64), "bytes": 10,
				"mime": "image/jpeg"})
		}
		raw, err := json.Marshal(map[string]any{"schema_version": 1, "operation_id": id(9), "owner_account_id": id(1),
			"api_origin": origin,
			"org_id":     id(65), "membership_id": id(3), "enrollment_id": id(4), "type": c.Type, "operation_schema": 1,
			"entity":      map[string]any{"type": "synthetic", "id": id(5), "expected_revision": nil},
			"occurred_at": "2026-11-13T12:00:00Z", "entry_zone": "America/Cuiaba", "device_offset_seconds": -14400,
			"depends_on": []string{}, "soft_references": []string{}, "attachments": files, "payload": c.Payload})
		if err != nil {
			t.Fatal(err)
		}
		operation, err := protocol.Seal(raw, binding)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		return excludedFromPilot(operation)
	})
}
