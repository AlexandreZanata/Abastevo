package domain

import (
	"bytes"
	"encoding/hex"
	"errors"
	"slices"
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

// refusedNames begin the PDF names of encryption, scripts, attached files,
// started programs and dynamic forms. Any case and any ending is refused.
var refusedNames = []string{"encrypt", "javascript", "embeddedfile", "launch", "xfa"}

// activeNames are those of sent forms, files attached to a page and embedded
// media. Other names begin alike, so these are compared as a reader does: whole
// and with their case.
var activeNames = map[string]bool{"SubmitForm": true, "FileAttachment": true, "RichMedia": true, "Movie": true, "Sound": true, "Rendition": true}

// scriptName is short enough to appear by chance in compressed data, so it
// counts only outside the data of a stream.
const scriptName = "JS"

// hasActiveName looks at every name of the document in one pass, without
// parsing it. It does not see names inside compressed objects: the document is
// never opened by the server, and the reviewer is told not to follow it.
func hasActiveName(body []byte) bool {
	dataEnd := 0 // end of the last stream data found
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '/':
			name, next := pdfName(body, i+1)
			if activeNames[name] || name == scriptName && i >= dataEnd || slices.ContainsFunc(refusedNames, func(start string) bool {
				return len(name) >= len(start) && strings.EqualFold(name[:len(start)], start)
			}) {
				return true
			}
			i = next - 1
		case 's':
			if i >= dataEnd && opensStream(body, i) {
				dataEnd = len(body)
				if n := bytes.Index(body[i:], []byte("endstream")); n >= 0 {
					dataEnd = i + n
				}
			}
		}
	}
	return false
}

// pdfName reads the name that starts at from, with every #xx decoded, and
// where it ends. Of a long name it keeps one byte more than the longest name
// that the check looks for.
func pdfName(body []byte, from int) (string, int) {
	var name [len("FileAttachment") + 1]byte
	n, i := 0, from
	for ; i < len(body) && !pdfDelimiter(body[i]); i++ {
		c := body[i]
		if c == '#' && i+2 < len(body) {
			if decoded, err := hex.DecodeString(string(body[i+1 : i+3])); err == nil {
				c, i = decoded[0], i+2
			}
		}
		if n < len(name) {
			name[n] = c
			n++
		}
	}
	return string(name[:n]), i
}

func pdfDelimiter(c byte) bool {
	return pdfSpace(c) || bytes.IndexByte([]byte("()<>[]{}/%"), c) >= 0
}

func pdfSpace(c byte) bool {
	return c == 0 || c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' '
}

// opensStream reports whether the keyword that starts the data of a stream is
// at i: it follows the end of a dictionary and ends its line.
func opensStream(body []byte, i int) bool {
	rest, ok := bytes.CutPrefix(body[i:], []byte("stream"))
	if !ok || len(rest) == 0 || rest[0] != '\r' && rest[0] != '\n' {
		return false
	}
	before := i
	for before > 0 && pdfSpace(body[before-1]) {
		before--
	}
	return before >= 2 && body[before-1] == '>' && body[before-2] == '>'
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
	if hasActiveName(body) {
		return ErrProofActive
	}
	lower := bytes.ToLower(body)
	for _, marker := range secretMarkers {
		if bytes.Contains(lower, bytes.ToLower(marker)) {
			return ErrProofSecret
		}
	}
	_ = contentType
	return nil
}
