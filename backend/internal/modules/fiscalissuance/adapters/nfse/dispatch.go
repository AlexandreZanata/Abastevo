package nfse

import (
	"context"
	"encoding/json"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

// ExchangeDPS performs exactly one worker action. The caller has already
// persisted the intent and must keep the returned evidence private.
func (c *Client) ExchangeDPS(ctx context.Context, signed []byte, lookup bool) (dispatch.State, []byte) {
	if c == nil || c.http == nil || missing(c.http.Transport) || missing(c.validator) || !current(c.leaf) ||
		missing(ctx) || ctx.Err() != nil || len(signed) == 0 || len(signed) > maxXML {
		return dispatch.Uncertain, nil
	}
	exchange := c.Submit
	if lookup {
		exchange = c.Reconcile
	}
	result, err := exchange(ctx, signed)
	if err == nil && len(result.XML) > 0 && len(result.XML) <= maxXML {
		// Submit and Reconcile return the verified, decompressed original.
		return dispatch.Matched, result.XML
	}
	// Only Submit can correlate a definitive refusal to this DPS. Neither
	// a missing lookup nor a duplicate proves that the original failed.
	if denied, ok := err.(*Rejection); ok && !lookup {
		if raw := rejectionEvidence(denied); raw != nil {
			return dispatch.Rejected, raw
		}
	}
	return dispatch.Uncertain, nil
}

func rejectionEvidence(r *Rejection) []byte {
	if r == nil || r.ProcessedAt.IsZero() || len(r.Codes) == 0 {
		return nil
	}
	// Use the same closed list as the wire decoder. Never retain authority
	// descriptions, identifiers or additional fields from a future error type.
	check := reply{Errors: make([]message, 1)}
	for _, code := range r.Codes {
		check.Errors[0].Code = code
		if !check.definitive() {
			return nil
		}
	}
	raw, err := json.Marshal(struct {
		Codes       []string  `json:"codes"`
		ProcessedAt time.Time `json:"processed_at"`
	}{r.Codes, r.ProcessedAt})
	if err != nil || len(raw) > maxXML {
		return nil
	}
	return raw
}
