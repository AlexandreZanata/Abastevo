package nfse

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

// B-BR-FIS-124. Version 2 is byte 2, a big-endian header length, one
// canonical JSON header and the exact NFS-e, if any. Version 1 has no frame:
// its first byte is "<" for a document or "{" for a refusal.
const (
	evidenceVersion = 2
	evidenceFrame   = 1 + 4
	maxCodes        = 256

	kindDocument   = "DOCUMENT"
	kindRefusal    = "REFUSAL"
	kindUnresolved = "UNRESOLVED"

	routeSubmit   = "SUBMIT"
	routeDPS      = "DPS"
	routeDocument = "DOCUMENT"
)

// header holds codes and times only, never authority descriptions.
type header struct {
	Kind        string    `json:"kind"`
	Route       string    `json:"route"`
	Status      int       `json:"http_status"`
	ProcessedAt time.Time `json:"processed_at,omitzero"`
	Codes       []string  `json:"codes,omitempty"`
	Alerts      []string  `json:"alert_codes,omitempty"`
	// Omitted counts codes outside the official shape or over the limit.
	Omitted int `json:"omitted_codes,omitempty"`
}

func routeOf(path string) string {
	switch {
	case path == "/nfse":
		return routeSubmit
	case strings.HasPrefix(path, "/dps/"):
		return routeDPS
	default:
		return routeDocument
	}
}

// missing keeps the status alone: the body of a 404 is never read.
func (h *header) missing(path string) {
	if h != nil {
		*h = header{Kind: kindUnresolved, Route: routeOf(path), Status: http.StatusNotFound}
	}
}

func (h *header) note(path string, status int, r reply) {
	if h == nil {
		return
	}
	*h = header{Kind: kindUnresolved, Route: routeOf(path), Status: status, ProcessedAt: r.Processed}
	take := func(from []message) (codes []string) {
		for _, item := range from {
			if len(codes) == maxCodes || !alertCode.MatchString(item.Code) {
				h.Omitted++
				continue
			}
			codes = append(codes, item.Code)
		}
		return codes
	}
	h.Codes, h.Alerts = take(r.Errors), take(r.Alerts)
}

func (h header) valid() bool {
	official := func(codes []string) bool {
		return !slices.ContainsFunc(codes, func(code string) bool { return !alertCode.MatchString(code) })
	}
	if h.Status < 100 || h.Status > 599 || h.Omitted < 0 || !official(h.Alerts) || !official(h.Codes) {
		return false
	}
	switch h.Kind {
	case kindDocument:
		return !h.ProcessedAt.IsZero() && len(h.Codes) == 0 && h.Omitted == 0 &&
			(h.Route == routeSubmit && h.Status == http.StatusCreated || h.Route == routeDocument && h.Status == http.StatusOK)
	case kindRefusal:
		return h.Route == routeSubmit && h.Status == http.StatusBadRequest && h.Omitted == 0 && len(h.Alerts) == 0 &&
			rejectionEvidence(&Rejection{Codes: h.Codes, ProcessedAt: h.ProcessedAt}) != nil
	case kindUnresolved:
		if h.Route != routeSubmit && h.Route != routeDPS && h.Route != routeDocument || len(h.Codes) > maxCodes || len(h.Alerts) > maxCodes {
			return false
		}
		return !h.ProcessedAt.IsZero() || h.Route != routeSubmit && h.Status == http.StatusNotFound &&
			len(h.Codes) == 0 && len(h.Alerts) == 0 && h.Omitted == 0
	}
	return false
}

// seal returns nil when the header is invalid or the frame is too large.
func (h header) seal(xml []byte) []byte {
	if !h.valid() || (h.Kind == kindDocument) != (len(xml) > 0) {
		return nil
	}
	raw, err := json.Marshal(h)
	if err != nil || evidenceFrame+len(raw)+len(xml) > maxXML {
		return nil
	}
	out := binary.BigEndian.AppendUint32([]byte{evidenceVersion}, uint32(len(raw)))
	return append(append(out, raw...), xml...)
}

func openEvidence(raw []byte) (h header, xml []byte, ok bool) {
	if len(raw) <= evidenceFrame || len(raw) > maxXML || raw[0] != evidenceVersion {
		return header{}, nil, false
	}
	n := binary.BigEndian.Uint32(raw[1:evidenceFrame])
	if uint64(n) > uint64(len(raw)-evidenceFrame) {
		return header{}, nil, false
	}
	head, xml := raw[evidenceFrame:evidenceFrame+int(n)], raw[evidenceFrame+int(n):]
	// Sealing again also rejects unknown, duplicate or reordered fields.
	if json.Unmarshal(head, &h) != nil || !bytes.Equal(h.seal(xml), raw) {
		return header{}, nil, false
	}
	return h, xml, true
}

// Evidence is one sealed reply. XML is private and empty without a document.
type Evidence struct {
	Version     int
	Route       string
	Status      int
	XML         []byte `json:"-"`
	Codes       []string
	AlertCodes  []string
	Omitted     int
	ProcessedAt time.Time
}

func (Evidence) String() string     { return "[private restricted NFS-e]" }
func (e Evidence) GoString() string { return e.String() }

// ReadEvidence opens both envelope versions and checks the outcome against
// the exact signed declaration. An uncertain step holds version 2 only.
func ReadEvidence(signed []byte, state dispatch.State, raw []byte) (Evidence, bool) {
	if len(raw) == 0 || len(raw) > maxXML {
		return Evidence{}, false
	}
	kinds := map[dispatch.State]string{dispatch.Matched: kindDocument, dispatch.Rejected: kindRefusal, dispatch.Uncertain: kindUnresolved}
	if raw[0] == evidenceVersion {
		h, xml, ok := openEvidence(raw)
		if !ok || kinds[state] != h.Kind || !boundEvidence(signed, state, xml) {
			return Evidence{}, false
		}
		return Evidence{Version: 2, Route: h.Route, Status: h.Status, XML: xml, Codes: h.Codes, AlertCodes: h.Alerts,
			Omitted: h.Omitted, ProcessedAt: h.ProcessedAt}, true
	}
	switch state {
	case dispatch.Matched:
		if !boundEvidence(signed, state, raw) {
			return Evidence{}, false
		}
		return Evidence{Version: 1, XML: raw}, true
	case dispatch.Rejected:
		var stored struct {
			Codes       []string  `json:"codes"`
			ProcessedAt time.Time `json:"processed_at"`
		}
		// Re-encoding also rejects duplicate or unknown fields and aliases.
		if json.Unmarshal(raw, &stored) != nil ||
			!bytes.Equal(raw, rejectionEvidence(&Rejection{Codes: stored.Codes, ProcessedAt: stored.ProcessedAt})) ||
			!boundEvidence(signed, state, nil) {
			return Evidence{}, false
		}
		return Evidence{Version: 1, Codes: stored.Codes, ProcessedAt: stored.ProcessedAt}, true
	}
	return Evidence{}, false
}

// rejectionEvidence is the version 1 refusal. New refusals use version 2.
func rejectionEvidence(r *Rejection) []byte {
	if r == nil || r.ProcessedAt.IsZero() || len(r.Codes) == 0 {
		return nil
	}
	// Use the same closed list as the wire decoder. Never retain authority
	// descriptions, identifiers or additional fields from a future error type.
	check := reply{Errors: make([]message, 1)}
	for _, code := range r.Codes {
		check.Errors[0].Code = code
		if !check.definitive() {
			return nil
		}
	}
	raw, err := json.Marshal(struct {
		Codes       []string  `json:"codes"`
		ProcessedAt time.Time `json:"processed_at"`
	}{r.Codes, r.ProcessedAt})
	if err != nil || len(raw) > maxXML {
		return nil
	}
	return raw
}
