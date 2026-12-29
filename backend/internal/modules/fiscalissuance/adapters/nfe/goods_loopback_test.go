package nfe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

// Model an approved, immutable synthetic archive. Never accept the digest
// of the preview in place of the signed infNFe reference digest.
type testArchive struct {
	policy
	sale          goods.Snapshot
	pin, original []byte
	frozen        [32]byte
}

func (a testArchive) Approve(_ context.Context, scope Scope, endpoint string, wsdlHash [32]byte) error {
	digest, err := checkSample(a.sale, a.pin, a.original, a.sale.IssuedAt)
	_, _, path := testContract(a.sale.Model, true)
	if err != nil || sha256.Sum256(a.original) != a.frozen || scope.AccessKey != a.sale.AccessKey() || scope.Digest != digest ||
		scope.Municipality != "5107925" || scope.Issuer != a.sale.IssuerCNPJ || scope.Model != a.sale.Model ||
		scope.CertificateDigest == [32]byte{} || endpoint != origin+path || wsdlHash != sha256.Sum256(wsdl(a.sale.Model, true)) {
		return ErrInvalid
	}
	return nil
}

// Use the same wire images in the mTLS inquiry and the offline layout
// checks. Only the order changes in the second response. The third
// carries a different, structurally valid reference digest.
func inquiryReplies(model, key, ref string) (valid, reordered, mismatched string) {
	mismatched = response(model, key)
	valid = strings.Replace(mismatched, dg, ref, 1)
	const number = "<nProt>" + protocol + "</nProt>"
	value := "<digVal>" + ref + "</digVal>"
	reordered = strings.Replace(valid, number+value, value+number, 1)
	return valid, reordered, mismatched
}

func TestGoodsSignatureReconciliation(t *testing.T) {
	for _, model := range []string{"55", "65"} {
		t.Run(model, func(t *testing.T) {
			s := syntheticGoods(model)
			der, doc := signedSample(t, model)
			ref, err := checkSample(s, der, doc, s.IssuedAt)
			if err != nil {
				t.Fatal("unverified original")
			}
			original := testArchive{sale: s, pin: der, original: bytes.Clone(doc), frozen: sha256.Sum256(doc)}
			var calls atomic.Int32
			key := s.AccessKey()
			valid, reordered, mismatched := inquiryReplies(model, key, ref)
			if valid == reordered || valid == mismatched {
				t.Fatal("missing inquiry control")
			}
			const application = "<verAplic>TEST</verAplic>"
			const environment = "<tpAmb>2</tpAmb>"
			replies := []string{valid, reordered, mismatched,
				strings.Replace(valid, environment+application, application+environment, 1),
				strings.Replace(valid, "</infProt>", "<cMsg>1</cMsg><xMsg>Teste</xMsg></infProt>", 1)}
			c := testClientFor(t, s.IssuerCNPJ, model, original, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || !bytes.Contains(body, []byte("<xServ>CONSULTAR</xServ><chNFe>"+key+"</chNFe>")) || bytes.Contains(body, []byte("Signature")) {
					t.Error("unexpected request")
				}
				i := int(calls.Add(1)) - 1
				if i >= len(replies) {
					t.Error("unexpected additional inquiry")
					return
				}
				_, _ = io.WriteString(w, replies[i])
			})
			got, err := c.Reconcile(t.Context(), key, ref)
			if err != nil || got.Number != protocol || got.ReceivedAt.IsZero() || string(got.XML) != valid || !bytes.Contains(got.XML, []byte("<digVal>"+ref+"</digVal>")) {
				t.Fatal("missing signed reference correlation")
			}
			for _, name := range []string{"reordered", "mismatched digest", "reordered outer", "outside success profile"} {
				got, err := c.Reconcile(t.Context(), key, ref)
				if err != ErrUncertain || got.Number != "" || !got.ReceivedAt.IsZero() || len(got.XML) != 0 {
					t.Errorf("accepted %s protocol or returned partial evidence", name)
				}
			}
			if _, err := c.Reconcile(t.Context(), key, dg); err != ErrInvalid {
				t.Fatal("unbound reference")
			}
			original.original[0] ^= 1
			if _, err := c.Reconcile(t.Context(), key, ref); err != ErrInvalid || int(calls.Load()) != len(replies) {
				t.Fatal("archive edit did not block inquiry")
			}
		})
	}
}

func TestGoodsSignatureSchema(t *testing.T) {
	schema := goodsSchema(t)
	for _, model := range []string{"55", "65"} {
		t.Run(model, func(t *testing.T) {
			der, doc := signedSample(t, model)
			checkGoodsSchema(t, schema, string(doc), 0)
			// An edit can still satisfy the structural schema. Require proof too.
			edited := strings.Replace(string(doc), "<vNF>123.45", "<vNF>123.46", 1)
			checkGoodsSchema(t, schema, edited, 0)
			s := syntheticGoods(model)
			if _, err := checkSample(s, der, []byte(edited), s.IssuedAt); err != ErrInvalid {
				t.Fatal("changed amount passed")
			}
			if model == "65" {
				// An optional group and URL or character-reference edits
				// can pass the XSD without changing the signed reference.
				supplementEdits(t, doc, func(name string, changed []byte) {
					t.Run(name, func(t *testing.T) {
						switch name {
						case "qr-omitted", "qr-host", "qr-lookup", "qr-encoded", "qr-key", "qr-environment":
							checkGoodsSchema(t, schema, string(changed), 0)
						case "qr-duplicate", "qr-order", "qr-version", "qr-extra":
							checkGoodsSchema(t, schema, string(changed), 3)
						default:
							t.Fatal("unclassified XSD supplement control")
						}
						if _, err := checkSample(s, der, changed, s.IssuedAt); err != ErrInvalid {
							t.Fatal("unbound supplemental information")
						}
					})
				})
			}
		})
	}
}
