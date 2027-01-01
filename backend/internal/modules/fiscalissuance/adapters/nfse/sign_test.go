package nfse

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/review"
)

func exampleDPS() dps.Snapshot {
	return dps.Snapshot{
		Facts:    review.Facts{Competence: "2026-11-01", Regime: "SIMPLES_ME_EPP", ProviderCity: "5107925", ServiceCity: "5107925", ServiceCode: "140101"},
		IssuedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.FixedZone("MT", -4*3600)),
		Series:   12, Number: 51, GrossCentavos: 12345, ProviderCNPJ: "ZZTEST00000101", IssueCity: "5107925",
		Description: `Teste "A&B" <simulação> 'ß'`, Profile: "DOMESTIC_B2B_SIMPLIFIED",
		Buyer:              dps.Buyer{CNPJ: "ZZTEST00000292", Name: "Synthetic & Buyer", City: "5107925", PostalCode: "78890000", Street: "Synthetic Street", Number: "1", District: "Test"},
		SimplesBasisPoints: new(607),
	}
}

func localKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal("ephemeral signing key")
	}
	return k
}

func permitExample(context.Context, []byte, []byte) error { return nil }

func TestDPSBuildAndPin(t *testing.T) {
	s := exampleDPS()
	k := localKey(t)
	der := signingDER(t, k, s.ProviderCNPJ, s.IssuedAt)
	at := func() time.Time { return s.IssuedAt }
	var checks int
	policy := func(_ context.Context, doc, leaf []byte) error {
		checks++
		if !bytes.Equal(leaf, der) || bytes.Contains(doc, []byte("Signature")) || !bytes.HasSuffix(doc, []byte("</infDPS></DPS>")) {
			t.Fatal("approval input")
		}
		doc[0] = 0
		leaf[0] = 0
		return nil
	}
	signed, err := SignDPS(t.Context(), s, k, der, at, policy)
	if err != nil || checks != 1 {
		t.Fatal("local signing failed", err)
	}
	raw := signed.Bytes()
	if d, ok := inspect(raw, ""); !ok || d.id != s.ID() || VerifyDPS(raw, s, der, at()) != nil {
		t.Fatal("unbound declaration")
	}
	for _, expected := range []string{
		`<infDPS Id="DPS51079252ZZTEST0000010100012000000000000051">`, `<tpAmb>2</tpAmb>`, `<dCompet>2026-11-01</dCompet>`, `<dhEmi>2026-12-01T10:00:00-04:00</dhEmi>`,
		`<xDescServ>Teste "A&amp;B" &lt;simulação&gt; 'ß'</xDescServ>`,
		`<regTrib><opSimpNac>3</opSimpNac><regApTribSN>1</regApTribSN><regEspTrib>0</regEspTrib></regTrib>`,
		`<xNome>Synthetic &amp; Buyer</xNome>`, `<vServ>123.45</vServ>`, `<pTotTribSN>6.07</pTotTribSN>`,
		`<Reference URI="#` + s.ID() + `">`, `<X509Certificate>` + base64.StdEncoding.EncodeToString(der) + `</X509Certificate>`,
	} {
		if bytes.Count(raw, []byte(expected)) != 1 {
			t.Fatal("missing or duplicate field in signed DPS")
		}
	}
	for _, excluded := range []string{"<IBSCBS>", "<IM>", "<pAliq>", "<indTotTrib>", "<vReceb>", "<cNBS>", "<cTribMun>", "<dest>"} {
		if bytes.Contains(raw, []byte(excluded)) {
			t.Fatal("inferred field", excluded)
		}
	}
	raw[0] = '!'
	if signed.Bytes()[0] != '<' || bytes.Equal(raw, signed.Bytes()) {
		t.Fatal("mutable artifact")
	}
	j, err := json.Marshal(signed)
	if err != nil || string(j) != `"[private signed DPS]"` || strings.Contains(fmt.Sprintf("%#v %v", signed, signed), s.ProviderCNPJ) {
		t.Fatal("logged a declaration")
	}
}

func TestDPSVerifyExactDocument(t *testing.T) {
	s := exampleDPS()
	k := localKey(t)
	der := signingDER(t, k, s.ProviderCNPJ, s.IssuedAt)
	now := func() time.Time { return s.IssuedAt }
	signed, err := SignDPS(t.Context(), s, k, der, now, permitExample)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(signed.Bytes())
	for i, v := range [][2]string{
		{"123.45", "123.46"}, {"<tpAmb>2", "<tpAmb>1"}, {"<SignatureValue>", "<SignatureValue>A"},
		{"<DigestValue>", "<DigestValue>/"}, {"#" + s.ID(), "#other"}, {"#" + s.ID(), "https://example.invalid"},
		{"rsa-sha256", "rsa-sha1"}, {"<Signature ", "<infDPS/><Signature "}, {"</DPS>", "</DPS><DPS/>"},
		{"<SignedInfo>", "<SignedInfo><SignedInfo/>"}, {"<Reference ", "<Reference URI=\"#x\"/><Reference "},
		{"<KeyInfo>", "<KeyInfo><KeyName>other</KeyName>"}, {"<infDPS ", "<!--test--><infDPS "},
		{"<DPS ", "<!DOCTYPE DPS><DPS "}, {"<nDPS>51", "<nDPS>52"}, {"<CNPJ>", "<CNPJ>1"},
	} {
		invalid := strings.Replace(raw, v[0], v[1], 1)
		if raw == invalid || !errors.Is(VerifyDPS([]byte(invalid), s, der, now()), ErrInvalid) {
			t.Errorf("modification %d", i)
		}
	}
	body := signed.Bytes()
	offset := bytes.Index(body, []byte("<SignatureValue>")) + len("<SignatureValue>")
	body[offset] = 'A' + (body[offset]+1)%2
	if body[offset] == raw[offset] {
		body[offset] = 'C'
	}
	if VerifyDPS(body, s, der, now()) == nil {
		t.Fatal("altered proof accepted")
	}
	other := signingDER(t, k, s.ProviderCNPJ, now().Add(time.Second))
	if VerifyDPS(signed.Bytes(), s, other, now()) == nil {
		t.Fatal("certificate substitution")
	}
	s.GrossCentavos++
	if VerifyDPS(signed.Bytes(), s, der, now()) == nil {
		t.Fatal("another snapshot")
	}
}

type countedKey struct {
	*rsa.PrivateKey
	calls   atomic.Int32
	failure bool
	after   func()
}

func (k *countedKey) Sign(r io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	k.calls.Add(1)
	if k.failure {
		return nil, errors.New("private signer detail")
	}
	sig, err := k.PrivateKey.Sign(r, digest, opts)
	if k.after != nil {
		k.after()
	}
	return sig, err
}

func TestDPSSigningAdmission(t *testing.T) {
	s := exampleDPS()
	k := &countedKey{PrivateKey: localKey(t)}
	der := signingDER(t, k.PrivateKey, s.ProviderCNPJ, s.IssuedAt)
	at := func() time.Time { return s.IssuedAt }
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	var inactive *countedKey
	refuse := func(ctx context.Context, snap dps.Snapshot, key crypto.Signer, leaf []byte, clock func() time.Time, policy DPSApproval) {
		t.Helper()
		artifact, err := SignDPS(ctx, snap, key, leaf, clock, policy)
		if err == nil || len(artifact.Bytes()) > 0 || strings.Contains(err.Error(), "private") {
			t.Fatal("unsafe failure")
		}
	}
	refuse(cancelled, s, k, der, at, permitExample)
	refuse(t.Context(), s, inactive, der, at, permitExample)
	refuse(t.Context(), s, k, der, nil, permitExample)
	refuse(t.Context(), s, k, der, at, nil)
	refuse(t.Context(), s, k, der, at, func(context.Context, []byte, []byte) error { return errors.New("private mandate") })
	refuse(t.Context(), s, k, signingDER(t, localKey(t), s.ProviderCNPJ, at()), at, permitExample)
	refuse(t.Context(), s, k, der, func() time.Time { return at().Add(2 * time.Hour) }, permitExample)
	refuse(t.Context(), dps.Snapshot{}, k, der, at, permitExample)
	if k.calls.Load() != 0 {
		t.Fatal("unauthorized key use")
	}
	k.failure = true
	refuse(t.Context(), s, k, der, at, permitExample)
	k.failure = false
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	k.after = stop
	refuse(ctx, s, k, der, at, permitExample)
	if k.calls.Load() != 2 {
		t.Fatal("unexpected signing retries")
	}
}

func TestDPSConcurrentSignatures(t *testing.T) {
	s := exampleDPS()
	k := localKey(t)
	der := signingDER(t, k, s.ProviderCNPJ, s.IssuedAt)
	var group sync.WaitGroup
	for i := range 8 {
		group.Go(func() {
			in := s
			in.Number += int64(i)
			out, err := SignDPS(t.Context(), in, k, der, func() time.Time { return in.IssuedAt }, permitExample)
			if err != nil || VerifyDPS(out.Bytes(), in, der, in.IssuedAt) != nil {
				t.Error("independent signature failed")
			}
		})
	}
	group.Wait()
}

// Deliberately returns a correctly sized but unusable result.
type brokenProof struct{ *countedKey }

func (k brokenProof) Sign(_ io.Reader, _ []byte, _ crypto.SignerOpts) ([]byte, error) {
	k.calls.Add(1)
	return make([]byte, k.Size()), nil
}

func TestDPSApprovalBoundary(t *testing.T) {
	s := exampleDPS()
	k := &countedKey{PrivateKey: localKey(t)}
	at := s.IssuedAt
	der := signingDER(t, k.PrivateKey, s.ProviderCNPJ, at)
	now := func() time.Time { return at }
	clock := func() time.Time { return now() }
	expire := func() { now = func() time.Time { return at.Add(2 * time.Hour) } }
	check := func(key crypto.Signer, approve DPSApproval, attempts int32) {
		t.Helper()
		got, err := SignDPS(t.Context(), s, key, der, clock, approve)
		if !errors.Is(err, ErrInvalid) || len(got.Bytes()) != 0 || k.calls.Load() != attempts {
			t.Fatal("unsafe release or wrong attempt count")
		}
		now = func() time.Time { return at }
	}
	check(k, func(context.Context, []byte, []byte) error { expire(); return nil }, 0)
	k.after = expire
	check(k, permitExample, 1)
	k.after = nil
	check(brokenProof{k}, permitExample, 2)

	original := s
	original.SimplesBasisPoints = new(*s.SimplesBasisPoints)
	expected := bytes.Clone(der)
	got, err := SignDPS(t.Context(), s, k, der, clock, func(context.Context, []byte, []byte) error {
		*s.SimplesBasisPoints = 1200
		der[0] = 0
		return nil
	})
	raw := got.Bytes()
	if err != nil || VerifyDPS(raw, original, expected, at) != nil {
		t.Fatal("approval input changed")
	}
	for _, tc := range []struct {
		data []byte
		snap dps.Snapshot
		cert []byte
	}{
		{nil, original, expected}, {make([]byte, maxXML+1), original, expected}, {raw, dps.Snapshot{}, expected}, {raw, original, der}, {raw, s, expected},
	} {
		if !errors.Is(VerifyDPS(tc.data, tc.snap, tc.cert, at), ErrInvalid) {
			t.Fatal("accepted invalid input")
		}
	}
	if strings.Contains(got.LogValue().String(), s.ProviderCNPJ) {
		t.Fatal("log leak")
	}
}
