package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestNoteFailureKeepsOnlyTheClass(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"no error":         {nil, ""},
		"database refusal": {fmt.Errorf("private value: %w", &pgconn.PgError{Code: "42501", Message: "private value"}), "42501"},
		"next to another":  {fmt.Errorf("%w: %w", errors.New("unavailable"), &pgconn.PgError{Code: "57014"}), "57014"},
		"odd state":        {&pgconn.PgError{Code: "value"}, FailureUnknown},
		"long state":       {&pgconn.PgError{Code: "42501X"}, FailureUnknown},
		"deadline":         {fmt.Errorf("query: %w", context.DeadlineExceeded), FailureTimeout},
		"slow network":     {&net.DNSError{IsTimeout: true}, FailureTimeout},
		"refused":          {fmt.Errorf("dial: %w", refused), FailureConnection},
		"unknown host":     {&net.DNSError{Name: "private.example"}, FailureConnection},
		"closed":           {fmt.Errorf("query: %w", pgconn.ErrConnClosed), FailureConnection},
		"cut":              {fmt.Errorf("read: %w", io.ErrUnexpectedEOF), FailureConnection},
		"other":            {errors.New("private value"), FailureUnknown},
		"recognised":       {fmt.Errorf("private value: %w", FailureClass("mismatch")), "mismatch"},
	} {
		ctx := WithFailureNote(t.Context())
		NoteFailure(ctx, tc.err)
		if got := NotedFailure(ctx); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestTheFirstKnownClassStays(t *testing.T) {
	ctx := WithFailureNote(t.Context())
	for _, err := range []error{errors.New("other"), context.DeadlineExceeded, &pgconn.PgError{Code: "42501"}} {
		NoteFailure(ctx, err)
	}
	if got := NotedFailure(ctx); got != FailureTimeout {
		t.Fatalf("%q", got)
	}
}

func TestNoteFailureWithoutAPlaceDoesNothing(t *testing.T) {
	NoteFailure(t.Context(), errors.New("other"))
	if got := NotedFailure(t.Context()); got != "" {
		t.Fatalf("%q", got)
	}
}
