// Package application holds the helpdesk use cases (B-BR-HELP-01…10) and the
// ports they own. Transports map the errors; stores keep each limit inside the
// transaction that could break it.
package application

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrInvalid     = errors.New("helpdesk: invalid request")
	ErrAuth        = errors.New("helpdesk: authentication required")
	ErrForbidden   = errors.New("helpdesk: capability refused")
	ErrNotFound    = errors.New("helpdesk: not found")
	ErrConflict    = errors.New("helpdesk: conflict")
	ErrOpenLimit   = errors.New("helpdesk: too many reports not yet resolved")
	ErrTooLarge    = errors.New("helpdesk: file over the bound of its kind")
	ErrRateLimited = errors.New("helpdesk: rate limited")
	ErrStorageFull = errors.New("helpdesk: storage full")
	ErrUnavailable = errors.New("helpdesk: unavailable")
	// ErrCollision marks a generated value that already exists.
	ErrCollision = errors.New("helpdesk: generated value already in use")
)

// outage keeps the storage error behind ErrUnavailable, so that the log can
// name its class. Its text may hold a signed address: never write it anywhere.
func outage(cause error) error { return fmt.Errorf("%w: %w", ErrUnavailable, cause) }

// Wait is a refusal that ends by itself after a while.
type Wait struct {
	Err   error
	After time.Duration
}

func (w Wait) Error() string { return w.Err.Error() }

func (w Wait) Unwrap() error { return w.Err }
