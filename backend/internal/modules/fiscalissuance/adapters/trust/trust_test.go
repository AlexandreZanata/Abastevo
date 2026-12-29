package trust_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/trust"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
)

// Every authority below exists only in this process.
const issuer = "ZZTEST00000101"

var issued = time.Date(2026, 12, 22, 11, 0, 0, 0, time.FixedZone("", -4*3600))

func now() time.Time { return issued.Add(time.Hour) }

var keys = sync.OnceValue(func() (k [4]*rsa.PrivateKey) {
	for i := range k {
		var err error
		if k[i], err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
			panic("synthetic key unavailable")
		}
	}
	return k
})

func tlv(tag byte, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	if len(body) > 127 {
		panic("long synthetic DER")
	}
	return append([]byte{tag, byte(len(body))}, body...)
}

func companyName(id string) []byte {
	return tlv(0xa0, []byte{6, 5, 0x60, 0x4c, 1, 3, 3}, tlv(0xa0, tlv(4, []byte(id))))
}

func san(names ...[]byte) pkix.Extension {
	return pkix.Extension{Id: asn1.ObjectIdentifier{2, 5, 29, 17}, Value: tlv(0x30, names...)}
}

func authority(name string, serial int64) *x509.Certificate {
	return &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: name}, NotBefore: issued.AddDate(-1, 0, 0), NotAfter: issued.AddDate(5, 0, 0),
		BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
}

func holder() *x509.Certificate {
	return &x509.Certificate{SerialNumber: big.NewInt(77), Subject: pkix.Name{CommonName: "Synthetic holder"}, NotBefore: issued.Add(-time.Hour), NotAfter: issued.AddDate(1, 0, 0),
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment, ExtraExtensions: []pkix.Extension{san(companyName(issuer))}}
}

func issue(t *testing.T, template, parent *x509.Certificate, public any, signer *rsa.PrivateKey) *x509.Certificate {
	t.Helper()
	der, err := x509.CreateCertificate(rand.Reader, template, parent, public, signer)
	if err != nil {
		t.Fatal("synthetic certificate unavailable")
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal("invalid synthetic certificate")
	}
	return c
}

type pki struct{ root, middle, leaf *x509.Certificate }

func newPKI(t *testing.T, change ...func(middle, leaf *x509.Certificate)) pki {
	t.Helper()
	k := keys()
	middle, leaf := authority("Synthetic intermediate", 2), holder()
	for _, f := range change {
		f(middle, leaf)
	}
	p := pki{root: issue(t, authority("Synthetic root", 1), authority("Synthetic root", 1), &k[0].PublicKey, k[0])}
	p.middle = issue(t, middle, p.root, &k[1].PublicKey, k[0])
	p.leaf = issue(t, leaf, p.middle, &k[2].PublicKey, k[1])
	return p
}

func list(t *testing.T, ca *x509.Certificate, key *rsa.PrivateKey, change func(*x509.RevocationList)) []byte {
	t.Helper()
	l := &x509.RevocationList{Number: big.NewInt(1), ThisUpdate: issued, NextUpdate: issued.AddDate(0, 0, 7)}
	if change != nil {
		change(l)
	}
	der, err := x509.CreateRevocationList(rand.Reader, l, ca, key)
	if err != nil {
		t.Fatal("synthetic list unavailable")
	}
	return der
}

func revoke(serial int64) func(*x509.RevocationList) {
	return func(l *x509.RevocationList) {
		l.RevokedCertificateEntries = []x509.RevocationListEntry{{SerialNumber: big.NewInt(serial), RevocationTime: issued.Add(30 * time.Minute)}}
	}
}

func lists(t *testing.T, der ...[]byte) *trust.Lists {
	t.Helper()
	l, err := trust.NewLists(48*time.Hour, der...)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func goodLists(t *testing.T, p pki) *trust.Lists {
	t.Helper()
	return lists(t, list(t, p.root, keys()[0], nil), list(t, p.middle, keys()[1], nil))
}

func (p pki) verifier(t *testing.T, r trust.Revocation) *trust.Verifier {
	t.Helper()
	v, err := trust.New(trust.Config{Anchors: []*x509.Certificate{p.root}, Intermediates: []*x509.Certificate{p.middle}, Revocation: r, Clock: now})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func approve(context.Context, []byte, [32]byte) error { return nil }

func syntheticSale(model string) goods.Snapshot {
	s := goods.Snapshot{Scenario: goods.Scenario, Model: model, Series: 1, Number: 7, NumericCode: "48261537", IssuedAt: issued, IssuerName: "Teste & Cia", IssuerCNPJ: issuer, IssuerIE: "000000001",
		IssuerAddress: goods.Address{Street: "Rua <A> 'B' \"C\"", Number: "01", District: "Teste", PostalCode: "78890000"}, SKU: "MESA-01", Unit: "UN", QuantityMilli: 2500, AmountCentavos: 12345,
		Profile: product.Profile{Description: "Mesa <A> & sintética", NCM: "94033000", Origin: "0", GTIN: "SEM GTIN"}}
	if model == "55" {
		s.BuyerCNPJ, s.BuyerAddress = "ZZBUYER0000140", goods.Address{Street: "Rua B", Number: "02", District: "Teste B", PostalCode: "78890001"}
	}
	return s
}

func review() event.Review {
	return event.Review{Reference: "Synthetic reviewed rule", ReviewedAt: issued, From: issued, Until: issued.AddDate(1, 0, 0)}
}

func syntheticCancellation(t *testing.T) event.Event {
	t.Helper()
	e, err := event.Admit(event.Original{AccessKey: syntheticSale("55").AccessKey(), Protocol: "151260000000001", IssuedAt: issued, AuthorizedAt: issued,
		Authorized: event.Yes, Circulated: event.No, Receivable: event.No, Blocked: event.No},
		event.Request{Kind: event.Cancel, Sequence: 1, At: issued.Add(time.Minute), Reason: `Venda <sintética> & "desfeita"`},
		event.Rule{Kind: event.Cancel, Model: "55", Window: time.Hour, MaxSequence: 1, Review: review()}, now())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func syntheticDisposal(t *testing.T) event.Disposal {
	t.Helper()
	d, err := event.Dispose(event.Gap{Issuer: issuer, Model: "65", Series: 1, First: 8, Last: 12, BrokenAt: issued, Unused: event.Yes, Reason: "Falha sintética & isolada"},
		event.DisposalRule{Model: "65", LastDay: 10, MaxRange: 10, Review: review()}, now())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func documents(t *testing.T) map[string][]byte {
	t.Helper()
	docs := map[string][]byte{}
	put := func(name string, raw []byte, err error) {
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		docs[name] = raw
	}
	raw, err := nfe.PrepareEvent(syntheticCancellation(t))
	put("evento", raw, err)
	raw, err = nfe.PrepareDisposal(syntheticDisposal(t))
	put("inutNFe", raw, err)
	raw, err = nfe.PrepareGoods(syntheticSale("55"))
	put("NFe", raw, err)
	raw, err = nfe.PrepareGoodsWithQR(syntheticSale("65"))
	put("NFe 65", raw, err)
	return docs
}

func sign(t *testing.T, p pki, v *trust.Verifier, unsigned []byte) []byte {
	t.Helper()
	s, err := trust.NewSigner(t.Context(), v, keys()[2], p.leaf.Raw, issuer, approve)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := s.Sign(t.Context(), unsigned)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func TestSignAndVerify(t *testing.T) {
	p := newPKI(t)
	v := p.verifier(t, goodLists(t, p))
	for name, unsigned := range documents(t) {
		signed := sign(t, p, v, unsigned)
		d, err := v.Verify(t.Context(), signed, issuer)
		if err != nil || !strings.HasPrefix(name, d.Kind) || d.Issuer != issuer || d.ID == "" || (d.AccessKey == "") != (name == "inutNFe") || d.Reference == "" || d.SHA256 == d.Leaf {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := v.Verify(t.Context(), unsigned, issuer); err != trust.ErrRefused {
			t.Errorf("%s: unsigned document verified", name)
		}
		if _, err := v.Verify(t.Context(), signed, "ZZBUYER0000140"); err != trust.ErrRefused {
			t.Errorf("%s: another company accepted", name)
		}
		switch name {
		case "evento":
			if nfe.CheckSignedEvent(syntheticCancellation(t), signed) != nil {
				t.Error("signed event does not match its decision")
			}
		case "inutNFe":
			if nfe.CheckSignedDisposal(syntheticDisposal(t), signed) != nil {
				t.Error("signed disposal does not match its decision")
			}
		case "NFe":
			// The older verifier rebuilds the bytes instead of parsing them.
			if ref, err := nfe.VerifyCompact55(syntheticSale("55"), signed, p.leaf.Raw); err != nil || ref != d.Reference {
				t.Error("verifiers disagree")
			}
		}
	}
}

// B-BR-FIS-170 and 173.
func TestVerifyRefusesEdits(t *testing.T) {
	p := newPKI(t)
	v := p.verifier(t, goodLists(t, p))
	docs := documents(t)
	common := map[string][2]string{
		"production":        {"<tpAmb>2", "<tpAmb>1"},
		"reference":         {`URI="#`, `URI="#x`},
		"empty reference":   {`URI="#ID`, `URI="" x="#ID`},
		"digest algorithm":  {"xmldsig#sha1", "xmldsig#sha256"},
		"signature method":  {"xmldsig#rsa-sha1", "xmldsig#hmac-sha1"},
		"c14n method":       {`<CanonicalizationMethod Algorithm="http://www.w3.org/TR/2001/REC-xml-c14n-20010315"`, `<CanonicalizationMethod Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"`},
		"extra transform":   {"</Transforms>", `<Transform Algorithm="x"/></Transforms>`},
		"ancestor prefix":   {`xmlns="http://www.portalfiscal.inf.br/nfe"`, `xmlns:x="urn:x" xmlns="http://www.portalfiscal.inf.br/nfe"`},
		"second signature":  {"<Signature ", `<Signature xmlns="http://www.w3.org/2000/09/xmldsig#"/><Signature `},
		"key name":          {"<KeyInfo>", "<KeyInfo><KeyName>x</KeyName>"},
		"second leaf":       {"<X509Certificate>", "<X509Certificate>AA==</X509Certificate><X509Certificate>"},
		"certificate break": {"<X509Certificate>", "<X509Certificate>\n"},
		"comment":           {"<SignedInfo>", "<!-- --><SignedInfo>"},
		"whitespace":        {"<SignedInfo>", "\n<SignedInfo>"},
		"object":            {"</Signature>", "<Object/></Signature>"},
		"signature id":      {`<SignatureValue>`, `<SignatureValue Id="x">`},
	}
	edits := map[string]map[string][2]string{
		"evento": {"reason": {"desfeita", "refeita"}, "sequence": {"<nSeqEvento>1", "<nSeqEvento>2"}, "author": {"<CNPJ>" + issuer, "<CNPJ>ZZBUYER0000140"}, "state": {"<cOrgao>51", "<cOrgao>35"},
			"key digit": {"<chNFe>5126", "<chNFe>5127"}, "duplicate field": {"<tpAmb>", "<tpAmb>2</tpAmb><tpAmb>"}, "nested id": {"<detEvento ", `<detEvento id="x" `}},
		"inutNFe": {"range": {"<nNFFin>12", "<nNFFin>13"}, "issuer": {"<CNPJ>" + issuer, "<CNPJ>ZZBUYER0000140"}, "service": {"INUTILIZAR", "CONSULTAR"}},
		"NFe": {"total": {"<vNF>123.45", "<vNF>123.46"}, "number": {"<nNF>7", "<nNF>8"}, "month": {"<dhEmi>2026-12", "<dhEmi>2026-11"}, "digit": {"<cDV>7", "<cDV>8"},
			"moved target": {"</infNFe>", "</infNFe><infNFe/>"}, "issuer": {"<emit><CNPJ>" + issuer, "<emit><CNPJ>ZZBUYER0000140"}},
	}
	for name, specific := range edits {
		signed := string(sign(t, p, v, docs[name]))
		for _, group := range []map[string][2]string{common, specific} {
			for edit, change := range group {
				if edit == "empty reference" && name == "NFe" {
					continue // Its identifier has another prefix.
				}
				changed := strings.Replace(signed, change[0], change[1], 1)
				if changed == signed {
					t.Fatalf("%s: ineffective edit %s", name, edit)
				}
				if d, err := v.Verify(t.Context(), []byte(changed), issuer); err != trust.ErrRefused || d != (trust.Document{}) {
					t.Errorf("%s: %s accepted", name, edit)
				}
			}
		}
		i := strings.Index(signed, "<SignatureValue>") + len("<SignatureValue>")
		flipped := []byte(signed)
		flipped[i] ^= 1
		if _, err := v.Verify(t.Context(), flipped, issuer); err == nil {
			t.Errorf("%s: changed signature accepted", name)
		}
	}
	for name, raw := range map[string][]byte{"empty": nil, "other root": []byte(`<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe"><x/></nfeProc>`), "large": bytes.Repeat([]byte("<"), 600<<10)} {
		if _, err := v.Verify(t.Context(), raw, issuer); err != trust.ErrRefused {
			t.Errorf("%s accepted", name)
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := v.Verify(cancelled, sign(t, p, v, docs["evento"]), issuer); err != trust.ErrRefused {
		t.Error("cancelled verification succeeded")
	}
}

// B-BR-FIS-171.
func TestClosedWithoutAnchors(t *testing.T) {
	p := newPKI(t)
	good := goodLists(t, p)
	var missing *trust.Lists
	for name, c := range map[string]trust.Config{
		"zero":           {},
		"no anchor":      {Intermediates: []*x509.Certificate{p.root, p.middle}, Revocation: good, Clock: now},
		"no revocation":  {Anchors: []*x509.Certificate{p.root}, Clock: now},
		"nil revocation": {Anchors: []*x509.Certificate{p.root}, Clock: now, Revocation: missing},
		"no clock":       {Anchors: []*x509.Certificate{p.root}, Revocation: good},
		"leaf anchor":    {Anchors: []*x509.Certificate{p.leaf}, Revocation: good, Clock: now},
		"nil anchor":     {Anchors: []*x509.Certificate{nil}, Revocation: good, Clock: now},
	} {
		if v, err := trust.New(c); err != trust.ErrClosed || v != nil {
			t.Errorf("%s opened", name)
		}
	}
	signed := sign(t, p, p.verifier(t, good), documents(t)["evento"])
	device := &device{key: keys()[2]}
	for _, v := range []*trust.Verifier{nil, {}} {
		if _, err := v.Verify(t.Context(), signed, issuer); err != trust.ErrClosed {
			t.Error("closed verifier answered")
		}
		if s, err := trust.NewSigner(t.Context(), v, device, p.leaf.Raw, issuer, approve); err != trust.ErrClosed || s != nil {
			t.Error("closed signer created")
		}
	}
	for _, s := range []*trust.Signer{nil, {}} {
		if _, err := s.Sign(t.Context(), documents(t)["evento"]); err != trust.ErrClosed {
			t.Error("closed signer answered")
		}
	}
	if device.calls != 0 {
		t.Error("key used without trust")
	}
}

func TestVerifyRefusesCredentials(t *testing.T) {
	base := newPKI(t)
	docs := documents(t)
	signed := sign(t, base, base.verifier(t, goodLists(t, base)), docs["evento"])
	// Rebuild only KeyInfo. Trust fails before the signature is considered.
	with := func(leaf *x509.Certificate) []byte {
		doc := string(signed)
		start := strings.Index(doc, "<X509Certificate>") + len("<X509Certificate>")
		end := strings.Index(doc, "</X509Certificate>")
		return []byte(doc[:start] + base64.StdEncoding.EncodeToString(leaf.Raw) + doc[end:])
	}
	if _, err := base.verifier(t, goodLists(t, base)).Verify(t.Context(), with(base.leaf), issuer); err != nil {
		t.Fatal("control refused")
	}
	for name, change := range map[string]func(middle, leaf *x509.Certificate){
		"expired now":          func(_, l *x509.Certificate) { l.NotAfter = issued.Add(30 * time.Minute) },
		"later than document":  func(_, l *x509.Certificate) { l.NotBefore = issued.Add(5 * time.Minute) },
		"expired intermediate": func(m, _ *x509.Certificate) { m.NotAfter = issued.Add(30 * time.Minute) },
		"late intermediate":    func(m, _ *x509.Certificate) { m.NotBefore = issued.Add(5 * time.Minute) },
		"authority leaf":       func(_, l *x509.Certificate) { l.IsCA = true },
		"signing authority":    func(_, l *x509.Certificate) { l.KeyUsage |= x509.KeyUsageCertSign },
		"no commitment":        func(_, l *x509.Certificate) { l.KeyUsage = x509.KeyUsageDigitalSignature },
		"no usage":             func(_, l *x509.Certificate) { l.KeyUsage = 0 },
		"other company":        func(_, l *x509.Certificate) { l.ExtraExtensions = []pkix.Extension{san(companyName("ZZBUYER0000140"))} },
		"branch":               func(_, l *x509.Certificate) { l.ExtraExtensions = []pkix.Extension{san(companyName("ZZTEST00000284"))} },
		"no company":           func(_, l *x509.Certificate) { l.ExtraExtensions = nil },
		"name alone":           func(_, l *x509.Certificate) { l.ExtraExtensions, l.Subject.CommonName = nil, issuer },
		"two companies": func(_, l *x509.Certificate) {
			l.ExtraExtensions = []pkix.Extension{san(companyName(issuer), companyName(issuer))}
		},
		"unknown critical": func(_, l *x509.Certificate) {
			l.ExtraExtensions = append(l.ExtraExtensions, pkix.Extension{Id: asn1.ObjectIdentifier{1, 2, 3, 4}, Critical: true, Value: []byte{5, 0}})
		},
	} {
		p := newPKI(t, change)
		if _, err := p.verifier(t, always(trust.Good)).Verify(t.Context(), with(p.leaf), issuer); err != trust.ErrRefused {
			t.Errorf("%s accepted", name)
		}
	}

	k := keys()
	weak, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Skip("weak synthetic keys are unavailable") // A stricter toolchain.
	}
	curve, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	other := issue(t, authority("Synthetic root", 1), authority("Synthetic root", 1), &k[3].PublicKey, k[3])
	impostor := issue(t, authority("Synthetic intermediate", 2), other, &k[3].PublicKey, k[3])
	for name, leaf := range map[string]*x509.Certificate{
		"weak key":              issue(t, holder(), base.middle, &weak.PublicKey, k[1]),
		"elliptic key":          issue(t, holder(), base.middle, &curve.PublicKey, k[1]),
		"self signed":           issue(t, holder(), holder(), &k[2].PublicKey, k[2]),
		"same-name root":        issue(t, holder(), other, &k[2].PublicKey, k[3]),
		"impostor intermediate": issue(t, holder(), impostor, &k[2].PublicKey, k[3]),
	} {
		if _, err := base.verifier(t, always(trust.Good)).Verify(t.Context(), with(leaf), issuer); err != trust.ErrRefused {
			t.Errorf("%s accepted", name)
		}
	}
	v, err := trust.New(trust.Config{Anchors: []*x509.Certificate{base.root}, Revocation: always(trust.Good), Clock: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Verify(t.Context(), signed, issuer); err != trust.ErrRefused {
		t.Error("missing intermediate accepted")
	}
	v, err = trust.New(trust.Config{Anchors: []*x509.Certificate{base.root}, Intermediates: []*x509.Certificate{base.middle}, Revocation: always(trust.Good), Clock: func() time.Time { return issued }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Verify(t.Context(), signed, issuer); err != trust.ErrRefused {
		t.Error("future document accepted")
	}
}

type always trust.Status

func (a always) Status(context.Context, *x509.Certificate, *x509.Certificate, time.Time) trust.Status {
	return trust.Status(a)
}

// B-BR-FIS-172.
func TestRevocation(t *testing.T) {
	p, k := newPKI(t), keys()
	good := p.verifier(t, goodLists(t, p))
	signed := sign(t, p, good, documents(t)["evento"])
	root, middle := list(t, p.root, k[0], nil), list(t, p.middle, k[1], nil)
	stale := func(next func(*x509.RevocationList)) func(*x509.RevocationList) {
		return func(l *x509.RevocationList) {
			if next != nil {
				next(l)
			}
			l.ThisUpdate, l.NextUpdate = issued.AddDate(0, 0, -5), issued.AddDate(0, 0, -4)
		}
	}
	extension := func(id ...int) func(*x509.RevocationList) {
		return func(l *x509.RevocationList) {
			l.ExtraExtensions = []pkix.Extension{{Id: id, Critical: id[3] != 28, Value: []byte{0x30, 0}}}
		}
	}
	impostor := issue(t, authority("Synthetic intermediate", 2), authority("Synthetic intermediate", 2), &k[3].PublicKey, k[3])
	for name, c := range map[string]struct {
		source trust.Revocation
		ok     bool
	}{
		"fresh":                  {lists(t, root, middle), true},
		"fresh beside stale":     {lists(t, root, list(t, p.middle, k[1], stale(nil)), middle), true},
		"unrelated serial":       {lists(t, root, list(t, p.middle, k[1], revoke(78))), true},
		"unknown":                {always(trust.Unknown), false},
		"revoked answer":         {always(trust.Revoked), false},
		"leaf list missing":      {lists(t, root), false},
		"authority list missing": {lists(t, middle), false},
		"leaf revoked":           {lists(t, root, list(t, p.middle, k[1], revoke(77))), false},
		"stale revocation":       {lists(t, root, middle, list(t, p.middle, k[1], stale(revoke(77)))), false},
		"authority revoked":      {lists(t, list(t, p.root, k[0], revoke(2)), middle), false},
		"stale":                  {lists(t, root, list(t, p.middle, k[1], stale(nil))), false},
		"too old for operator":   {lists(t, root, list(t, p.middle, k[1], func(l *x509.RevocationList) { l.ThisUpdate = issued.AddDate(0, 0, -3) })), false},
		"future":                 {lists(t, root, list(t, p.middle, k[1], func(l *x509.RevocationList) { l.ThisUpdate = now().Add(time.Second) })), false},
		"impostor list":          {lists(t, root, list(t, impostor, k[3], nil)), false},
		"partitioned list":       {lists(t, root, list(t, p.middle, k[1], extension(2, 5, 29, 28))), false},
		"delta list":             {lists(t, root, list(t, p.middle, k[1], extension(2, 5, 29, 27))), false},
	} {
		_, err := p.verifier(t, c.source).Verify(t.Context(), signed, issuer)
		if c.ok != (err == nil) || err != nil && err != trust.ErrRefused {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, c := range []struct {
		age time.Duration
		der [][]byte
	}{{0, [][]byte{root}}, {time.Hour, nil}, {time.Hour, [][]byte{[]byte("x")}}} {
		if l, err := trust.NewLists(c.age, c.der...); err == nil || l != nil {
			t.Error("invalid list source created")
		}
	}
	if (*trust.Lists)(nil).Status(t.Context(), p.leaf, p.middle, now()) != trust.Unknown {
		t.Error("nil source answered")
	}
}

// device stands for a hardware key.
type device struct {
	key    *rsa.PrivateKey
	calls  int
	result func([]byte, error) ([]byte, error)
}

func (d *device) Public() crypto.PublicKey { return &d.key.PublicKey }
func (d *device) Sign(r io.Reader, digest []byte, o crypto.SignerOpts) ([]byte, error) {
	d.calls++
	sig, err := d.key.Sign(r, digest, o)
	if d.result != nil {
		return d.result(sig, err)
	}
	return sig, err
}

// B-BR-FIS-174.
func TestSigner(t *testing.T) {
	p := newPKI(t)
	v := p.verifier(t, goodLists(t, p))
	docs := documents(t)
	unsigned := docs["evento"]
	d := &device{key: keys()[2]}
	var seen []byte
	s, err := trust.NewSigner(t.Context(), v, d, p.leaf.Raw, issuer, func(_ context.Context, doc []byte, leaf [32]byte) error {
		seen = bytes.Clone(doc)
		clear(doc)
		if leaf == [32]byte{} {
			t.Error("missing leaf identity")
		}
		return nil
	})
	if err != nil || d.calls != 0 {
		t.Fatal("signer not created", err)
	}
	signed, err := s.Sign(t.Context(), unsigned)
	if err != nil || d.calls != 1 || !bytes.Equal(seen, unsigned) || nfe.CheckSignedEvent(syntheticCancellation(t), signed) != nil {
		t.Fatal("approved document not signed exactly once", err)
	}
	for name, doc := range map[string][]byte{"signed": signed, "empty": nil, "production": bytes.Replace(unsigned, []byte("<tpAmb>2"), []byte("<tpAmb>1"), 1),
		"arbitrary": []byte("<x/>"), "spaced": append(bytes.Clone(unsigned), '\n')} {
		if out, err := s.Sign(t.Context(), doc); err != trust.ErrRefused || out != nil {
			t.Errorf("%s document signed", name)
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Sign(cancelled, unsigned); err != trust.ErrRefused || d.calls != 1 {
		t.Error("key used for a refused document")
	}

	const secret = "device-secret-detail"
	stopped, stop := context.WithCancel(t.Context())
	for name, c := range map[string]struct {
		ctx     context.Context
		approve trust.Approval
		result  func([]byte, error) ([]byte, error)
		calls   int
	}{
		"not approved":     {t.Context(), func(context.Context, []byte, [32]byte) error { return errors.New(secret) }, nil, 0},
		"stopped":          {stopped, func(context.Context, []byte, [32]byte) error { stop(); return nil }, nil, 0},
		"device failure":   {t.Context(), approve, func([]byte, error) ([]byte, error) { return nil, errors.New(secret) }, 1},
		"broken signature": {t.Context(), approve, func(b []byte, _ error) ([]byte, error) { b[0] ^= 1; return b, nil }, 1},
		"empty signature":  {t.Context(), approve, func([]byte, error) ([]byte, error) { return nil, nil }, 1},
	} {
		d := &device{key: keys()[2], result: c.result}
		s, err := trust.NewSigner(t.Context(), v, d, p.leaf.Raw, issuer, c.approve)
		if err != nil {
			t.Fatal(err)
		}
		out, err := s.Sign(c.ctx, unsigned)
		if err != trust.ErrRefused || out != nil || d.calls != c.calls || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v after %d uses", name, err, d.calls)
		}
	}
	var none *device
	for name, c := range map[string]struct {
		key     crypto.Signer
		issuer  string
		approve trust.Approval
		source  trust.Revocation
	}{
		"no key": {nil, issuer, approve, always(trust.Good)}, "nil key": {none, issuer, approve, always(trust.Good)}, "other key": {keys()[3], issuer, approve, always(trust.Good)},
		"no approval": {keys()[2], issuer, nil, always(trust.Good)}, "other company": {keys()[2], "ZZBUYER0000140", approve, always(trust.Good)}, "revoked": {keys()[2], issuer, approve, always(trust.Revoked)},
	} {
		if s, err := trust.NewSigner(t.Context(), p.verifier(t, c.source), c.key, p.leaf.Raw, c.issuer, c.approve); err != trust.ErrRefused || s != nil {
			t.Errorf("%s: signer created", name)
		}
	}
}

// The signer shares the identity checks of Verify. An unsigned document has
// no digest to break, so each refusal below comes from the binding alone.
func TestIdentityBinding(t *testing.T) {
	p := newPKI(t)
	d := &device{key: keys()[2]}
	s, err := trust.NewSigner(t.Context(), p.verifier(t, goodLists(t, p)), d, p.leaf.Raw, issuer, approve)
	if err != nil {
		t.Fatal(err)
	}
	docs := documents(t)
	key := syntheticSale("55").AccessKey()
	badDigit := key[:43] + string('0'+(key[43]-'0'+1)%10)
	for name, edits := range map[string]map[string][2]string{
		"evento": {"environment": {"<tpAmb>2", "<tpAmb>1"}, "state": {"<cOrgao>51", "<cOrgao>35"}, "author": {"<CNPJ>" + issuer, "<CNPJ>ZZBUYER0000140"},
			"sequence": {"<nSeqEvento>1", "<nSeqEvento>2"}, "padded sequence": {"<nSeqEvento>1", "<nSeqEvento>01"}, "kind": {"<tpEvento>110111", "<tpEvento>110110"},
			"check digit": {key, badDigit}, "identifier": {`Id="ID`, `Id="IE`}, "instant": {"-04:00</dhEvento>", "</dhEvento>"},
			"future": {"T11:01:00", "T13:01:00"}, "second identifier": {"<detEvento ", `<detEvento ID="x" `}, "foreign field": {"<cOrgao>", `<cOrgao xmlns="urn:x">`},
			"repeated field": {"<CNPJ>", "<CNPJ>" + issuer + "</CNPJ><CNPJ>"}, "sibling": {"</evento>", "<x/></evento>"}, "target name": {"infEvento", "infOutro"}},
		"inutNFe": {"environment": {"<tpAmb>2", "<tpAmb>1"}, "issuer": {"<CNPJ>" + issuer, "<CNPJ>ZZBUYER0000140"}, "range": {"<nNFFin>12", "<nNFFin>13"}, "year": {"<ano>26", "<ano>25"},
			"service": {"INUTILIZAR", "CONSULTAR"}, "model": {"<mod>65", "<mod>55"}, "state": {"<cUF>51", "<cUF>35"}},
		"NFe": {"environment": {"<tpAmb>2", "<tpAmb>1"}, "issuer": {"<emit><CNPJ>" + issuer, "<emit><CNPJ>ZZBUYER0000140"}, "number": {"<nNF>7", "<nNF>8"}, "series": {"<serie>1", "<serie>2"},
			"model": {"<mod>55", "<mod>65"}, "month": {"<dhEmi>2026-12", "<dhEmi>2026-11"}, "digit": {"<cDV>7", "<cDV>8"}, "check digit": {"NFe" + key, "NFe" + badDigit}, "emission": {"<tpEmis>1", "<tpEmis>9"}},
	} {
		for edit, change := range edits {
			changed := strings.ReplaceAll(string(docs[name]), change[0], change[1])
			if changed == string(docs[name]) {
				t.Fatalf("%s: ineffective edit %s", name, edit)
			}
			if out, err := s.Sign(t.Context(), []byte(changed)); err != trust.ErrRefused || out != nil || d.calls != 0 {
				t.Errorf("%s: %s signed", name, edit)
			}
		}
	}
}

// Revocation after creation stops the next signature before the key is used.
func TestSignerRechecksTrust(t *testing.T) {
	p := newPKI(t)
	state := &switching{status: trust.Good}
	d := &device{key: keys()[2]}
	s, err := trust.NewSigner(t.Context(), p.verifier(t, state), d, p.leaf.Raw, issuer, approve)
	if err != nil {
		t.Fatal(err)
	}
	state.status = trust.Revoked
	if _, err := s.Sign(t.Context(), documents(t)["evento"]); err != trust.ErrRefused || d.calls != 0 {
		t.Error("revoked credential used")
	}
}

type switching struct{ status trust.Status }

func (s *switching) Status(context.Context, *x509.Certificate, *x509.Certificate, time.Time) trust.Status {
	return s.status
}

func TestNoPrivateMaterialInOutput(t *testing.T) {
	p := newPKI(t)
	source := goodLists(t, p)
	v := p.verifier(t, source)
	s, err := trust.NewSigner(t.Context(), v, keys()[2], p.leaf.Raw, issuer, approve)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := s.Sign(t.Context(), documents(t)["evento"])
	if err != nil {
		t.Fatal(err)
	}
	d, err := v.Verify(t.Context(), signed, issuer)
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&log, nil))
	for _, value := range []any{*s, s, *v, v, d, *source, source, trust.Config{Anchors: []*x509.Certificate{p.root}}} {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		logger.Info("x", "value", value)
		fmt.Fprintf(&log, "%s %v %+v %#v %s %x", raw, value, value, value, value, value)
	}
	out := log.String()
	for _, private := range []string{issuer, d.AccessKey, d.Reference, "Synthetic", keys()[2].D.String(), fmt.Sprintf("%x", keys()[2].D), fmt.Sprintf("%x", p.leaf.Raw[:16])} {
		if strings.Contains(out, private) {
			t.Fatal("private material in output")
		}
	}
}

func TestVerifyConcurrently(t *testing.T) {
	p := newPKI(t)
	v := p.verifier(t, goodLists(t, p))
	signed := sign(t, p, v, documents(t)["evento"])
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			if _, err := v.Verify(t.Context(), signed, issuer); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
}
