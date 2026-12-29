package nfse

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

// ValidEvidence rechecks the binding of private, previously verified exchange
// evidence before archival or recovery. It cannot replace XSD, signature or
// authority validation. Refusals rely on the original submission correlation
// and the store's binding of the authenticated record to the dispatch.
func ValidEvidence(signed []byte, state dispatch.State, raw []byte) bool {
	if (state != dispatch.Matched && state != dispatch.Rejected) || len(raw) == 0 || len(raw) > maxXML {
		return false
	}
	want, ok := inspect(signed, "")
	if !ok || want.content != sha256.Sum256(signed) {
		return false
	}
	if state == dispatch.Rejected {
		var stored struct {
			Codes       []string  `json:"codes"`
			ProcessedAt time.Time `json:"processed_at"`
		}
		if json.Unmarshal(raw, &stored) != nil {
			return false
		}
		// Re-encoding also rejects duplicate or unknown fields and aliases.
		return bytes.Equal(raw, rejectionEvidence(&Rejection{Codes: stored.Codes, ProcessedAt: stored.ProcessedAt}))
	}
	key := evidenceKey(raw)
	if !keyPattern.MatchString(key) {
		return false
	}
	actual, ok := inspect(raw, key)
	return ok && actual == want
}

// Read only the direct NFSe/infNFSe start tags. inspect then checks the
// entire document, including the authority reference to this exact Id.
func evidenceKey(raw []byte) string {
	d := xml.NewDecoder(bytes.NewReader(raw))
	root := false
	for {
		token, err := d.Token()
		if err != nil {
			return ""
		}
		switch t := token.(type) {
		case xml.ProcInst:
			if root || t.Target != "xml" {
				return ""
			}
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return ""
			}
		case xml.StartElement:
			if t.Name.Space != namespace {
				return ""
			}
			if !root {
				if t.Name.Local != "NFSe" {
					return ""
				}
				root = true
				continue
			}
			if t.Name.Local != "infNFSe" {
				return ""
			}
			var id string
			for _, a := range t.Attr {
				if a.Name == (xml.Name{Local: "xmlns"}) && a.Value == namespace {
					continue
				}
				if a.Name != (xml.Name{Local: "Id"}) || id != "" || a.Value == "" {
					return ""
				}
				id = a.Value
			}
			key, ok := strings.CutPrefix(id, "NFS")
			if !ok {
				return ""
			}
			return key
		default:
			return ""
		}
	}
}
