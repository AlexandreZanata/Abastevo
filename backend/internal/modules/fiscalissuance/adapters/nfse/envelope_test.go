package nfse

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

// B-BR-FIS-124. The alerts and time of an accepted declaration stay with
// the exact document. Records written before version 2 still open.
func TestEvidenceEnvelopeVersions(t *testing.T) {
	signed, xml := []byte(fixtureDPS()), []byte(fixtureNFSe())
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.FixedZone("MT", -4*3600))
	body := envelope(t, map[string]any{"idDps": fakeID, "chaveAcesso": fakeKey, "nfseXmlGZipB64": packed(t, string(xml)),
		"alertas": []map[string]string{{"codigo": "A0001", "descricao": fakeIssuer}}})
	c := localClient(t, fixtureValidator{}, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		_, _ = w.Write([]byte(body))
	})
	state, raw := c.ExchangeDPS(t.Context(), signed, false)
	got, ok := ReadEvidence(signed, state, raw)
	if state != dispatch.Matched || !ok || got.Version != 2 || !bytes.Equal(got.XML, xml) || got.ProcessedAt.IsZero() ||
		!slices.Equal(got.AlertCodes, []string{"A0001"}) || got.Status != 201 || got.Route != "SUBMIT" {
		t.Fatal("alerts or processing time lost")
	}
	old, ok := ReadEvidence(signed, dispatch.Matched, xml)
	if !ok || old.Version != 1 || !bytes.Equal(old.XML, xml) || !old.ProcessedAt.IsZero() {
		t.Fatal("version 1 document unreadable")
	}
	old, ok = ReadEvidence(signed, dispatch.Rejected, []byte(`{"codes":["E0714"],"processed_at":"2026-12-01T10:00:00-04:00"}`))
	if !ok || old.Version != 1 || !slices.Equal(old.Codes, []string{"E0714"}) || !old.ProcessedAt.Equal(at) {
		t.Fatal("version 1 refusal unreadable")
	}
	for _, s := range []dispatch.State{dispatch.Uncertain, dispatch.Rejected, dispatch.Review, ""} {
		if ValidEvidence(signed, s, raw) || ValidEvidence(signed, s, xml) {
			t.Fatal("document accepted for another outcome")
		}
	}

	// Metadata that no longer fits must not cost the document.
	h := header{Kind: kindDocument, Route: routeSubmit, Status: 201, ProcessedAt: at}
	if h.seal(make([]byte, maxXML-10)) != nil || h.seal(nil) != nil || h.seal(xml) == nil {
		t.Fatal("wrong size or missing document admitted")
	}
	wide := string(xml) + strings.Repeat(" ", maxXML-len(xml))
	body = envelope(t, map[string]any{"idDps": fakeID, "chaveAcesso": fakeKey, "nfseXmlGZipB64": packed(t, wide)})
	state, raw = c.ExchangeDPS(t.Context(), signed, false)
	if got, ok = ReadEvidence(signed, state, raw); state != dispatch.Matched || !ok || got.Version != 1 || string(got.XML) != wide {
		t.Fatal("largest document lost to its metadata")
	}
}

func TestEvidenceEnvelopeRejectsAlteredFrames(t *testing.T) {
	signed := []byte(fixtureDPS())
	valid := unresolved("SUBMIT", 400, "E0014")
	if !ValidEvidence(signed, dispatch.Uncertain, []byte(framed(valid))) {
		t.Fatal("valid reply refused")
	}
	for name, bad := range map[string]string{
		"space":           valid + " ",
		"unknown field":   strings.Replace(valid, `"route"`, `"detail":"x","route"`, 1),
		"duplicate field": strings.Replace(valid, `"route"`, `"kind":"UNRESOLVED","route"`, 1),
		"alias":           strings.Replace(valid, `"kind"`, `"Kind"`, 1),
		"other kind":      strings.Replace(valid, "UNRESOLVED", "REFUSAL", 1),
		"unknown kind":    strings.Replace(valid, "UNRESOLVED", "ACCEPTED", 1),
		"unknown route":   strings.Replace(valid, "SUBMIT", "RETRY", 1),
		"private text":    strings.Replace(valid, "E0014", fakeIssuer, 1),
		"no time":         `{"kind":"UNRESOLVED","route":"SUBMIT","http_status":404}`,
		"status":          strings.Replace(valid, "400", "99", 1),
		"negative count":  strings.Replace(valid, "]}", `],"omitted_codes":-1}`, 1),
	} {
		if ValidEvidence(signed, dispatch.Uncertain, []byte(framed(bad))) {
			t.Error("accepted", name)
		}
	}
	raw := []byte(framed(valid))
	for name, change := range map[string]func([]byte) []byte{
		"version":     func(b []byte) []byte { b[0] = 3; return b },
		"long header": func(b []byte) []byte { binary.BigEndian.PutUint32(b[1:], 1<<31); return b },
		"document":    func(b []byte) []byte { return append(b, fixtureNFSe()...) },
		"cut":         func(b []byte) []byte { return b[:len(b)-1] },
		"frame only":  func(b []byte) []byte { return b[:5] },
	} {
		if ValidEvidence(signed, dispatch.Uncertain, change(bytes.Clone(raw))) {
			t.Error("accepted", name)
		}
	}
	for _, s := range []dispatch.State{dispatch.Matched, dispatch.Rejected, dispatch.Sending, dispatch.Checking, dispatch.Review} {
		if ValidEvidence(signed, s, raw) {
			t.Error("undecided reply accepted as", s)
		}
	}
	if ValidEvidence([]byte("invalid"), dispatch.Uncertain, raw) {
		t.Error("reply without a signed declaration")
	}
}

// A lookup that finds the declaration but not the document keeps the last
// correlated fact. The mapping alone never becomes a match.
func TestExchangeDPSKeepsLookupProgress(t *testing.T) {
	mapping := envelope(t, map[string]any{"idDps": fakeID, "chaveAcesso": fakeKey})
	for name, tc := range map[string]struct {
		serve func(http.ResponseWriter)
		want  string
	}{
		"document missing": {func(w http.ResponseWriter) { w.WriteHeader(404) }, `{"kind":"UNRESOLVED","route":"DOCUMENT","http_status":404}`},
		"document lost":    {func(http.ResponseWriter) { panic(http.ErrAbortHandler) }, unresolved("DPS", 200)},
		"other document": {func(w http.ResponseWriter) {
			_, _ = w.Write([]byte(strings.ReplaceAll(success(t, false), fakeKey, fakeKey[:49]+"1")))
		}, unresolved("DPS", 200)},
	} {
		t.Run(name, func(t *testing.T) {
			c := localClient(t, fixtureValidator{}, func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "/dps/") {
					_, _ = w.Write([]byte(mapping))
					return
				}
				tc.serve(w)
			})
			state, raw := c.ExchangeDPS(t.Context(), []byte(fixtureDPS()), true)
			if state != dispatch.Uncertain || string(raw) != framed(tc.want) {
				t.Fatalf("lost lookup progress: %s %q", state, raw)
			}
		})
	}
}
