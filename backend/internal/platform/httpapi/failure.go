package httpapi

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// Placeholder with the names of the shared failure note, so that this branch
// compiles alone. The merge keeps the real file.
type failureKey struct{}

// WithFailureNote gives a request the place where NoteFailure writes.
func WithFailureNote(ctx context.Context) context.Context {
	return context.WithValue(ctx, failureKey{}, new(string))
}

// NoteFailure keeps the class of the error behind an answer, never its text.
func NoteFailure(ctx context.Context, err error) {
	note, ok := ctx.Value(failureKey{}).(*string)
	if !ok || err == nil {
		return
	}
	*note = "unknown"
	var database *pgconn.PgError
	if errors.As(err, &database) {
		*note = database.Code
	}
}

// NotedFailure returns the class that NoteFailure kept, or an empty text.
func NotedFailure(ctx context.Context) string {
	if note, ok := ctx.Value(failureKey{}).(*string); ok {
		return *note
	}
	return ""
}
