// Package domain owns the helpdesk values and rules (B-BR-HELP-01…10):
// report text, states and the attachment limits. Standard library only.
package domain

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrText        = errors.New("helpdesk: text outside its bounds")
	ErrTransition  = errors.New("helpdesk: the report does not accept this action")
	ErrFileKind    = errors.New("helpdesk: only pictures and recordings are accepted")
	ErrFileSize    = errors.New("helpdesk: file size outside its bounds")
	ErrFileHash    = errors.New("helpdesk: file hash is not lowercase SHA-256")
	ErrCategory    = errors.New("helpdesk: unknown category")
	ErrDiagnostics = errors.New("helpdesk: diagnostics outside their bounds")
)

const (
	MinSubject = 4
	MaxSubject = 120
	MaxBody    = 4000
	// MaxPreview is how many code points of the last message a summary shows.
	MaxPreview = 120
)

// Preview is the start of a cleaned message as one line (B-BR-HELP-06).
func Preview(body string) string {
	line := strings.Join(strings.Fields(body), " ")
	count := 0
	for end := range line {
		if count == MaxPreview {
			return strings.TrimRight(line[:end], " ")
		}
		count++
	}
	return line
}

// CleanBody keeps line breaks and removes everything that can disguise text:
// control characters and the format characters that reorder or hide it.
func CleanBody(raw string) (string, error) {
	cleaned, err := clean(raw)
	if err != nil {
		return "", err
	}
	if n := utf8.RuneCountInString(cleaned); n < 1 || n > MaxBody {
		return "", ErrText
	}
	return cleaned, nil
}

// CleanSubject is CleanBody on one line.
func CleanSubject(raw string) (string, error) {
	cleaned, err := clean(raw)
	if err != nil {
		return "", err
	}
	line := strings.Join(strings.Fields(cleaned), " ")
	if n := utf8.RuneCountInString(line); n < MinSubject || n > MaxSubject {
		return "", ErrText
	}
	return line, nil
}

func clean(raw string) (string, error) {
	// Four bytes per scalar is the largest valid body; refuse before scanning.
	if len(raw) > 4*MaxBody+1024 || !utf8.ValidString(raw) {
		return "", ErrText
	}
	mapped := strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r), hidden(r):
			return -1
		}
		return r
	}, raw)
	return strings.TrimSpace(mapped), nil
}

// hidden reports format characters that change how the neighbours read. The
// zero-width joiner stays: emoji sequences need it.
func hidden(r rune) bool {
	return r == '\u200b' || r == '\u200e' || r == '\u200f' || r == '\ufeff' ||
		(r >= '\u202a' && r <= '\u202e') || (r >= '\u2060' && r <= '\u2069')
}

type Category string

const (
	AppError Category = "APP_ERROR"
	Map      Category = "MAP"
	Prices   Category = "PRICES"
	Account  Category = "ACCOUNT"
	Payment  Category = "PAYMENT"
	Other    Category = "OTHER"
)

func (c Category) Valid() bool {
	switch c {
	case AppError, Map, Prices, Account, Payment, Other:
		return true
	}
	return false
}

type Status string

const (
	WaitingSupport Status = "WAITING_SUPPORT"
	WaitingUser    Status = "WAITING_USER"
	Resolved       Status = "RESOLVED"
	Closed         Status = "CLOSED"
)

type Event string

const (
	UserReplied     Event = "USER_REPLIED"
	SupportReplied  Event = "SUPPORT_REPLIED"
	SupportResolved Event = "SUPPORT_RESOLVED"
	UserClosed      Event = "USER_CLOSED"
	SupportClosed   Event = "SUPPORT_CLOSED"
)

// Next is the only way a report changes state (B-BR-HELP-06).
func Next(from Status, event Event) (Status, error) {
	if from != WaitingSupport && from != WaitingUser && from != Resolved {
		return "", ErrTransition
	}
	switch event {
	case UserReplied:
		return WaitingSupport, nil
	case SupportReplied:
		return WaitingUser, nil
	case SupportResolved:
		if from != Resolved {
			return Resolved, nil
		}
	case UserClosed, SupportClosed:
		return Closed, nil
	}
	return "", ErrTransition
}

const (
	ResolvedCloses    = 7 * 24 * time.Hour
	UnansweredCloses  = 30 * 24 * time.Hour
	FilesKeptAfter    = 30 * 24 * time.Hour
	TextKeptAfter     = 365 * 24 * time.Hour
	UnfinishedExpires = 24 * time.Hour
)

// DueToClose reports whether a quiet report closes by itself.
func DueToClose(status Status, changed, now time.Time) bool {
	switch status {
	case Resolved:
		return !now.Before(changed.Add(ResolvedCloses))
	case WaitingUser:
		return !now.Before(changed.Add(UnansweredCloses))
	}
	return false
}

type Kind string

const (
	Picture   Kind = "PICTURE"
	Recording Kind = "RECORDING"
)

const (
	PartBytes            = 1 << 20
	MaxPictureBytes      = 3 << 20
	MaxRecordingBytes    = 20 << 20
	MaxRecordingDuration = 90 * time.Second
	MaxFilesPerMessage   = 5
	MaxFilesPerReport    = 20
)

// CheckDeclaration bounds what the client says before it may send one byte.
func CheckDeclaration(kind Kind, size int64, sha256Hex string) error {
	var limit int64
	switch kind {
	case Picture:
		limit = MaxPictureBytes
	case Recording:
		limit = MaxRecordingBytes
	default:
		return ErrFileKind
	}
	if size < 1 || size > limit {
		return ErrFileSize
	}
	if len(sha256Hex) != 64 || strings.Trim(sha256Hex, "0123456789abcdef") != "" {
		return ErrFileHash
	}
	return nil
}

// HeldSize is what a file that is not processed yet holds in the limits of
// bytes. A picture is rewritten and may grow, up to the largest one a person
// may send.
func HeldSize(kind Kind, declared int64) int64 {
	if kind == Picture {
		return MaxPictureBytes
	}
	return declared
}

// PartCount is how many parts carry a file of size bytes.
func PartCount(size int64) int { return int((size + PartBytes - 1) / PartBytes) }

// PartLength is the exact length part index must have.
func PartLength(size int64, index int) (int64, bool) {
	if index < 0 || index >= PartCount(size) {
		return 0, false
	}
	return min(PartBytes, size-int64(index)*PartBytes), true
}
