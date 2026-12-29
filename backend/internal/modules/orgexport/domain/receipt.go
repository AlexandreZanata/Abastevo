package domain

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"strconv"
)

// Only first-party reports use this framing. No file from the public
// verification endpoint ever enters a parser or decompressor.
const (
	MaxReportPages = 32
	ReportWidth    = 1190
	ReportHeight   = 1684
	ReportPixels   = ReportWidth * ReportHeight * 3
	ReportPrefix   = "%PDF-1.4\n%ABASTEVO-REPORT 1 "
)

var serialPattern = regexp.MustCompile("^[0-9a-f]{32}$")

func ValidSerial(serial string) bool { return serialPattern.MatchString(serial) }

// ReportSerial separates the public identifier from the server-generated
// random export UUID. Each scheduled recipient has a separate export job.
func ReportSerial(exportID string) string {
	h := sha256.Sum256([]byte("abastevo-report-v1:" + exportID))
	return hex.EncodeToString(h[:16])
}

type PageProof struct{ Text, Image string }
type ReportProof struct {
	File   string
	Serial string
	Pages  []PageProof
}

func (p ReportProof) ValidFor(exportID string) bool {
	if !ValidID(exportID) || !ValidSHA256(p.File) || p.Serial != ReportSerial(exportID) || len(p.Pages) < 1 || len(p.Pages) > MaxReportPages {
		return false
	}
	for _, page := range p.Pages {
		if !ValidSHA256(page.Text) || !ValidSHA256(page.Image) {
			return false
		}
	}
	return true
}

func SerialHash(serial string) string { return digest([]byte(serial)) }

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func reportLayer(raw []byte, kind string, page int) (value, rest []byte, ok bool) {
	_, tail, found := bytes.Cut(raw, []byte(fmt.Sprintf("\n%%ABASTEVO-%s %d ", kind, page)))
	if !found {
		return nil, nil, false
	}
	length, content, found := bytes.Cut(tail, []byte("\nstream\n"))
	if !found || len(length) > 8 {
		return nil, nil, false
	}
	n, err := strconv.Atoi(string(length))
	if err != nil || n < 1 || strconv.Itoa(n) != string(length) || n > len(content) || !bytes.HasPrefix(content[n:], []byte("\nendstream\n")) {
		return nil, nil, false
	}
	return content[:n], content[n:], true
}

// InspectReport reconstructs both page fingerprints from the exact bytes
// the worker is about to store. Raw RGB, rather than a library-specific PDF
// rendering, fixes the dimensions, pixel order and colour space.
func InspectReport(exportID string, raw []byte) (ReportProof, error) {
	p := ReportProof{Serial: ReportSerial(exportID)}
	header, body, found := bytes.Cut(raw, []byte(ReportPrefix+p.Serial+" "))
	if !ValidID(exportID) || int64(len(raw)) > MaxBytes || len(header) != 0 || !found || !bytes.HasSuffix(raw, []byte("%%EOF\n")) {
		return ReportProof{}, ErrIntegrity
	}
	count, body, found := bytes.Cut(body, []byte("\n"))
	if !found || len(count) > 2 {
		return ReportProof{}, ErrIntegrity
	}
	n, err := strconv.Atoi(string(count))
	if err != nil || n < 1 || n > MaxReportPages || strconv.Itoa(n) != string(count) || bytes.Count(body, []byte("\n%ABASTEVO-")) != 2*n || bytes.Count(body, []byte("/Type /Page ")) != n {
		return ReportProof{}, ErrIntegrity
	}
	for i := 1; i <= n; i++ {
		text, tail, ok := reportLayer(body, "TEXT", i)
		if !ok || !bytes.Contains(text, []byte(p.Serial)) {
			return ReportProof{}, ErrIntegrity
		}
		encoded, next, ok := reportLayer(tail, "IMAGE", i)
		if !ok {
			return ReportProof{}, ErrIntegrity
		}
		input := bytes.NewReader(encoded)
		z, err := zlib.NewReader(input)
		if err != nil {
			return ReportProof{}, ErrIntegrity
		}
		h := sha256.New()
		size, err := io.Copy(h, io.LimitReader(z, ReportPixels+1))
		if z.Close() != nil || err != nil || size != ReportPixels || input.Len() != 0 {
			return ReportProof{}, ErrIntegrity
		}
		p.Pages = append(p.Pages, PageProof{Text: digest(text), Image: hex.EncodeToString(h.Sum(nil))})
		body = next
	}
	p.File = digest(raw)
	return p, nil
}
