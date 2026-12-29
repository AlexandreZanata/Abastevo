package nfe

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestBatch55ArchivedLookup(t *testing.T) {
	b, p, d := newSample55(t)
	ctx := t.Context()
	s, err := b.LookupIdentity(ctx)
	if err != nil || s.AccessKey != p.sale.AccessKey() || s.Digest != d || s.CertificateDigest != [32]byte{} {
		t.Fatal("unexpected identity")
	}
	template := response("55", s.AccessKey)
	raw := []byte(template[:strings.Index(template, "<protNFe")] + sampleProtocol55(d) + template[strings.Index(template, "</retConsSitNFe>"):])
	c := testClientFor(t, p.sale.IssuerCNPJ, "55", p, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !bytes.Contains(body, []byte("CONSULTAR")) || bytes.Contains(body, []byte("Signature")) {
			t.Error("unexpected operation")
		}
		_, _ = w.Write(raw)
	})
	soap, pin, err := c.Lookup55(ctx, s.AccessKey, s.Digest)
	if err != nil || !bytes.Equal(raw, soap) || pin != c.scope.CertificateDigest || pin == [32]byte{} {
		t.Fatal("missing correlated evidence")
	}
	if _, err := b.MatchLookup(ctx, soap, [32]byte{}); err != ErrInvalid {
		t.Fatal("missing transport pin admitted")
	}
	if _, err := b.MatchLookup(ctx, soap55(sampleResponse55(d)), pin); err != ErrUncertain {
		t.Fatal("different operation admitted")
	}
	archive, err := b.MatchLookup(ctx, soap, pin)
	if err != nil || !bytes.Contains(archive.Processed, p.original) {
		t.Fatal("matching query not recovered")
	}
	p.denyOriginal = true
	if _, err := b.LookupIdentity(ctx); err != ErrInvalid {
		t.Fatal("revoked original")
	}
	invalid, cancel := context.WithCancel(ctx)
	cancel()
	if data, h, err := c.Lookup55(invalid, s.AccessKey, s.Digest); err == nil || data != nil || h != [32]byte{} {
		t.Fatal("released data after cancellation")
	}
}

type cancelledValidation struct {
	policy
	cancel context.CancelFunc
}

func (p cancelledValidation) Validate(context.Context, Scope, []byte) error {
	p.cancel()
	return nil
}

func TestBatch55FinalValidationCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := testClientFor(t, issuer, "55", cancelledValidation{cancel: cancel}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, response("55", key55))
	})
	if data, h, err := c.Lookup55(ctx, key55, dg); err != ErrUncertain || data != nil || h != [32]byte{} {
		t.Fatal("released query after validation cancelled")
	}
}

func TestBatch55PrivateFormatting(t *testing.T) {
	for _, item := range []interface{ String() string }{Scope{Issuer: issuer, AccessKey: key55}, Protocol{Number: protocol, XML: []byte(key55)}} {
		for _, format := range []string{"%d", "%x", "%+v", "%#v", "%q"} {
			if fmt.Sprintf(format, item) != item.String() {
				t.Fatal("diagnostic format exposed private fields")
			}
		}
	}
}
