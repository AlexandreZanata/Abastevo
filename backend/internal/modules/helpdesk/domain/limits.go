package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Account limits (B-BR-HELP-01, -03 and -05).
const (
	MaxOpenReports       = 3
	MaxNewReports        = 10
	NewReportsWindow     = 30 * 24 * time.Hour
	MaxMessagesPerWindow = 30
	MessagesWindow       = time.Hour
	MaxMessagesPerReport = 200
	MaxReservations      = 20
	ReservationsWindow   = time.Hour
	MaxBytesPerWindow    = 100 << 20
	BytesWindow          = 24 * time.Hour
	MaxStoredBytes       = 150 << 20
	DefaultBudgetBytes   = 5 << 30
	BudgetWarnPercent    = 80
	FilesKeptAtMost      = 180 * 24 * time.Hour
	MaxProcessedBytes    = MaxRecordingBytes
	MaxProcessedPicture  = 16 << 20
	CodeLifetime         = 10 * time.Minute
	SessionLifetime      = time.Hour
	LinkLifetime         = 5 * time.Minute
	PartAddressLifetime  = 15 * time.Minute
	CodeLength           = 8
	CodeAlphabet         = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

// Open reports whether a report still waits for someone, which is what the
// limit of unresolved reports counts.
func (s Status) Open() bool { return s == WaitingSupport || s == WaitingUser }

// FileState is where an attachment is between reservation and removal.
type FileState string

const (
	Reserved FileState = "RESERVED"
	Uploaded FileState = "UPLOADED"
	Ready    FileState = "READY"
	Refused  FileState = "REFUSED"
	Removed  FileState = "REMOVED"
)

// Bounds of what the app reports about itself.
const (
	MaxAppVersion  = 40
	MaxOSVersion   = 40
	MaxDeviceModel = 80
)

// CleanDiagnostic keeps one short line, possibly empty, of what the app says
// about itself.
func CleanDiagnostic(raw string, limit int) (string, error) {
	cleaned, err := clean(raw)
	if err != nil {
		return "", ErrDiagnostics
	}
	line := strings.Join(strings.Fields(cleaned), " ")
	if utf8.RuneCountInString(line) > limit {
		return "", ErrDiagnostics
	}
	return line, nil
}
