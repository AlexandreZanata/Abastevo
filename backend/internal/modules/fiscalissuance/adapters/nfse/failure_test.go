package nfse

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestUncertainOrRejected(t *testing.T) {
	good := success(t, true)
	bad := func(from, to string) string { return strings.Replace(good, from, to, 1) }
	denied := func(code string) string {
		return envelope(t, map[string]any{"idDPS": fakeID, "erros": []map[string]string{{"Codigo": code, "Descricao": fakeIssuer}}})
	}
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"duplicate", 400, denied("E0014"), ErrUncertain},
		{"unknown code", 400, denied("E9999"), ErrUncertain},
		{"schema rejection", 400, denied("E1235"), ErrRejected},
		{"unmatched rejection", 400, strings.Replace(denied("E1235"), fakeID, "other", 1), ErrUncertain},
		{"invalid signature", 400, denied("E0714"), ErrRejected},
		{"proxy", 502, denied("E1235"), ErrUncertain},
		{"redirect", 307, good, ErrUncertain},
		{"rate limit", 429, good, ErrUncertain},
		{"missing mapping", 201, success(t, false), ErrUncertain},
		{"duplicate id", 201, bad(`"idDps"`, `"idDPS":"`+fakeID+`","idDps"`), ErrUncertain},
		{"duplicate key", 201, bad(`"chaveAcesso"`, `"chaveAcesso":"","chaveAcesso"`), ErrUncertain},
		{"wrong key", 201, bad(fakeKey, fakeKey[:49]+"1"), ErrUncertain},
		{"wrong ID", 201, bad(fakeID, fakeID[:44]+"2"), ErrUncertain},
		{"production", 201, bad(`"tipoAmbiente":2`, `"tipoAmbiente":1`), ErrUncertain},
		{"invalid time", 201, bad(fakeTime, "invalid"), ErrUncertain},
		{"trailing JSON", 201, good + good, ErrUncertain},
		{"oversize", 201, good + strings.Repeat(" ", maxEnvelope), ErrUncertain},
		{"no body", 201, "", ErrUncertain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := localClient(t, fixtureValidator{}, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tc.status == 307 {
					w.Header().Set("Location", "/untrusted")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			result, err := c.Submit(t.Context(), []byte(fixtureDPS()))
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), fakeIssuer) || len(result.XML) > 0 || calls.Load() != 1 {
				t.Fatalf("unexpected outcome %v after %d calls", err, calls.Load())
			}
		})
	}
}

func TestUntrustedXML(t *testing.T) {
	xml := fixtureNFSe()
	gz, _ := base64.StdEncoding.DecodeString(packed(t, xml))
	for name, invalid := range map[string]string{
		"base64":                 "!bad",
		"gzip":                   "AAAA",
		"trailing gzip":          base64.StdEncoding.EncodeToString(append(gz, gz...)),
		"truncated gzip":         base64.StdEncoding.EncodeToString(gz[:len(gz)-1]),
		"decompressed expansion": packed(t, xml+strings.Repeat(" ", maxXML)),
		"doctype":                packed(t, "<!DOCTYPE NFSe>"+xml),
		"wrong embedded DPS":     packed(t, strings.ReplaceAll(xml, fakeID, fakeID[:44]+"3")),
		"wrong provider":         packed(t, strings.Replace(xml, fakeIssuer, "XXTEST00000000", 2)),
		"wrong signature":        packed(t, strings.Replace(xml, "#NFS", "#DPS", 1)),
		"wrong status":           packed(t, strings.Replace(xml, ">100<", ">103<", 1)),
		"missing signature":      packed(t, strings.Replace(xml, placeholder("NFS"+fakeKey), "", 1)),
		"production DPS":         packed(t, strings.Replace(xml, "<tpAmb>2", "<tpAmb>1", 1)),
		"wrong xmlns":            packed(t, strings.Replace(xml, "www.sped", "other", 1)),
		"multiple DPS":           packed(t, strings.Replace(xml, "</infNFSe>", fixtureDPS()+"</infNFSe>", 1)),
		"changed signed content": packed(t, strings.Replace(xml, "<vServ>1.00", "<vServ>2.00", 1)),
	} {
		t.Run(name, func(t *testing.T) {
			body := envelope(t, map[string]any{"nfseXmlGZipB64": invalid, "chaveAcesso": fakeKey, "idDps": fakeID})
			c := localClient(t, fixtureValidator{}, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(201)
				_, _ = w.Write([]byte(body))
			})
			if _, err := c.Submit(t.Context(), []byte(fixtureDPS())); err != ErrUncertain {
				t.Fatalf("unexpected error %v", err)
			}
		})
	}
}

func TestLookupAndReconciliationBoundaries(t *testing.T) {
	get := success(t, false)
	mapping := envelope(t, map[string]any{"idDps": fakeID[:44] + "2", "chaveAcesso": fakeKey})
	var calls atomic.Int32
	c := localClient(t, fixtureValidator{nfseErr: errors.New(fakeKey)}, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.Contains(r.URL.Path, "/dps/") {
			_, _ = w.Write([]byte(mapping))
			return
		}
		_, _ = w.Write([]byte(get))
	})
	if _, err := c.Reconcile(t.Context(), []byte(fixtureDPS())); err != ErrUncertain || calls.Load() != 1 {
		t.Error("followed unrelated mapping")
	}
	if _, err := c.Lookup(t.Context(), fakeKey); err != ErrUncertain {
		t.Error("authority signature not checked")
	}
	missing := localClient(t, fixtureValidator{}, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
	if _, err := missing.Reconcile(t.Context(), []byte(fixtureDPS())); err != ErrNotFound {
		t.Error("missing DPS")
	}
	if _, err := missing.Lookup(t.Context(), fakeKey); err != ErrNotFound {
		t.Error("missing NFS-e")
	}
	if _, err := missing.Submit(t.Context(), []byte(fixtureDPS())); err != ErrUncertain {
		t.Error("ambiguous POST")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Submit(ctx, []byte(fixtureDPS())); err != ErrUncertain || calls.Load() != 2 {
		t.Error("canceled operation escaped")
	}
}

func TestConcurrentLookup(t *testing.T) {
	get := success(t, false)
	c := localClient(t, fixtureValidator{}, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(get)) })
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := c.Lookup(t.Context(), fakeKey); err != nil {
				t.Errorf("lookup: %v", err)
			}
		})
	}
	wg.Wait()
}
