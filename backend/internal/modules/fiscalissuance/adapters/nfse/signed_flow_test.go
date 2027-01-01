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

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
)

// A placeholder authority envelope can test correlation and schema only.
func syntheticResponse(s dps.Snapshot, signed []byte) (key, xml string) {
	key = s.IssueCity + "22" + s.ProviderCNPJ + fakeKey[23:40] + fmt.Sprintf("%05d", s.Series) + fakeKey[45:]
	xml = strings.NewReplacer(
		fixtureDPS(), string(signed), fakeKey, key, fakeIssuer, s.ProviderCNPJ,
		"0000000</cMun><UF>SP", s.IssueCity+"</cMun><UF>MT",
		"1.00</vLiq>", decimal2(s.GrossCentavos)+"</vLiq>",
	).Replace(fixtureNFSe())
	return key, xml
}

func TestSignedDPSRestrictedSchema(t *testing.T) {
	dir := restrictedSchemas(t)
	k := localKey(t)
	for year := 2026; year <= 2030; year++ {
		t.Run(fmt.Sprint(year), func(t *testing.T) {
			s := exampleDPS()
			if year > 2026 {
				s.Facts.Competence = fmt.Sprintf("%d-11-01", year)
				s.IssuedAt = s.IssuedAt.AddDate(year-2026, 0, 0)
				s.ProviderIM = "123456"
				s.MunicipalCode = "001"
				s.NBS = "120012000"
				s.RTC = &dps.RTC{Operation: "050101", CST: "000", Classification: "000001"}
			}
			der := signingDER(t, k, s.ProviderCNPJ, s.IssuedAt)
			signed, err := SignDPS(t.Context(), s, k, der, func() time.Time { return s.IssuedAt }, permitExample)
			if err != nil {
				t.Fatal(err)
			}
			raw := string(signed.Bytes())
			checkRestrictedXSD(t, dir, "DPS", raw, true)
			checkRestrictedXSD(t, dir, "DPS", strings.Replace(raw, "123.45</vServ>", "123.456</vServ>", 1), false)
			_, xml := syntheticResponse(s, signed.Bytes())
			checkRestrictedXSD(t, dir, "NFSe", xml, true)
			if year > 2026 {
				for _, v := range []string{"<IBSCBS>", "<IM>123456</IM>", "<cTribMun>001</cTribMun>", "<cNBS>120012000</cNBS>", "<cIndOp>050101</cIndOp>", "<CST>000</CST><cClassTrib>000001</cClassTrib>"} {
					if strings.Count(raw, v) != 1 {
						t.Fatal("missing or duplicate classification")
					}
				}
			}
		})
	}
}

type syntheticPolicy struct {
	fixtureValidator
	snapshot dps.Snapshot
	pin      []byte
}

func (p syntheticPolicy) ValidateDPS(_ context.Context, raw []byte) error {
	return VerifyDPS(raw, p.snapshot, p.pin, p.snapshot.IssuedAt)
}

func TestSignedDPSLostReplyAndRecovery(t *testing.T) {
	s := exampleDPS()
	signer := &countedKey{PrivateKey: localKey(t)}
	der := signingDER(t, signer.PrivateKey, s.ProviderCNPJ, s.IssuedAt)
	signed, err := SignDPS(t.Context(), s, signer, der, func() time.Time { return s.IssuedAt }, permitExample)
	if err != nil {
		t.Fatal(err)
	}
	raw := signed.Bytes()
	key, xml := syntheticResponse(s, raw)
	mapping := envelope(t, map[string]any{"idDps": s.ID()[3:], "chaveAcesso": key})
	response := func(v string) string {
		return envelope(t, map[string]any{"chaveAcesso": key, "nfseXmlGZipB64": packed(t, v)})
	}
	good := response(xml)
	// A different key and leaf can sign exactly the same infDPS. Neither
	// the lookup key nor a validator accepting both issuers suffices.
	other := localKey(t)
	alternate, err := SignDPS(t.Context(), s, other, signingDER(t, other, s.ProviderCNPJ, s.IssuedAt), func() time.Time { return s.IssuedAt }, permitExample)
	if err != nil {
		t.Fatal(err)
	}
	replaced := response(strings.Replace(xml, string(raw), string(alternate.Bytes()), 1))
	var calls atomic.Int32
	policy := syntheticPolicy{snapshot: s, pin: der}
	c := localClient(t, policy, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		switch n {
		case 1:
			var body map[string]string
			if r.Method != "POST" || r.URL.Path != prefix+"/nfse" || json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("wrong submission")
				return
			}
			got, ok := decodeNFSe(body["dpsXmlGZipB64"])
			if !ok || !bytes.Equal(got, raw) || policy.ValidateDPS(r.Context(), got) != nil {
				t.Error("invalid wire proof")
			}
			panic(http.ErrAbortHandler)
		case 2, 4:
			if r.Method != "GET" || r.URL.Path != prefix+"/dps/"+s.ID()[3:] {
				t.Error("unexpected mapping request")
			}
			fmt.Fprint(w, mapping)
		case 3, 5:
			if r.Method != "GET" || r.URL.Path != prefix+"/nfse/"+key {
				t.Error("unexpected lookup")
			}
			if n == 3 {
				fmt.Fprint(w, replaced)
			} else {
				fmt.Fprint(w, good)
			}
		default:
			t.Error("extra attempt")
		}
	})
	if _, err := c.Submit(t.Context(), alternate.Bytes()); !errors.Is(err, ErrInvalid) || calls.Load() != 0 {
		t.Fatal("wrong pin admitted")
	}
	if _, err := c.Submit(t.Context(), raw); !errors.Is(err, ErrUncertain) || calls.Load() != 1 {
		t.Fatal("ambiguous submission")
	}
	if r, err := c.Reconcile(t.Context(), raw); !errors.Is(err, ErrUncertain) || len(r.XML) != 0 {
		t.Error("accepted another valid signature over the same declaration")
	}
	r, err := c.Reconcile(t.Context(), raw)
	if err != nil || r.DPSID != s.ID() || r.AccessKey != key || string(r.XML) != xml || calls.Load() != 5 || signer.calls.Load() != 1 {
		t.Fatal("recovery did not preserve original proof")
	}
}
