package application

import (
	"context"
	"io"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
)

// ProcessKind and SweepKind are the job kinds of the module. A processing job
// runs on a lane of its own, one file at a time (B-BR-HELP-05).
const (
	ProcessKind = "helpdesk-process"
	SweepKind   = "helpdesk-sweep"
)

// Report is one report with, when it was read in full, its messages.
type Report struct {
	ID            string
	Number        int64
	Category      domain.Category
	Subject       string
	Status        domain.Status
	Unread        bool
	AppVersion    string
	OSVersion     string
	DeviceModel   string
	MessageCount  int
	PublicName    string
	CreatedAt     time.Time
	LastMessageAt time.Time
	// WaitingSince orders the support queue: when the current state began.
	WaitingSince time.Time
	ClosedAt     *time.Time
	Messages     []Message
	// LastAuthor and LastPreview describe the last message in the summaries.
	LastAuthor  string
	LastPreview string
}

// Message is one plain-text message. Actor names the administrator behind a
// support message and is shown to support only.
type Message struct {
	ID        string
	Author    string
	Actor     string
	Body      string
	CreatedAt time.Time
	Files     []File
}

// File is one attachment. The numbers are zero while unknown.
type File struct {
	ID             string
	Kind           domain.Kind
	State          domain.FileState
	Bytes          int64
	Width          int
	Height         int
	DurationMillis int64
	// HasThumbnail says that a small copy of the picture is stored.
	HasThumbnail bool
}

// StoredFile is an attachment with what only the server may know.
type StoredFile struct {
	File
	AccountID    string
	ReportID     string
	Declared     int64
	SHA256       string
	ReceivedMask uint64
	FinalKey     string
	CreatedAt    time.Time
	// The small copy of a READY picture; empty when it has none.
	ThumbnailKey   string
	ThumbnailBytes int64
	// HeldUntil is when a reservation that waits for bytes lapses.
	HeldUntil time.Time
}

// Received reports whether one part has arrived.
func (f StoredFile) Received(index int) bool { return f.ReceivedMask&(1<<uint(index)) != 0 }

// Position is where a newest-first page of reports continues.
type Position struct {
	At time.Time
	ID string
}

// NewReport is a validated report with the identifiers the server chose.
type NewReport struct {
	AccountID    string
	ID           string
	MessageID    string
	MessageToken string
	ClientToken  string
	RequestHash  []byte
	Category     domain.Category
	Subject      string
	Body         string
	AppVersion   string
	OSVersion    string
	DeviceModel  string
	FileIDs      []string
	Now          time.Time
}

// NewMessage is a validated reply of the owner.
type NewMessage struct {
	AccountID   string
	ReportID    string
	ID          string
	ClientToken string
	RequestHash []byte
	Body        string
	FileIDs     []string
	Now         time.Time
}

// NewFile is a validated declaration of an attachment.
type NewFile struct {
	AccountID   string
	ID          string
	ClientToken string
	Kind        domain.Kind
	Bytes       int64
	SHA256      string
	// Budget is the most bytes all reports together may hold.
	Budget int64
	Now    time.Time
}

// Store keeps reports, messages, files and computer access. Every method is
// one transaction, and every limit is checked inside the one that could break
// it.
type Store interface {
	// ListReports returns at most limit reports after the position, newest
	// activity first, and how many are not yet resolved.
	ListReports(ctx context.Context, accountID string, after *Position, limit int) ([]Report, int, error)
	CreateReport(ctx context.Context, n NewReport) (Report, error)
	// ReadReport returns the whole report and clears its unread mark.
	ReadReport(ctx context.Context, accountID, reportID string) (Report, error)
	Reply(ctx context.Context, n NewMessage) (Report, error)
	CloseReport(ctx context.Context, accountID, reportID string, now time.Time) (Report, error)

	// ReserveFile answers the file of the token, or a new one in place of a
	// reservation that lapsed.
	ReserveFile(ctx context.Context, n NewFile) (StoredFile, error)
	OwnerFile(ctx context.Context, accountID, fileID string) (StoredFile, error)
	FileByID(ctx context.Context, fileID string) (StoredFile, error)
	MarkPart(ctx context.Context, fileID string, index int, now time.Time) error
	// CompleteFile queues processing once every part arrived, and again if the
	// job of an uploaded file died.
	CompleteFile(ctx context.Context, accountID, fileID string, now time.Time) (StoredFile, error)

	// ReplaceCode keeps one code per account, for a session family that is
	// still live.
	ReplaceCode(ctx context.Context, accountID, familyID, codeHash string, now, expires time.Time) error
	// OpenSession consumes a code once and returns the account's public name.
	OpenSession(ctx context.Context, codeHash, tokenHash string, now, expires time.Time) (string, error)
	SessionAccount(ctx context.Context, tokenHash string, now time.Time) (string, error)
	EndSession(ctx context.Context, tokenHash string) error
}

// Objects is the private storage of parts and processed files.
type Objects interface {
	PutPart(ctx context.Context, fileID string, index int, data []byte) error
	// Part returns ErrNotFound for a part that is not stored.
	Part(ctx context.Context, fileID string, index int, size int64) ([]byte, error)
	DeletePart(ctx context.Context, fileID string, index int) error
	Put(ctx context.Context, key, contentType string, data []byte) error
	// Open streams length bytes from start of an object of size bytes, and
	// returns ErrNotFound for an object that is not stored.
	Open(ctx context.Context, key string, start, length, size int64) (io.ReadCloser, error)
	// Delete confirms that the object is gone.
	Delete(ctx context.Context, key string) error
}
