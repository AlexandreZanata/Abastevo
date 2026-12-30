package adapters

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"strconv"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// The Stripe SDK authenticates the original bytes first. The receipt separately
// compares the entire signed object except for Stripe's delivery counter.
// DecodeJSON checks duplicate keys (including case aliases), depth and trailing
// data before calling UnmarshalJSON. Preserve number literals during sorting.
type receiptObject map[string]any

func (o *receiptObject) UnmarshalJSON(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode((*map[string]any)(o))
}

func receiptDigest(raw []byte) ([]byte, error) {
	var event receiptObject
	if httpapi.DecodeJSON(raw, &event) != nil || !losslessStrings(raw) {
		return nil, domain.ErrConflict
	}
	if count, present := event["pending_webhooks"]; present {
		n, ok := count.(json.Number)
		value, err := n.Int64()
		if !ok || err != nil || value < 0 {
			return nil, domain.ErrConflict
		}
		delete(event, "pending_webhooks")
	}
	canonical, err := json.Marshal(event)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(canonical)
	return sum[:], nil
}

// On syntactically valid JSON, refuse invalid UTF-8 and unpaired surrogate
// escapes before encoding/json can collapse different strings into U+FFFD.
func losslessStrings(raw []byte) bool {
	if !utf8.Valid(raw) {
		return false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if i >= len(raw) {
			return false
		}
		if raw[i] != 'u' {
			continue
		}
		if i+5 > len(raw) {
			return false
		}
		code, err := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		if err != nil {
			return false
		}
		i += 4
		if code < 0xd800 || code > 0xdfff {
			continue
		}
		if code > 0xdbff || i+7 > len(raw) || string(raw[i+1:i+3]) != "\\u" {
			return false
		}
		trail, err := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
		if err != nil || trail < 0xdc00 || trail > 0xdfff {
			return false
		}
		i += 6
	}
	return true
}
