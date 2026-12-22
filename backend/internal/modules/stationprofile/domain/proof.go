package domain

import (
	"bytes"
	"errors"
	"strings"
	"time"
)

// Frozen proof-byte policy (P30-T01 contract freeze): PDF only,
// 5 MB cap and 24 h for every document, whatever kind the sender declares
// (B-BR-BO-38). MaxLiveProofs bounds what one account keeps in storage.
const (
	MaxProofBytes  = 5 << 20
	ProofRetention = 24 * time.Hour
	MaxLiveProofs  = 6
)

// ExpiryForKind returns the retention for a proof kind, or 0 for
// unknown kinds (fail closed: intake refuses what it cannot retain).
func ExpiryForKind(kind string) time.Duration {
	switch kind {
	case "scan", "authorization", "mandate":
		return ProofRetention
	default:
		return 0
	}
}

var (
	ErrProofFormat = errors.New("stationprofile: unsupported proof format")
	ErrProofSize   = errors.New("stationprofile: proof size out of bounds")
	ErrProofActive = errors.New("stationprofile: active or encrypted content refused")
	ErrProofSecret = errors.New("stationprofile: key material refused")
)

// forbiddenMarkers refuse active content, encryption and embedded
// executables without parsing the document (no unbounded parser
// execution, no URL fetch).
var forbiddenMarkers = [][]byte{
	[]byte("/Encrypt"),
	[]byte("/JavaScript"),
	[]byte("/EmbeddedFiles"),
	[]byte("/Launch"),
	[]byte("/XFA"),
}

// secretMarkers refuse private keys, passwords and key bundles even
// inside a PDF container. ("PRIVATE KEY" is matched without its PEM
// armor prefix so this detector literal never resembles a committed
// key to secret scanners.)
var secretMarkers = [][]byte{
	[]byte("private-key"),
	[]byte("private_key"),
	[]byte("PRIVATE KEY"),
	[]byte("password"),
}

// ValidateProofBytes enforces the frozen intake policy on raw bytes.
// Magic mismatch, empty/oversize bodies, encrypted/active content and
// key material all fail here — never as an approval fallback.
func ValidateProofBytes(filename, contentType string, body []byte) error {
	lowerName := strings.ToLower(filename)
	if strings.HasSuffix(lowerName, ".pfx") || strings.HasSuffix(lowerName, ".p12") ||
		strings.HasSuffix(lowerName, ".pem") || strings.HasSuffix(lowerName, ".key") {
		return ErrProofSecret
	}
	if len(body) == 0 || len(body) > MaxProofBytes {
		return ErrProofSize
	}
	if !bytes.HasPrefix(body, []byte("%PDF-")) {
		return ErrProofFormat
	}
	lower := bytes.ToLower(body)
	for _, marker := range forbiddenMarkers {
		if bytes.Contains(lower, bytes.ToLower(marker)) {
			return ErrProofActive
		}
	}
	for _, marker := range secretMarkers {
		if bytes.Contains(lower, bytes.ToLower(marker)) {
			return ErrProofSecret
		}
	}
	_ = contentType
	return nil
}
