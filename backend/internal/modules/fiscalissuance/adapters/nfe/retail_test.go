package nfe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"net/http"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

// Same synthetic policy, plus the approval that only model 65 needs.
type samplePolicy65 struct {
	*samplePolicy55
	denySupplement bool
}

func (p *samplePolicy65) VerifyEvidence(_ context.Context, s Scope, lot uint64, lookup bool, soap, processed []byte) error {
	if p.denyReply || s.Model != "65" || s.AccessKey != p.sale.AccessKey() || lot != 42 || lookup != (s.CertificateDigest != [32]byte{}) || !bytes.Contains(processed, p.original) {
		return ErrInvalid
	}
	return nil
}

func (p *samplePolicy65) VerifySupplement(_ context.Context, sale goods.Snapshot, signed []byte) error {
	if p.denySupplement || !bytes.Contains(signed, []byte("<qrCode>https://example.invalid/qr?p="+sale.AccessKey()+"|3|2</qrCode>")) {
		return ErrInvalid
	}
	clear(signed)
	return nil
}

func newSample65(t *testing.T) (*Batch55, *samplePolicy65, string) {
	t.Helper()
	sale := syntheticGoods("65")
	der, doc := signedSample(t, "65")
	digest, err := checkSample(sale, der, doc, sale.IssuedAt)
	if err != nil {
		t.Fatal("test document")
	}
	p := &samplePolicy65{samplePolicy55: &samplePolicy55{testArchive: testArchive{sale: sale, pin: der, original: bytes.Clone(doc), frozen: sha256.Sum256(doc)}}}
	b, err := NewBatch65(t.Context(), sale, 42, doc, p.frozen, sha256.Sum256(p.pin), p)
	if err != nil {
		t.Fatal("batch admission", err)
	}
	return b, p, digest
}

// B-BR-FIS-212. The verifier rejects every edit, also of the unsigned group,
// and never treats one model as the other.
func TestCompact65Supplement(t *testing.T) {
	_, p, d := newSample65(t)
	if got, err := VerifyCompact65(p.sale, p.original, p.pin); err != nil || got != d {
		t.Fatal("wrong signed reference", err)
	}
	if got, err := VerifyCompact55(p.sale, p.original, p.pin); err != ErrInvalid || got != "" {
		t.Fatal("65 verified as 55")
	}
	leaf, invoice := signedSample(t, "55")
	if got, err := VerifyCompact65(syntheticGoods("55"), invoice, leaf); err != ErrInvalid || got != "" {
		t.Fatal("55 verified as 65")
	}
	edits(t, "65", p.original, func(name string, changed []byte) {
		if got, err := VerifyCompact65(p.sale, changed, p.pin); err != ErrInvalid || got != "" {
			t.Errorf("%s: changed document verified", name)
		}
		if b, err := NewBatch65(t.Context(), p.sale, 42, changed, sha256.Sum256(changed), sha256.Sum256(p.pin), p); err != ErrInvalid || b != nil {
			t.Errorf("%s: changed document admitted", name)
		}
	})
}

func TestBatch65Policy(t *testing.T) {
	b, p, d := newSample65(t)
	frozen, pin := p.frozen, sha256.Sum256(p.pin)
	if x, err := NewBatch55(t.Context(), p.sale, 42, p.original, frozen, pin, p); err != ErrInvalid || x != nil {
		t.Fatal("65 admitted as 55")
	}
	// Without the supplement approval the common policy is not enough.
	if x, err := NewBatch65(t.Context(), p.sale, 42, p.original, frozen, pin, p.samplePolicy55); err != ErrInvalid || x != nil {
		t.Fatal("supplement admitted without its policy")
	}
	p.denySupplement = true
	if _, err := b.Prepare(t.Context()); err != ErrInvalid {
		t.Fatal("withdrawn supplement approval ignored")
	}
	p.denySupplement = false
	batch, err := b.Prepare(t.Context())
	if err != nil || !bytes.Contains(batch, p.original) || !bytes.Contains(batch, []byte("<indSinc>1</indSinc>")) {
		t.Fatal("wrong batch", err)
	}
	key55, key := syntheticGoods("55").AccessKey(), p.sale.AccessKey()
	reply := func(code string) []byte {
		return soap55(strings.ReplaceAll(refusal55(d, code, ""), key55, key))
	}
	// B-BR-FIS-213. MOC rule B09-20 names model 55 only.
	if _, err := b.Refused(t.Context(), reply("228")); err != ErrUncertain {
		t.Fatal("55-only refusal closed a 65", err)
	}
	for _, code := range []string{"207", "209", "213", "297", "298", "502", "503", "564", "703", "778"} {
		// The sample refusal policy compares the sale of the fixture itself.
		if got, err := b.Refused(t.Context(), reply(code)); err != nil || got.Code != code {
			t.Error("reviewed refusal lost", code, err)
		}
	}
	raw := soap55(strings.ReplaceAll(sampleResponse55(d), key55, key))
	archive, err := b.Match(t.Context(), raw)
	if err != nil || !bytes.Contains(archive.Processed, p.original) || !bytes.Contains(archive.Processed, []byte("</infNFeSupl><Signature ")) {
		t.Fatal("65 evidence", err)
	}
	if _, err := b.Match(t.Context(), soap55(sampleResponse55(d))); err != ErrUncertain {
		t.Fatal("reply for a 55 key matched a 65")
	}
}

// The undecided inquiry is a read operation of one model and never crosses.
func TestInquireByModel(t *testing.T) {
	for model, key := range map[string]string{"55": key55, "65": key65} {
		calls := 0
		c := testClient(t, model, policy{}, func(w http.ResponseWriter, _ *http.Request) {
			calls++
			w.Header().Set("Content-Type", "application/soap+xml")
			_, _ = w.Write([]byte(response(model, key)))
		})
		right, wrong := c.Inquire55, c.Inquire65
		if model == "65" {
			right, wrong = wrong, right
		}
		if raw, pin, err := wrong(t.Context(), key, dg); err != ErrInvalid || raw != nil || pin != [32]byte{} || calls != 0 {
			t.Fatal("inquiry crossed models", model, err)
		}
		if raw, pin, err := right(t.Context(), key, dg); err != nil || len(raw) == 0 || pin == [32]byte{} || calls != 1 {
			t.Fatal("inquiry", model, err)
		}
	}
}
