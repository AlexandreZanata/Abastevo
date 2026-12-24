package domain

import (
	"errors"
	"time"
)

// Account data export (B-BR-EXP-01…11): the document of one account, built in
// parts and downloadable for DownloadTTL. It is a record of its own; the
// signed contributor export of BUC-007 keeps privacy_requests.
const (
	AccountExportFormat = "account-export-v1"

	// Bounds of one document. Parts and pages keep memory flat.
	AccountExportChunkBytes = 256 << 10
	AccountExportPageSize   = 200
	AccountExportMaxRows    = 20_000
	AccountExportMaxBytes   = 32 << 20

	// AccountExportDailyLimit counts the requests created in any window that
	// did not fail.
	AccountExportDailyLimit = 3
	AccountExportWindow     = 24 * time.Hour
	// AccountExportStale ends a build that never finished, so it stops
	// blocking the next request.
	AccountExportStale = time.Hour
	// AccountExportRowTTL is how long a request row is kept.
	AccountExportRowTTL = 30 * 24 * time.Hour
)

// ErrExportGone marks a build whose request no longer accepts bytes: the
// account was deleted or another delivery finished first.
var ErrExportGone = errors.New("privacy: account export no longer open")

// ExportLimitError refuses a request above the daily limit.
type ExportLimitError struct{ RetryAfter time.Duration }

func (ExportLimitError) Error() string { return "privacy: account export limit reached" }

// AccountExport is one request of an account and its outcome. Attempt names
// the delivery whose parts form the document.
type AccountExport struct {
	ID          string
	AccountID   string
	Status      string
	Attempt     string
	SHA256      string
	SizeBytes   int64
	Chunks      int
	RequestedAt time.Time
	ReadyAt     time.Time
	ExpiresAt   time.Time
}

// Downloadable says whether the bytes may still leave the server. Chunks is
// zero after a newer export or the retention run removed them.
func (e AccountExport) Downloadable(now time.Time) error {
	if e.Status != StatusReady {
		return ErrBadState
	}
	if e.Chunks == 0 || !now.Before(e.ExpiresAt) {
		return ErrExpired
	}
	return nil
}

// Abandoned says whether an open request has outlived its build (EXP-02). It
// reads as failed from then on, before anything rewrites the row.
func (e AccountExport) Abandoned(now time.Time) bool {
	return e.Status == StatusRequested && !now.Before(e.RequestedAt.Add(AccountExportStale))
}
