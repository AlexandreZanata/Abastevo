package dps

import (
	"strings"
	"time"
	"unicode/utf8"
)

// CancellationReason is the official code of a direct cancellation.
type CancellationReason string

const (
	IssueError  CancellationReason = "1"
	NotProvided CancellationReason = "2"
	OtherReason CancellationReason = "9"
)

// Cancellation asks to cancel one invoice that the national generator issued
// for a Sorriso provider (B-BR-FIS-223). Valid checks the representation. It
// knows no deadline, amount ceiling, municipal block or earlier event, so it
// never admits a cancellation.
type Cancellation struct {
	private
	AccessKey, ProviderCNPJ string
	At                      time.Time
	Reason                  CancellationReason
	Text                    string
}

// Valid binds the request to the issuer inside the access key.
func (c Cancellation) Valid() bool {
	issuer := sorriso + "22" + c.ProviderCNPJ
	if !canonicalCNPJ(c.ProviderCNPJ) || len(c.AccessKey) != 50 || !strings.HasPrefix(c.AccessKey, issuer) {
		return false
	}
	for i, r := range []byte(c.AccessKey[len(issuer):]) {
		letter := i >= 22 && i < 26 && r >= 'A' && r <= 'Z'
		if !letter && (r < '0' || r > '9') {
			return false
		}
	}
	_, offset := c.At.Zone()
	if offset != -4*3600 || c.At.Nanosecond() != 0 || c.At.Year() < 2026 || c.At.Year() > 2099 {
		return false
	}
	switch c.Reason {
	case IssueError, NotProvided, OtherReason:
	default:
		return false
	}
	return utf8.RuneCountInString(c.Text) >= 15 && text(c.Text, 255, true)
}
