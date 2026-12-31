package httpapi

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"

	"github.com/jackc/pgx/v5/pgconn"
)

// Classes of a failure that has no SQLSTATE.
const (
	FailureTimeout    = "timeout"
	FailureConnection = "connection"
	FailureUnknown    = "unknown"
)

type failureKey struct{}

// failureNote holds only a class, so no text of an error can reach a log.
type failureNote struct {
	mu       sync.Mutex
	class    string
	expected bool
}

// WithFailureNote gives a request the place where NoteFailure writes.
func WithFailureNote(ctx context.Context) context.Context {
	return context.WithValue(ctx, failureKey{}, &failureNote{})
}

// NoteFailure keeps the class of the error behind an answer, for the log record
// of the request. The first known class stays. It does nothing without an error
// or without WithFailureNote.
func NoteFailure(ctx context.Context, err error) {
	note, ok := ctx.Value(failureKey{}).(*failureNote)
	if !ok || err == nil {
		return
	}
	class := failureClass(err)
	note.mu.Lock()
	defer note.mu.Unlock()
	if note.class == "" || note.class == FailureUnknown {
		note.class = class
	}
}

// NoteExpected says that a 5xx answer is meant, as when a page is switched off.
// A failure that is noted as well still counts.
func NoteExpected(ctx context.Context) {
	if note, ok := ctx.Value(failureKey{}).(*failureNote); ok {
		note.mu.Lock()
		defer note.mu.Unlock()
		note.expected = true
	}
}

// ExpectedAnswer tells whether NoteExpected was called for the request.
func ExpectedAnswer(ctx context.Context) bool {
	note, ok := ctx.Value(failureKey{}).(*failureNote)
	if !ok {
		return false
	}
	note.mu.Lock()
	defer note.mu.Unlock()
	return note.expected
}

// NotedFailure returns the class that NoteFailure kept, or an empty text.
func NotedFailure(ctx context.Context) string {
	note, ok := ctx.Value(failureKey{}).(*failureNote)
	if !ok {
		return ""
	}
	note.mu.Lock()
	defer note.mu.Unlock()
	return note.class
}

func failureClass(err error) string {
	var recognised FailureClass
	if errors.As(err, &recognised) {
		return string(recognised)
	}
	var database *pgconn.PgError
	if errors.As(err, &database) && validSQLState(database.Code) {
		return database.Code
	}
	var network net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &network) && network.Timeout()) {
		return FailureTimeout
	}
	var connect *pgconn.ConnectError
	var socket *net.OpError
	var name *net.DNSError
	if errors.As(err, &connect) || errors.As(err, &socket) || errors.As(err, &name) ||
		errors.Is(err, pgconn.ErrConnClosed) || errors.Is(err, net.ErrClosed) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return FailureConnection
	}
	return FailureUnknown
}

// validSQLState accepts only the shape of the standard: five digits or capital
// letters.
func validSQLState(code string) bool {
	if len(code) != 5 {
		return false
	}
	for _, c := range []byte(code) {
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}
