package nfe

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
)

var eventIdentity = sync.OnceValues(func() (*rsa.PrivateKey, []byte) {
	at := syntheticGoods("55").IssuedAt
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: sampleName}, NotBefore: at.Add(-time.Hour), NotAfter: at.Add(time.Hour),
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, nil
	}
	return key, der
})

// signEvent composes the MOC signature apart from the verifier. The order of
// detEvento and infEvento attributes needs no change in canonical form.
func signEvent(t *testing.T, e event.Event) []byte {
	t.Helper()
	key, der := eventIdentity()
	raw, err := PrepareEvent(e)
	if err != nil || key == nil {
		t.Fatal("no synthetic event", err)
	}
	const ds, canon = "http://www.w3.org/2000/09/xmldsig#", "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	body := strings.TrimSuffix(string(raw), "</evento>")
	_, inner, _ := strings.Cut(body, "<infEvento ")
	target := sha1.Sum([]byte(`<infEvento xmlns="` + nfeNS + `" ` + strings.NewReplacer("&#34;", `"`, "&#39;", "'").Replace(inner)))
	info := `<CanonicalizationMethod Algorithm="` + canon + `"></CanonicalizationMethod><SignatureMethod Algorithm="` + ds + `rsa-sha1"></SignatureMethod><Reference URI="#` + e.ID() +
		`"><Transforms><Transform Algorithm="` + ds + `enveloped-signature"></Transform><Transform Algorithm="` + canon + `"></Transform></Transforms><DigestMethod Algorithm="` + ds +
		`sha1"></DigestMethod><DigestValue>` + base64.StdEncoding.EncodeToString(target[:]) + "</DigestValue></Reference></SignedInfo>"
	sum := sha1.Sum([]byte(`<SignedInfo xmlns="` + ds + `">` + info))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA1, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return []byte(body + `<Signature xmlns="` + ds + `"><SignedInfo>` + info + "<SignatureValue>" + base64.StdEncoding.EncodeToString(sig) +
		"</SignatureValue><KeyInfo><X509Data><X509Certificate>" + base64.StdEncoding.EncodeToString(der) + "</X509Certificate></X509Data></KeyInfo></Signature></evento>")
}

type sampleEventPolicy struct {
	digest string
	deny   bool
	calls  []string
}

func (p *sampleEventPolicy) VerifyEvent(_ context.Context, e event.Event, _ uint64, signed []byte) (string, error) {
	_, der := eventIdentity()
	if p.digest != "" {
		return p.digest, nil
	}
	return VerifyCompactEvent(e, signed, der)
}

func (p *sampleEventPolicy) VerifyRegistration(_ context.Context, s EventScope, lookup bool, _ []byte) error {
	p.calls = append(p.calls, fmt.Sprint("registration ", lookup, s.CertificateDigest != [32]byte{}))
	return p.answer()
}

func (p *sampleEventPolicy) VerifyRefusal(_ context.Context, _ EventScope, status string, _ []byte) error {
	p.calls = append(p.calls, "refusal "+status)
	return p.answer()
}

func (p *sampleEventPolicy) answer() error {
	if p.deny {
		return ErrInvalid
	}
	return nil
}

func sampleEventBatch(t *testing.T, e event.Event) (*EventBatch, *sampleEventPolicy, []byte) {
	t.Helper()
	signed, policy := signEvent(t, e), &sampleEventPolicy{}
	_, der := eventIdentity()
	b, err := NewEventBatch(t.Context(), EventGate{synthetic: true}, e, 42, signed, sha256.Sum256(signed), sha256.Sum256(der), policy)
	if err != nil {
		t.Fatal(err)
	}
	return b, policy, signed
}

// B-BR-FIS-220. The zero gate follows the official status.
func TestEventGate(t *testing.T) {
	if (EventGate{}).Open() || EventProfile() != ProfileUnsupported {
		t.Fatal("the event dispatcher is open without official schemas")
	}
	e := syntheticEvent(t, event.Cancel, "55", 1)
	signed := signEvent(t, e)
	_, der := eventIdentity()
	if b, err := NewEventBatch(t.Context(), EventGate{}, e, 42, signed, sha256.Sum256(signed), sha256.Sum256(der), &sampleEventPolicy{}); b != nil || err != ErrInvalid {
		t.Fatal("a closed gate admitted an event")
	}
}

// B-BR-FIS-219.
func TestEventBatchAdmission(t *testing.T) {
	_, der := eventIdentity()
	pin := sha256.Sum256(der)
	for _, c := range eventCases {
		e := syntheticEvent(t, c.kind, c.model, c.sequence)
		b, _, signed := sampleEventBatch(t, e)
		body, err := b.Prepare(t.Context())
		if err != nil || !strings.HasPrefix(string(body), `<envEvento xmlns="`+nfeNS+`" versao="1.00"><idLote>42</idLote><evento `) || !strings.Contains(string(body), string(signed)) {
			t.Fatal("unexpected event batch", err)
		}
		admit := func(name string, ctx context.Context, x event.Event, lot uint64, doc []byte, frozen, leaf [32]byte, p EventPolicy) {
			t.Helper()
			if b, err := NewEventBatch(ctx, EventGate{synthetic: true}, x, lot, doc, frozen, leaf, p); b != nil || err != ErrInvalid {
				t.Errorf("%s/%s: %s admitted", c.kind, c.model, name)
			}
		}
		frozen, policy := sha256.Sum256(signed), &sampleEventPolicy{}
		cancelled, stop := context.WithCancel(t.Context())
		stop()
		admit("zero event", t.Context(), event.Event{}, 42, signed, frozen, pin, policy)
		admit("no lot", t.Context(), e, 0, signed, frozen, pin, policy)
		admit("other bytes", t.Context(), e, 42, signed, sha256.Sum256(der), pin, policy)
		admit("other leaf", t.Context(), e, 42, signed, frozen, frozen, policy)
		admit("no policy", t.Context(), e, 42, signed, frozen, pin, nil)
		admit("nil policy", t.Context(), e, 42, signed, frozen, pin, (*sampleEventPolicy)(nil))
		admit("other digest", t.Context(), e, 42, signed, frozen, pin, &sampleEventPolicy{digest: "AAAAAAAAAAAAAAAAAAAAAAAAAAA="})
		admit("ended context", cancelled, e, 42, signed, frozen, pin, policy)
		for name, change := range map[string][2]string{"text": {"sint", "sinT"}, "digest": {"<DigestValue>", "<DigestValue>A"}, "signature": {"<SignatureValue>", "<SignatureValue>A"},
			"environment": {"<tpAmb>2", "<tpAmb>1"}, "second reference": {"</SignedInfo>", "<Reference/></SignedInfo>"}} {
			changed := []byte(strings.Replace(string(signed), change[0], change[1], 1))
			if string(changed) == string(signed) {
				if name == "text" { // A letter has other text.
					continue
				}
				t.Fatalf("%s: ineffective edit", name)
			}
			admit(name, t.Context(), e, 42, changed, sha256.Sum256(changed), pin, policy)
		}
	}
	// Another decision over the same document cannot use this signature.
	admitted := signEvent(t, syntheticEvent(t, event.Correct, "55", 1))
	if _, err := VerifyCompactEvent(syntheticEvent(t, event.Correct, "55", 2), admitted, der); err != ErrInvalid {
		t.Error("signature of another sequence accepted")
	}
}

func consultation(key, status, records string) string {
	return `<env:Envelope xmlns:env="` + soapNS + `"><env:Body><nfeResultMsg xmlns="` + nfeNS + `/wsdl/NFeConsultaProtocolo4"><retConsSitNFe xmlns="` + nfeNS + `" versao="4.00">` +
		`<tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cStat>` + status + `</cStat><xMotivo>Teste</xMotivo><cUF>51</cUF><dhRecbto>2026-12-22T11:20:00-04:00</dhRecbto><chNFe>` + key + `</chNFe>` +
		records + `</retConsSitNFe></nfeResultMsg></env:Body></env:Envelope>`
}

func record(signed []byte, result string) string {
	return `<procEventoNFe versao="1.00">` + string(signed) + `<retEvento versao="1.00">` + result + `</retEvento></procEventoNFe>`
}

func TestEventBatchOutcomes(t *testing.T) {
	for _, c := range eventCases {
		e := syntheticEvent(t, c.kind, c.model, c.sequence)
		b, p, signed := sampleEventBatch(t, e)
		pin := [32]byte{1}
		for status, want := range map[string]string{"135": "matched", "501": "refused", "573": "", "136": "", "155": "", "999": ""} {
			number := eventNumber
			if status == "501" || status == "573" {
				number = ""
			}
			soap := []byte(eventReply(eventInfo(e, status, number)))
			_, matched := b.Match(t.Context(), soap)
			_, refused := b.Refused(t.Context(), soap)
			if (matched == nil) != (want == "matched") || (refused == nil) != (want == "refused") {
				t.Errorf("%s/%s: status %s: %v %v", c.kind, c.model, status, matched, refused)
			}
			found, err := b.MatchLookup(t.Context(), []byte(consultation(e.Key().Text, "101", record(signed, eventInfo(e, status, number)))), pin)
			if (err == nil) != (want == "matched") || err == nil && found.Protocol != eventNumber {
				t.Errorf("%s/%s: lookup status %s: %v", c.kind, c.model, status, err)
			}
			if o, ok := ObserveEvent(e, 42, false, soap); !ok || !slices.Equal(o.Codes, []string{"128", status}) || o.At.IsZero() {
				t.Errorf("status %s was not observed", status)
			}
		}
		if !slices.Contains(p.calls, "registration true true") || !slices.Contains(p.calls, "registration false false") || !slices.Contains(p.calls, "refusal 501") {
			t.Error("the policy did not judge every decisive reply", p.calls)
		}
		p.deny = true
		good := []byte(eventReply(eventInfo(e, "135", eventNumber)))
		if _, err := b.Match(t.Context(), good); err != ErrUncertain {
			t.Error("the policy was ignored")
		}
	}
}

// Only our own registered event decides a lookup.
func TestEventLookupCorrelation(t *testing.T) {
	e := syntheticEvent(t, event.Correct, "55", 2)
	b, _, signed := sampleEventBatch(t, e)
	pin := [32]byte{1}
	first := syntheticEvent(t, event.Correct, "55", 1)
	ours, other := record(signed, eventInfo(e, "135", eventNumber)), record(signEvent(t, first), eventInfo(first, "135", "151260000000098"))
	key := e.Key().Text
	good := consultation(key, "100", other+ours)
	if r, err := b.MatchLookup(t.Context(), []byte(good), pin); err != nil || r.Protocol != eventNumber {
		t.Fatal("registered event not found", err)
	}
	// The authority may drop the namespace that its envelope already declares.
	if _, err := b.MatchLookup(t.Context(), []byte(strings.Replace(good, `<evento xmlns="`+nfeNS+`"`, "<evento", 2)), pin); err != nil {
		t.Error("the same canonical event was refused", err)
	}
	if _, err := b.MatchLookup(t.Context(), []byte(good), [32]byte{}); err != ErrInvalid {
		t.Error("a lookup without a transport identity matched")
	}
	foreign := strings.Replace(string(signed), "Observa", "ObservA", 1)
	for name, soap := range map[string]string{
		"no events": consultation(key, "100", ""), "only another event": consultation(key, "100", other), "twice": consultation(key, "100", ours+ours),
		"another document":  consultation(eventKey(t, "55", "000000009", "1"), "100", ours),
		"same key, changed": consultation(key, "100", record([]byte(foreign), eventInfo(e, "135", eventNumber))),
		"unsigned":          consultation(key, "100", record([]byte(string(signed)[:strings.Index(string(signed), "<Signature")]+"</evento>"), eventInfo(e, "135", eventNumber))),
		"nameless event":    consultation(key, "100", ours+strings.Replace(other, "<nSeqEvento>1</nSeqEvento>", "", 1)),
		"no result":         consultation(key, "100", `<procEventoNFe versao="1.00">`+string(signed)+`</procEventoNFe>`),
		"unknown group":     consultation(key, "100", ours+"<extra/>"), "production": strings.Replace(good, "<tpAmb>2", "<tpAmb>1", 1),
		"other state": strings.Replace(good, "<cUF>51", "<cUF>35", 1), "old answer": strings.Replace(good, "T11:20:00", "T10:20:00", 1),
		"other service": strings.Replace(good, "NFeConsultaProtocolo4", "NFeRecepcaoEvento4", 1), "submission reply": eventReply(eventInfo(e, "135", eventNumber)), "empty": "",
	} {
		if r, err := b.MatchLookup(t.Context(), []byte(soap), pin); err != ErrUncertain || r != (EventReply{}) {
			t.Errorf("%s decided a lookup: %v", name, err)
		}
	}
}

func TestObserveEvent(t *testing.T) {
	e := syntheticEvent(t, event.Cancel, "65", 1)
	good := eventReply(eventInfo(e, "999", ""))
	start, end := strings.Index(good, "<retEvento "), strings.Index(good, "</retEnvEvento>")
	refused := strings.Replace(good[:start]+good[end:], "<cStat>128", "<cStat>215", 1)
	if o, ok := ObserveEvent(e, 42, false, []byte(refused)); !ok || !slices.Equal(o.Codes, []string{"215"}) || !o.At.IsZero() {
		t.Error("a refused lot was not observed", o, ok)
	}
	if o, ok := ObserveEvent(e, 42, true, []byte(consultation(e.Key().Text, "217", ""))); !ok || !slices.Equal(o.Codes, []string{"217"}) {
		t.Error("a consultation was not observed", o, ok)
	}
	for name, soap := range map[string]string{"lot": strings.Replace(good, "<idLote>42", "<idLote>43", 1), "key": strings.Replace(good, e.Key().Text, eventKey(t, "65", "000000009", "1"), 1),
		"environment": strings.Replace(good, "<tpAmb>2", "<tpAmb>1", 1), "text": "unavailable", "no status": strings.Replace(good, "<cStat>999", "<cStat>x", 1)} {
		if _, ok := ObserveEvent(e, 42, false, []byte(soap)); ok {
			t.Errorf("%s: a foreign reply was kept as ours", name)
		}
	}
	if _, ok := ObserveEvent(event.Event{}, 42, false, []byte(good)); ok {
		t.Error("zero event observed")
	}
}
