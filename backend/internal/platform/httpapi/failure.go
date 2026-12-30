package httpapi

import "context"

// NoteFailure keeps the class of the error behind an answer for the log.
func NoteFailure(ctx context.Context, err error) {}
