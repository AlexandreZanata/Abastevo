package protocol_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// trackingRaw is operation n in exactly size bytes: its note grows up to the largest legal operation, and spaces do the
// rest.
func trackingRaw(t *testing.T, n, size int) string {
	t.Helper()
	seal := func(note int) string {
		return string(intakeVariant(t, func(value map[string]any) {
			value["operation_id"], value["payload"] = leanID(600+n), map[string]any{"note": strings.Repeat("a", note)}
		}).CanonicalBytes())
	}
	empty := len(seal(0))
	legal := min(size, protocol.MaxOperationBytes)
	if legal < empty {
		t.Fatalf("an operation needs %d bytes, not %d", empty, size)
	}
	raw := seal(legal - empty)
	if raw = "{" + strings.Repeat(" ", size-len(raw)) + raw[1:]; len(raw) != size {
		t.Fatalf("operation of %d bytes, not %d", len(raw), size)
	}
	return raw
}

// The model is in contracts/lean/Abastevo/Rules/TrackingOffline.lean: what one delivery may carry.
func TestLeanTrackingBatchLimits(t *testing.T) {
	type in struct{ Operations, Body, Operation, Depth, Count, Size, Last, Length int }
	plain := map[int]string{}
	leancontract.Replay(t, "tracking/batch-limits", func(c in) string {
		limits, err := protocol.NewLimits(c.Operations, c.Body, c.Operation, c.Depth)
		if err != nil {
			if !errors.Is(err, protocol.ErrInvalid) {
				t.Fatal(err)
			}
			return "CONFIGURATION"
		}
		if c.Operations == 50 && c.Body == 65536 && c.Operation == 8192 && c.Depth == 64 &&
			limits != protocol.DefaultLimits() {
			t.Error("the limits of the rule are not the ones without a configuration")
		}
		var operations []string
		for n := range c.Count {
			if n == c.Count-1 {
				operations = append(operations, trackingRaw(t, n, c.Last))
				continue
			}
			if plain[n] == "" {
				plain[n] = trackingRaw(t, n, 1200)
			}
			if operations = append(operations, plain[n]); c.Size != 1200 {
				t.Fatalf("the cases use operations of 1200 bytes, not %d", c.Size)
			}
		}
		body := `{"schema_version":1,"family_id":"` + leanID(9) + `","access_token":"synthetic","operations":[` +
			strings.Join(operations, ",") + `]}`
		if len(body) > c.Length {
			t.Fatalf("%+v: the body already has %d bytes", c, len(body))
		}
		batch, err := protocol.ParseBatch([]byte(body+strings.Repeat(" ", c.Length-len(body))), limits)
		if err == nil {
			_, err = protocol.Preflight(batch, intakeSource(t))
		}
		switch {
		case errors.Is(err, protocol.ErrLimit):
			return "LIMIT"
		case err != nil:
			return err.Error()
		}
		return "TAKEN"
	})
}
