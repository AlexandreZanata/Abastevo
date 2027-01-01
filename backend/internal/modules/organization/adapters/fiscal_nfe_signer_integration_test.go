//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
)

// B-BR-FIS-041. The two operators in a drill share one ephemeral, in-memory
// identity. No key import or persistence. A new test process has a new pin.
var nfeTestIdentity = sync.OnceValues(func() (*rsa.PrivateKey, string) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, ""
	}
	// Same otherName (2.16.76.1.3.3) and synthetic issuer as VerifyGoods.java.
	san := pkix.Extension{Id: asn1.ObjectIdentifier{2, 5, 29, 17},
		Value: append([]byte{0x30, 27, 0xa0, 25, 6, 5, 0x60, 0x4c, 1, 3, 3, 0xa0, 16, 4, 14}, previewProvider...)}
	cert := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Abastevo Fiscal synthetic goods"},
		NotBefore:             time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		ExtraExtensions:       []pkix.Extension{san},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, ""
	}
	return key, string(der)
})

func nfeTestLeafDER() []byte {
	_, der := nfeTestIdentity()
	return []byte(der)
}

// renewedLeaf is a second usable certificate of the same key, as after a
// renewal that nobody reviewed.
func renewedLeaf(key *rsa.PrivateKey, der []byte) []byte {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil
	}
	cert.SerialNumber = big.NewInt(3)
	renewed, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil
	}
	return renewed
}

// Rebuild only goodsAt's two synthetic date/code combinations. An arbitrary
// document, even with the right access key, cannot become a signing target.
func nfeTestPreview(key string) []byte {
	if len(key) != 44 || key[20:22] != "55" && key[20:22] != "65" || key[6:20] != previewProvider && key[6:20] != previewBranch {
		return nil
	}
	series, err := strconv.Atoi(key[22:25])
	if err != nil {
		return nil
	}
	number, err := strconv.Atoi(key[25:34])
	if err != nil {
		return nil
	}
	zone := time.FixedZone("MT", -4*3600)
	s := goods.Snapshot{
		Scenario: goods.Scenario, Model: key[20:22], Series: series, Number: number, NumericCode: key[35:43],
		IssuerName: "Synthetic preview company", IssuerCNPJ: key[6:20], IssuerIE: "000000001",
		IssuerAddress: goods.Address{PostalCode: "78890000", Street: "Rua sintética", Number: "1", District: "Centro"},
		BuyerCNPJ:     previewBuyer,
		BuyerAddress:  goods.Address{PostalCode: "78890000", Street: "Rua do comprador", Number: "2", District: "Centro"},
		SKU:           "MESA-01", Unit: "M", QuantityMilli: 1250, AmountCentavos: 2561,
		Profile: product.Profile{Description: "Mesa & suporte", NCM: "94033000", Origin: "0", GTIN: "SEM GTIN"},
	}
	if s.Model == "65" { // The consumer is the document alone.
		s.BuyerAddress = goods.Address{}
	}
	switch s.NumericCode {
	case "48261537":
		s.IssuedAt = time.Date(2026, 12, 22, 11, 0, 0, 0, zone)
	case "90724521":
		s.IssuedAt = time.Date(2026, 11, 21, 10, 0, 0, 0, zone)
	default:
		return nil
	}
	if key != s.AccessKey() {
		return nil
	}
	preview, err := nfeTestPrepare(s)
	if err != nil {
		return nil
	}
	return preview
}

func nfeTestPrepare(s goods.Snapshot) ([]byte, error) {
	if s.Model == "65" {
		return nfe.PrepareGoodsWithQR(s)
	}
	return nfe.PrepareGoods(s)
}

func nfeTestSign(ctx context.Context, s goods.Snapshot, unsigned []byte) ([]byte, error) {
	preview, err := nfeTestPrepare(s)
	if err != nil || ctx.Err() != nil || !bytes.Equal(unsigned, preview) {
		return nil, nfe.ErrInvalid
	}
	signed, _ := nfeTestProof(unsigned, s.AccessKey())
	if len(signed) == 0 || ctx.Err() != nil {
		return nil, nfe.ErrInvalid
	}
	return signed, nil
}

// The closed serializer fixes the C14N 1.0 attribute order and namespace
// at each apex. Only this isolated XMLDSig compatibility test uses SHA-1.
func nfeTestProof(unsigned []byte, key string) ([]byte, string) {
	if len(unsigned) == 0 || len(unsigned) > 16<<10 || !bytes.Equal(nfeTestPreview(key), unsigned) {
		return nil, ""
	}
	id := "NFe" + key
	body, ok := strings.CutSuffix(string(unsigned), "</NFe>")
	rest, match := strings.CutPrefix(body, `<NFe xmlns="`+nfeTestNS+`"><infNFe versao="4.00" Id="`+id+`">`)
	rest, _, closed := strings.Cut(rest, "</infNFe>") // The supplement of 65 is not signed.
	if !ok || !match || !closed {
		return nil, ""
	}
	target := `<infNFe xmlns="` + nfeTestNS + `" Id="` + id + `" versao="4.00">` + strings.NewReplacer("&#34;", "\"", "&#39;", "'").Replace(rest) + "</infNFe>"
	private, der := nfeTestIdentity()
	return nfeTestEnvelope(private, []byte(der), body, "</NFe>", id, target)
}

// nfeTestEnvelope signs one canonical target and places the signature last.
func nfeTestEnvelope(private *rsa.PrivateKey, der []byte, body, closing, id, target string) ([]byte, string) {
	const ds = "http://www.w3.org/2000/09/xmldsig#"
	const canon = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	digest := sha1.Sum([]byte(target))
	ref := base64.StdEncoding.EncodeToString(digest[:])
	info := `<CanonicalizationMethod Algorithm="` + canon + `"></CanonicalizationMethod><SignatureMethod Algorithm="` + ds + `rsa-sha1"></SignatureMethod>` +
		`<Reference URI="#` + id + `"><Transforms><Transform Algorithm="` + ds + `enveloped-signature"></Transform><Transform Algorithm="` + canon + `"></Transform></Transforms>` +
		`<DigestMethod Algorithm="` + ds + `sha1"></DigestMethod><DigestValue>` + ref + "</DigestValue></Reference></SignedInfo>"
	sum := sha1.Sum([]byte(`<SignedInfo xmlns="` + ds + `">` + info))
	if private == nil {
		return nil, ""
	}
	sig, err := rsa.SignPKCS1v15(rand.Reader, private, crypto.SHA1, sum[:])
	if err != nil {
		return nil, ""
	}
	before := body + `<Signature xmlns="` + ds + `"><SignedInfo>` + info + "<SignatureValue>"
	after := "</SignatureValue><KeyInfo><X509Data><X509Certificate>" + base64.StdEncoding.EncodeToString(der) + "</X509Certificate></X509Data></KeyInfo></Signature>" + closing
	return []byte(before + base64.StdEncoding.EncodeToString(sig) + after), ref
}
