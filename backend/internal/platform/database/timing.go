package database

import (
	"context"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/metrics"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SQL spans include result transfer and row consumption. The tracer ignores
// statements, arguments, errors, account IDs and pool configuration entirely.
type requestTracer struct{}
type spanKey struct{}
type span struct {
	start   time.Time
	request *metrics.RequestTime
}

func startSpan(ctx context.Context) context.Context {
	if t := metrics.Timing(ctx); t != nil {
		return context.WithValue(ctx, spanKey{}, span{time.Now(), t})
	}
	return ctx
}
func endSpan(ctx context.Context, stage metrics.Stage) {
	if s, ok := ctx.Value(spanKey{}).(span); ok {
		s.request.Add(stage, time.Since(s.start))
	}
}
func (requestTracer) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	return startSpan(ctx)
}
func (requestTracer) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireEndData) {
	endSpan(ctx, metrics.Acquire)
}
func (requestTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return startSpan(ctx)
}
func (requestTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	endSpan(ctx, metrics.Query)
}
func (requestTracer) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	return startSpan(ctx)
}
func (requestTracer) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (requestTracer) TraceBatchEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchEndData) {
	endSpan(ctx, metrics.Query)
}
func (requestTracer) TraceCopyFromStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceCopyFromStartData) context.Context {
	return startSpan(ctx)
}
func (requestTracer) TraceCopyFromEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceCopyFromEndData) {
	endSpan(ctx, metrics.Query)
}
