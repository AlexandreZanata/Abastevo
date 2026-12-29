package nfse

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestProcessingEvidence(t *testing.T) {
	dps := []byte(fixtureDPS())
	good := envelope(t, map[string]any{"idDps": fakeID, "chaveAcesso": fakeKey, "nfseXmlGZipB64": packed(t, fixtureNFSe()),
		"alertas": []map[string]string{{"codigo": "A0001", "descricao": fakeIssuer}}})
	denied := envelope(t, map[string]any{"idDPS": fakeID, "erros": []map[string]string{{"codigo": "E0714", "descricao": fakeIssuer}}})
	client := localClient(t, fixtureValidator{}, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		_, _ = w.Write([]byte(good))
	})
	result, err := client.Submit(t.Context(), dps)
	if err != nil || result.ProcessedAt.IsZero() || !slices.Equal(result.AlertCodes, []string{"A0001"}) {
		t.Fatal("missing restricted evidence")
	}
	rejecting := localClient(t, fixtureValidator{}, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(denied))
	})
	_, err = rejecting.Submit(t.Context(), dps)
	var rejection *Rejection
	if !errors.As(err, &rejection) || !errors.Is(err, ErrRejected) || rejection.ProcessedAt.IsZero() ||
		!slices.Equal(rejection.Codes, []string{"E0714"}) || strings.Contains(err.Error(), fakeIssuer) {
		t.Error("missing or private rejection evidence")
	}
}

func TestRestrictedProjectionGuards(t *testing.T) {
	for _, tc := range [][2]string{
		{`<DPS xmlns=`, `<DPS xmlns="http://www.sped.fazenda.gov.br/nfse" xmlns=`},
		{"<serv>", `<serv Id="` + fakeID + `">`},
		{"<SignatureValue>AA==</SignatureValue>", ""},
		{"<SignatureValue>AA==</SignatureValue>", "<SignatureValue/>"},
		{"<tpAmb>2</tpAmb>", "<tpAmb>2<x/>1</tpAmb>"},
		{"<serie>1", "<serie>50000"},
	} {
		xml := strings.Replace(fixtureDPS(), tc[0], tc[1], 1)
		if _, ok := inspect([]byte(xml), ""); ok {
			t.Errorf("unsafe or out-of-profile %s accepted", tc[0])
		}
	}
}

func TestUntrustedMedia(t *testing.T) {
	get := success(t, false)
	for _, tc := range [][2]string{
		{"Content-Type", "application/json; charset=ascii"}, {"Content-Type", "text/html"}, {"Content-Encoding", "gzip"},
	} {
		c := localClient(t, fixtureValidator{}, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(tc[0], tc[1])
			_, _ = w.Write([]byte(get))
		})
		if _, err := c.Lookup(t.Context(), fakeKey); err != ErrUncertain {
			t.Errorf("accepted %v", tc)
		}
	}
}
