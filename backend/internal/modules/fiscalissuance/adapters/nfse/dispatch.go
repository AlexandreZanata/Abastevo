package nfse

import (
	"context"
	"net/http"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

// ExchangeDPS performs exactly one worker action. The caller has already
// persisted the intent and must keep the returned evidence private.
func (c *Client) ExchangeDPS(ctx context.Context, signed []byte, lookup bool) (dispatch.State, []byte) {
	if c == nil || c.http == nil || missing(c.http.Transport) || missing(c.validator) || !current(c.leaf) ||
		missing(ctx) || ctx.Err() != nil || len(signed) == 0 || len(signed) > maxXML {
		return dispatch.Uncertain, nil
	}
	exchange := c.submit
	if lookup {
		exchange = c.reconcile
	}
	var seen header
	result, err := exchange(ctx, signed, &seen)
	if err == nil && len(result.XML) > 0 && len(result.XML) <= maxXML {
		// Submit and Reconcile return the verified, decompressed original.
		h := header{Kind: kindDocument, Route: seen.Route, Status: seen.Status, ProcessedAt: result.ProcessedAt, Alerts: result.AlertCodes}
		if raw := h.seal(result.XML); raw != nil {
			return dispatch.Matched, raw
		}
		// Metadata must never cost the document (B-BR-FIS-124).
		return dispatch.Matched, result.XML
	}
	// Only Submit can correlate a definitive refusal to this DPS. Neither
	// a missing lookup nor a duplicate proves that the original failed.
	if denied, ok := err.(*Rejection); ok && !lookup {
		h := header{Kind: kindRefusal, Route: routeSubmit, Status: http.StatusBadRequest, ProcessedAt: denied.ProcessedAt, Codes: denied.Codes}
		if raw := h.seal(nil); raw != nil {
			return dispatch.Rejected, raw
		}
	}
	// A correlated reply without a decision stays private evidence. The
	// journal keeps the same next action with or without it (B-BR-FIS-125).
	return dispatch.Uncertain, seen.seal(nil)
}
