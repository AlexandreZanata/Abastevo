package nfse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

// B-BR-FIS-035. A lost reply or duplicate never authorizes a second POST.
// The worker explicitly requests each lookup using the same signed input.
func TestExchangeDPSRecovery(t *testing.T) {
	s := exampleDPS()
	key := &countedKey{PrivateKey: localKey(t)}
	der := signingDER(t, key.PrivateKey, s.ProviderCNPJ, s.IssuedAt)
	signed, err := SignDPS(t.Context(), s, key, der, func() time.Time { return s.IssuedAt }, permitExample)
	if err != nil {
		t.Fatal("synthetic DPS signing failed")
	}
	raw := signed.Bytes()
	access, xml := syntheticResponse(s, raw)
	policy := syntheticPolicy{snapshot: s, pin: der}
	generated := map[string]any{"chaveAcesso": access, "nfseXmlGZipB64": packed(t, xml)}
	get := envelope(t, generated)
	generated["idDps"] = s.ID()
	created := envelope(t, generated)
	mapping := envelope(t, map[string]any{"chaveAcesso": access, "idDps": s.ID()[3:]})
	duplicate := envelope(t, map[string]any{"idDps": s.ID(), "erros": []message{{Code: "E0014", Detail: s.ProviderCNPJ}}})
	for _, kind := range []string{"created", "lost", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			var calls atomic.Int32
			c := localClient(t, policy, func(w http.ResponseWriter, r *http.Request) {
				switch calls.Add(1) {
				case 1:
					var body map[string]string
					if r.Method != http.MethodPost || r.RequestURI != prefix+"/nfse" || json.NewDecoder(r.Body).Decode(&body) != nil {
						t.Error("wrong submission")
						return
					}
					got, ok := decodeNFSe(body["dpsXmlGZipB64"])
					if !ok || !bytes.Equal(got, raw) {
						t.Error("changed signed input")
					}
					switch kind {
					case "created":
						w.WriteHeader(http.StatusCreated)
						_, _ = w.Write([]byte(created))
					case "lost":
						panic(http.ErrAbortHandler)
					case "duplicate":
						w.WriteHeader(http.StatusBadRequest)
						_, _ = w.Write([]byte(duplicate))
					}
				case 2:
					if r.Method != http.MethodGet || r.RequestURI != prefix+"/dps/"+s.ID()[3:] {
						t.Error("expected only a DPS lookup")
					}
					_, _ = w.Write([]byte(mapping))
				case 3:
					if r.Method != http.MethodGet || r.RequestURI != prefix+"/nfse/"+access {
						t.Error("expected only a document lookup")
					}
					_, _ = w.Write([]byte(get))
				default:
					t.Error("unexpected retry")
				}
			})
			state, evidence := c.ExchangeDPS(t.Context(), raw, false)
			if calls.Load() != 1 {
				t.Fatal("submission must stop after one POST")
			}
			if kind != "created" {
				want := ""
				if kind == "duplicate" {
					want = `{"kind":"UNRESOLVED","route":"SUBMIT","http_status":400,"processed_at":"` + fakeTime + `","codes":["E0014"]}`
				}
				if state != dispatch.Uncertain || string(evidence) != framed(want) {
					t.Fatal("ambiguous response decided or lost its code")
				}
				state, evidence = c.ExchangeDPS(t.Context(), raw, true)
				if calls.Load() != 3 {
					t.Fatal("unexpected recovery requests")
				}
			}
			route := `"route":"DOCUMENT","http_status":200`
			if kind == "created" {
				route = `"route":"SUBMIT","http_status":201`
			}
			if state != dispatch.Matched || string(evidence) != framed(`{"kind":"DOCUMENT",`+route+`,"processed_at":"`+fakeTime+`"}`)+xml || !bytes.Equal(raw, signed.Bytes()) || key.calls.Load() != 1 {
				t.Fatal("did not preserve exact validated document and proof")
			}
		})
	}
}

func TestExchangeDPSOnlyCorrelatedSubmitCanReject(t *testing.T) {
	refusal := envelope(t, map[string]any{"idDps": fakeID, "erros": []map[string]any{
		{"codigo": "E0714", "descricao": fakeIssuer, "complemento": fakeID, "parametros": []string{fakeKey}},
		{"codigo": "E1235", "descricao": "private authority message"},
	}})
	for _, tc := range []struct {
		name   string
		lookup bool
		status int
		body   string
		want   dispatch.State
		header string
	}{
		{"reviewed refusal", false, 400, refusal, dispatch.Rejected,
			`{"kind":"REFUSAL","route":"SUBMIT","http_status":400,"processed_at":"` + fakeTime + `","codes":["E0714","E1235"]}`},
		{"unknown code", false, 400, strings.Replace(refusal, "E1235", "E9999", 1), dispatch.Uncertain, unresolved("SUBMIT", 400, "E0714", "E9999")},
		{"mixed duplicate", false, 400, strings.Replace(refusal, "E0714", "E0014", 1), dispatch.Uncertain, unresolved("SUBMIT", 400, "E0014", "E1235")},
		{"free text code", false, 400, strings.Replace(refusal, "E1235", fakeIssuer, 1), dispatch.Uncertain,
			strings.Replace(unresolved("SUBMIT", 400, "E0714"), "]}", `],"omitted_codes":1}`, 1)},
		{"wrong declaration", false, 400, strings.ReplaceAll(refusal, fakeID, fakeID[:44]+"2"), dispatch.Uncertain, ""},
		{"no time", false, 400, strings.Replace(refusal, fakeTime, "0001-01-01T00:00:00Z", 1), dispatch.Uncertain, ""},
		{"proxy refusal", false, 502, refusal, dispatch.Uncertain, unresolved("SUBMIT", 502, "E0714", "E1235")},
		{"lookup refusal", true, 400, refusal, dispatch.Uncertain, unresolved("DPS", 400, "E0714", "E1235")},
		{"missing lookup", true, 404, "", dispatch.Uncertain, `{"kind":"UNRESOLVED","route":"DPS","http_status":404}`},
		{"missing document", false, 201, "", dispatch.Uncertain, ""},
		{"untrusted document", false, 201, success(t, true), dispatch.Uncertain, unresolved("SUBMIT", 201)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := localClient(t, fixtureValidator{nfseErr: errors.New(fakeKey)}, func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) != 1 || tc.lookup != (r.Method == http.MethodGet) {
					t.Error("unexpected transport attempt")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			state, evidence := c.ExchangeDPS(t.Context(), []byte(fixtureDPS()), tc.lookup)
			if state != tc.want || calls.Load() != 1 {
				t.Fatal("wrong state or attempt count")
			}
			// The exact bytes prove that no description, key or identifier stays.
			if string(evidence) != framed(tc.header) {
				t.Fatal("evidence must hold only reviewed codes and authority time")
			}
			if evidence != nil && !ValidEvidence([]byte(fixtureDPS()), state, evidence) {
				t.Fatal("the journal cannot reopen its own evidence")
			}
		})
	}
}

func TestExchangeDPSInvalidInputsStayLocal(t *testing.T) {
	c := localClient(t, fixtureValidator{}, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid exchange reached the network")
	})
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	raw := []byte(fixtureDPS())
	for _, lookup := range []bool{false, true} {
		check := func(client *Client, ctx context.Context, signed []byte) {
			t.Helper()
			if state, evidence := client.ExchangeDPS(ctx, signed, lookup); state != dispatch.Uncertain || evidence != nil {
				t.Error("invalid exchange returned a definitive result")
			}
		}
		check(nil, t.Context(), raw)
		check(&Client{}, t.Context(), raw)
		check(&Client{leaf: c.leaf, validator: fixtureValidator{}}, t.Context(), raw)
		check(&Client{leaf: c.leaf, http: c.http, validator: (*fixtureValidator)(nil)}, t.Context(), raw)
		check(&Client{leaf: c.leaf, http: c.http, validator: fixtureValidator{dpsErr: errors.New(fakeIssuer)}}, t.Context(), raw)
		check(c, cancelled, raw)
		check(c, t.Context(), nil)
		check(c, t.Context(), []byte("invalid DPS"))
		check(c, t.Context(), make([]byte, maxXML+1))
	}
}

func TestExchangeDPSRejectionEvidenceBounds(t *testing.T) {
	when := time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC)
	tooMany := make([]string, maxXML/8+1)
	for i := range tooMany {
		tooMany[i] = "E1235"
	}
	for _, invalid := range []*Rejection{
		nil, {ProcessedAt: when}, {Codes: []string{"E1235"}},
		{Codes: []string{"E1235", "E0014"}, ProcessedAt: when},
		{Codes: []string{fakeIssuer}, ProcessedAt: when},
		{Codes: []string{"E1235"}, ProcessedAt: when.AddDate(10000, 0, 0)},
		{Codes: tooMany, ProcessedAt: when},
	} {
		if rejectionEvidence(invalid) != nil {
			t.Error("retained incomplete, private or oversized rejection")
		}
	}
	valid := &Rejection{Codes: tooMany[:128], ProcessedAt: when}
	var result Rejection
	if raw := rejectionEvidence(valid); len(raw) > maxXML || json.Unmarshal(raw, &result) != nil || len(result.Codes) != len(valid.Codes) {
		t.Fatal("truncated a valid set of codes")
	}
}

// framed writes the version 2 envelope by hand, independently of seal.
func framed(header string) string {
	if header == "" {
		return ""
	}
	return string([]byte{2, 0, 0, byte(len(header) >> 8), byte(len(header))}) + header
}

func unresolved(route string, status int, codes ...string) string {
	raw := fmt.Sprintf(`{"kind":"UNRESOLVED","route":"%s","http_status":%d,"processed_at":"%s"`, route, status, fakeTime)
	if len(codes) > 0 {
		raw += `,"codes":["` + strings.Join(codes, `","`) + `"]`
	}
	return raw + "}"
}
