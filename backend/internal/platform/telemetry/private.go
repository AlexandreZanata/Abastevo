package telemetry

import (
	"context"
	"log/slog"
	"time"
)

// ContextWithPrivateRequest strips arbitrary fields from generic logger calls.
// Transport must mark the context before invoking any private handler/recovery.
func ContextWithPrivateRequest(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxPrivateRequest, true)
}

// ContextWithServerRequest is for transport-assigned correlation only, never
// directly for an inbound header. Generic client/job contexts remain untrusted.
func ContextWithServerRequest(ctx context.Context, id string) context.Context {
	return context.WithValue(ContextWithRequest(ctx, id), ctxServerRequestID, id)
}

func privateRequest(ctx context.Context) bool {
	private, _ := ctx.Value(ctxPrivateRequest).(bool)
	return private
}

func (l *Logger) privateAttrs(ctx context.Context, code string) []any {
	attrs := []any{slog.String("code", code)}
	if id, _ := ctx.Value(ctxServerRequestID).(string); id != "" {
		attrs = append(attrs, slog.String("request_id", id))
	}
	return attrs
}

// HTTPMethod folds arbitrary wire verbs into a bounded telemetry vocabulary.
func HTTPMethod(method string) string {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return method
	default:
		return "OTHER"
	}
}

// Panic is the transport-owned record of a crashed handler: where it happened
// and the Go type of its cause. The value may hold personal data, so it never
// gets here; route follows the rule of Request.
func (l *Logger) Panic(ctx context.Context, method, route, cause string, frames []string) {
	fields := []any{slog.String("method", HTTPMethod(method)), slog.String("route", route),
		slog.String("cause", cause), slog.Any("frames", frames)}
	if !privateRequest(ctx) {
		l.Error(ctx, "http.panic", "handler panicked", fields...)
		return
	}
	l.root.Log(ctx, slog.LevelError, "handler panicked", append(l.privateAttrs(ctx, "http.panic"), fields...)...)
}

// Slow is the transport-owned warning for a request that took long; its
// fields follow the rules of Request.
func (l *Logger) Slow(ctx context.Context, method, route string, status int, elapsed time.Duration) {
	fields := []any{slog.String("method", HTTPMethod(method)), slog.String("route", route),
		slog.Int("status", status), slog.Int64("duration_ms", elapsed.Milliseconds())}
	if !privateRequest(ctx) {
		l.Warn(ctx, "http.slow", "slow request", fields...)
		return
	}
	l.root.Log(ctx, slog.LevelWarn, "slow request", append(l.privateAttrs(ctx, "http.slow"), fields...)...)
}

// Request is the transport-owned access record. route must be the matched
// source template or "unmatched", never the raw URL. Generic private Info/
// Warn/Error calls cannot supply these fields or inherit bound-route values.
func (l *Logger) Request(ctx context.Context, method, route string, status int, elapsed time.Duration) {
	fields := []any{slog.String("method", method), slog.String("route", route),
		slog.Int("status", status), slog.Int64("duration_ms", elapsed.Milliseconds())}
	if !privateRequest(ctx) {
		l.Info(ctx, "http.request", "request served", fields...)
		return
	}
	fields[0] = slog.String("method", HTTPMethod(method))
	l.root.Log(ctx, slog.LevelInfo, "request served", append(l.privateAttrs(ctx, "http.request"), fields...)...)
}
