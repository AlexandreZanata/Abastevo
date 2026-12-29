package trust

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/strictxml"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
)

const (
	fiscalNS    = "http://www.portalfiscal.inf.br/nfe"
	signatureNS = "http://www.w3.org/2000/09/xmldsig#"
	c14n        = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	maxDocument = 512 << 10
	instant     = "2006-01-02T15:04:05-07:00"
)

// Document is verified evidence about exact bytes and one company. It proves
// neither authorization nor tax validity.
type Document struct {
	private
	Kind      string // Root element of the document.
	ID        string // Signed target.
	AccessKey string // Empty for a number disposal.
	Issuer    string
	Reference string // Base64 SHA-1 digest of the signed target.
	SHA256    [32]byte
	Leaf      [32]byte
}

// Verify checks signature, identity, chain and revocation of one restricted
// document of the authenticated issuer (B-BR-FIS-170 to 173).
func (v *Verifier) Verify(ctx context.Context, signed []byte, issuer string) (Document, error) {
	if err := v.open(ctx); err != nil {
		return Document{}, err
	}
	s, err := read(signed)
	if err != nil || s.signature == nil || s.issuer != issuer {
		return Document{}, ErrRefused
	}
	at := s.at
	if at.IsZero() {
		at = v.clock() // A disposal states no instant.
	}
	ref, info, err := s.proof()
	if err != nil {
		return Document{}, ErrRefused
	}
	value, leaf, ok := signatureParts(s.signature, info)
	if !ok {
		return Document{}, ErrRefused
	}
	key, err := v.certificate(ctx, leaf, issuer, at)
	if err != nil {
		return Document{}, err
	}
	sum := sha1.Sum([]byte(info))
	if rsa.VerifyPKCS1v15(key, crypto.SHA1, sum[:], value) != nil {
		return Document{}, ErrRefused
	}
	return Document{Kind: s.kind, ID: s.id, AccessKey: s.key, Issuer: issuer, Reference: ref, SHA256: fingerprint(signed), Leaf: fingerprint(leaf)}, nil
}

type subject struct {
	kind, id, key, issuer string
	at                    time.Time
	target, signature     *strictxml.Node
}

// read identifies the target from the document structure, never from the
// Reference of the signature.
func read(raw []byte) (subject, error) {
	root, err := strictxml.Parse(raw, maxDocument)
	if err != nil || root.Space != fiscalNS || !root.Compact() || root.Start != 0 || root.End != len(raw) || len(root.Children) == 0 {
		return subject{}, ErrRefused
	}
	s := subject{kind: root.Name, target: root.Children[0]}
	rest := root.Children[1:]
	if n := len(rest); n > 0 && rest[n-1].Is(signatureNS, "Signature") {
		s.signature, rest = rest[n-1], rest[:n-1]
	}
	identify := map[string]func(*subject) bool{"evento": (*subject).event, "inutNFe": (*subject).disposal, "NFe": (*subject).invoice}[s.kind]
	if identify == nil {
		return subject{}, ErrRefused
	}
	// The QR group of model 65 is outside the signature. It is tolerated in
	// its position and never reported as verified.
	if s.kind == "NFe" && len(rest) == 1 && rest[0].Is(fiscalNS, "infNFeSupl") {
		rest = nil
	}
	s.id, _ = s.target.Attr("Id")
	if len(rest) != 0 || !fiscalOnly(s.target) || identifiers(root) != 1 || !identify(&s) {
		return subject{}, ErrRefused
	}
	return s, nil
}

func fiscalOnly(n *strictxml.Node) bool {
	for _, c := range n.Children {
		if !fiscalOnly(c) {
			return false
		}
	}
	return n.Space == fiscalNS
}

// identifiers counts every spelling that another library may treat as an ID.
func identifiers(n *strictxml.Node) int {
	total := 0
	for _, a := range n.Attrs {
		if strings.EqualFold(a.Name, "id") {
			total++
		}
	}
	for _, c := range n.Children {
		total += identifiers(c)
	}
	return total
}

// text returns a unique leaf below n, or an empty string.
func text(n *strictxml.Node, path string) string {
	for name := range strings.SplitSeq(path, "/") {
		var next *strictxml.Node
		for _, c := range n.Children {
			if c.Name != name {
				continue
			}
			if next != nil {
				return ""
			}
			next = c
		}
		if next == nil {
			return ""
		}
		n = next
	}
	if len(n.Children) > 0 {
		return ""
	}
	return n.Text
}

func number(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || strconv.Itoa(n) != s {
		return -1
	}
	return n
}

func (s *subject) event() bool {
	t := s.target
	key, err := event.ParseKey(text(t, "chNFe"))
	sequence := number(text(t, "nSeqEvento"))
	at, timeErr := time.Parse(instant, text(t, "dhEvento"))
	s.key, s.issuer, s.at = key.Text, key.Issuer, at
	kind := text(t, "tpEvento")
	return err == nil && timeErr == nil && t.Name == "infEvento" && sequence > 0 && sequence < 100 && len(kind) == 6 &&
		s.id == event.EventID(event.Kind(kind), key.Text, sequence) && text(t, "tpAmb") == "2" && text(t, "cOrgao") == "51" && text(t, "CNPJ") == key.Issuer
}

func (s *subject) disposal() bool {
	t := s.target
	s.issuer = text(t, "CNPJ")
	year, err := strconv.Atoi(text(t, "ano"))
	series, first, last := number(text(t, "serie")), number(text(t, "nNFIni")), number(text(t, "nNFFin"))
	return err == nil && t.Name == "infInut" && series >= 0 && first > 0 && last >= first && len(s.id) == 43 && text(t, "tpAmb") == "2" && text(t, "cUF") == "51" &&
		text(t, "xServ") == "INUTILIZAR" && s.id == event.DisposalID(year, s.issuer, text(t, "mod"), series, first, last)
}

func (s *subject) invoice() bool {
	t := s.target
	id, found := strings.CutPrefix(s.id, "NFe")
	key, err := event.ParseKey(id)
	at, timeErr := time.Parse(instant, text(t, "ide/dhEmi"))
	s.key, s.issuer, s.at = key.Text, key.Issuer, at
	return found && err == nil && timeErr == nil && t.Name == "infNFe" && text(t, "ide/tpAmb") == "2" && text(t, "ide/cUF") == "51" &&
		text(t, "emit/CNPJ") == key.Issuer && text(t, "ide/mod") == key.Model && at.Format("0601") == key.YearMonth && text(t, "ide/tpEmis") == key.Emission &&
		fmt.Sprintf("%03d", number(text(t, "ide/serie"))) == key.Series && fmt.Sprintf("%09d", number(text(t, "ide/nNF"))) == key.Number &&
		text(t, "ide/cNF")+text(t, "ide/cDV") == key.Text[35:]
}

// proof computes the reference and the only accepted SignedInfo of the MOC
// profile. SHA-1 is confined to this legacy interoperability profile.
func (s subject) proof() (reference, signedInfo string, err error) {
	target, err := s.target.Canonical()
	if err != nil {
		return "", "", ErrRefused
	}
	sum := sha1.Sum(target)
	reference = base64.StdEncoding.EncodeToString(sum[:])
	return reference, infoOpen + signedInfoBody(s.id, reference), nil
}

// infoOpen is the canonical apex. In the document SignedInfo inherits the
// namespace from Signature and has a bare start tag.
const infoOpen = `<SignedInfo xmlns="` + signatureNS + `">`

func signedInfoBody(id, reference string) string {
	return `<CanonicalizationMethod Algorithm="` + c14n + `"></CanonicalizationMethod><SignatureMethod Algorithm="` + signatureNS + `rsa-sha1"></SignatureMethod>` +
		`<Reference URI="#` + id + `"><Transforms><Transform Algorithm="` + signatureNS + `enveloped-signature"></Transform><Transform Algorithm="` + c14n + `"></Transform></Transforms>` +
		`<DigestMethod Algorithm="` + signatureNS + `sha1"></DigestMethod><DigestValue>` + reference + `</DigestValue></Reference></SignedInfo>`
}

// signatureParts compares the full canonical SignedInfo with the expected
// one, so algorithms, transforms and target are never read from the input.
func signatureParts(n *strictxml.Node, info string) (value, leaf []byte, ok bool) {
	if len(n.Attrs) != 0 || len(n.Children) != 3 {
		return nil, nil, false
	}
	signedInfo, signatureValue, keyInfo := n.Children[0], n.Children[1], n.Children[2]
	got, err := signedInfo.Canonical()
	if err != nil || !bytes.Equal(got, []byte(info)) || !signatureValue.Is(signatureNS, "SignatureValue") || !keyInfo.Is(signatureNS, "KeyInfo") ||
		len(signatureValue.Attrs) != 0 || len(signatureValue.Children) != 0 {
		return nil, nil, false
	}
	for _, name := range []string{"X509Data", "X509Certificate"} {
		if len(keyInfo.Attrs) != 0 || len(keyInfo.Children) != 1 || !keyInfo.Children[0].Is(signatureNS, name) {
			return nil, nil, false
		}
		keyInfo = keyInfo.Children[0]
	}
	if len(keyInfo.Attrs) != 0 || len(keyInfo.Children) != 0 {
		return nil, nil, false
	}
	value, ok = decode(signatureValue.Text)
	if !ok {
		return nil, nil, false
	}
	leaf, ok = decode(keyInfo.Text)
	return value, leaf, ok
}

// decode requires the single canonical base64 spelling.
func decode(s string) ([]byte, bool) {
	raw, err := base64.StdEncoding.Strict().DecodeString(s)
	return raw, err == nil && len(raw) > 0 && base64.StdEncoding.EncodeToString(raw) == s
}
