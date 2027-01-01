package protocol_test

import (
	"errors"
	"testing"

	sync "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// BR-TIME-006 / VAL-23: v2 envelopes carry a canonical untrusted device clock
// sample; v1 stays unchanged and the two shapes never mix.
func TestBatchDeviceSentAtIsVersionedAndCanonical(t *testing.T) {
	const family = "7b0e2a54-0000-4000-8000-000000000010"
	v1 := `{"schema_version":1,"family_id":"` + family + `","access_token":"synthetic","operations":[]}`
	batch, err := sync.ParseBatch([]byte(v1))
	if err != nil || batch.DeviceSentAt() != "" {
		t.Fatal("v1 batch", batch.DeviceSentAt(), err)
	}
	v2 := `{"schema_version":2,"family_id":"` + family + `","access_token":"synthetic","device_sent_at":"2027-01-01T12:00:00Z","operations":[]}`
	batch, err = sync.ParseBatch([]byte(v2))
	if err != nil || batch.DeviceSentAt() != "2027-01-01T12:00:00Z" {
		t.Fatal("v2 batch", batch.DeviceSentAt(), err)
	}
	for name, raw := range map[string]string{
		"v1 with sample":        `{"schema_version":1,"family_id":"` + family + `","access_token":"synthetic","device_sent_at":"2027-01-01T12:00:00Z","operations":[]}`,
		"v2 without sample":     `{"schema_version":2,"family_id":"` + family + `","access_token":"synthetic","operations":[]}`,
		"v2 offset instant":     `{"schema_version":2,"family_id":"` + family + `","access_token":"synthetic","device_sent_at":"2027-01-01T08:00:00-04:00","operations":[]}`,
		"v2 fractional instant": `{"schema_version":2,"family_id":"` + family + `","access_token":"synthetic","device_sent_at":"2027-01-01T12:00:00.000Z","operations":[]}`,
		"v2 empty sample":       `{"schema_version":2,"family_id":"` + family + `","access_token":"synthetic","device_sent_at":"","operations":[]}`,
		"v3":                    `{"schema_version":3,"family_id":"` + family + `","access_token":"synthetic","device_sent_at":"2027-01-01T12:00:00Z","operations":[]}`,
	} {
		if _, err := sync.ParseBatch([]byte(raw)); !errors.Is(err, sync.ErrInvalid) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
}
