package main

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfse"
)

// B-BR-FIS-NFS-006. The operator cannot provide an identity, credential,
// XML source, time, destination, private data or an external verifier.
func TestOfflineInputs(t *testing.T) {
	for _, args := range [][]string{
		{"-key", "private-detail"}, {"-sample", "private-detail"}, {"-xml=private-detail"},
		{"-year"}, {"-year", "2025"}, {"-year", "2031"}, {"-year", "02026"},
		{"-amount-centavos"}, {"-amount-centavos=private-detail"}, {"-amount-centavos", "0"},
		{"-amount-centavos", "-50"}, {"-amount-centavos", "01"}, {"-amount-centavos", "1.50"},
		{"-amount-centavos", "+100"}, {"-amount-centavos", "1000000000001"},
		{"-amount-centavos", "18446744073709551616"},
		{"-year", "2026", "-year=2027"}, {"-amount-centavos=1", "-amount-centavos=2"},
		{"-sample", "-sample"}, {"-sample=false"}, {"-sample", "--"}, {"-h", "private-detail"},
	} {
		var out, diag bytes.Buffer
		if run(t.Context(), args, &out, &diag) != 2 || out.Len() != 0 || diag.String() != usage+"\n" {
			t.Fatal("bad arguments accepted or exposed")
		}
	}
	for year := 2026; year <= 2030; year++ {
		o, ok := parse([]string{fmt.Sprintf("-year=%d", year), "-amount-centavos", "1000000000000"})
		if !ok || o.sample || !o.snapshot().Valid() {
			t.Fatal("valid local scenario refused")
		}
	}
}

func TestDefaultLocalReportOnly(t *testing.T) {
	var out, diag bytes.Buffer
	if run(t.Context(), nil, &out, &diag) != 0 || diag.Len() != 0 || out.String() != report+"\n" ||
		!strings.Contains(out.String(), "SEM VALOR FISCAL") || strings.Count(out.String(), "\n") != 1 ||
		strings.Contains(out.String(), "ZZTEST") || strings.Contains(out.String(), "<") {
		t.Fatal("invalid local report or private fields disclosed")
	}
}

func TestPublicPinAndExactXML(t *testing.T) {
	var previous []byte
	for _, tc := range []struct {
		args    []string
		year    int
		amount  int64
		display string
	}{
		{[]string{"-sample"}, 2026, 12345, "123.45"},
		{[]string{"-sample", "-year", "2027", "-amount-centavos=1"}, 2027, 1, "0.01"},
		{[]string{"-amount-centavos", "1000000000000", "-year=2030", "-sample"}, 2030, 1000000000000, "10000000000.00"},
	} {
		var out, diag bytes.Buffer
		if run(t.Context(), tc.args, &out, &diag) != 0 || diag.Len() != 0 {
			t.Fatal("local exercise failed")
		}
		encoded, xml, found := bytes.Cut(out.Bytes(), []byte("\n"))
		der, err := base64.StdEncoding.Strict().DecodeString(string(encoded))
		if !found || err != nil || !bytes.HasPrefix(xml, []byte("<DPS ")) ||
			!bytes.HasSuffix(xml, []byte("</DPS>")) || bytes.Contains(out.Bytes(), []byte("PRIVATE KEY")) {
			t.Fatal("sample framing")
		}
		cert, err := x509.ParseCertificate(der)
		s := options{year: tc.year, amount: tc.amount}.snapshot()
		usage := x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment
		if err != nil || cert.IsCA || !bytes.Equal(cert.Raw, der) || cert.KeyUsage != usage ||
			!cert.NotBefore.Equal(s.IssuedAt.Add(-time.Hour)) || !cert.NotAfter.Equal(s.IssuedAt.Add(time.Hour)) ||
			cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) != nil {
			t.Fatal("unexpected test leaf or lifetime")
		}
		pub, ok := cert.PublicKey.(*rsa.PublicKey)
		if !ok || pub.N.BitLen() != 2048 || bytes.Equal(previous, cert.RawSubjectPublicKeyInfo) {
			t.Fatal("unexpected or reused key")
		}
		previous = cert.RawSubjectPublicKeyInfo
		if nfse.VerifyDPS(xml, s, der, s.IssuedAt) != nil ||
			!bytes.Contains(xml, []byte("SEM VALOR FISCAL")) ||
			!bytes.Contains(xml, []byte("<vServ>"+tc.display+"</vServ>")) ||
			!bytes.Contains(xml, []byte(fmt.Sprintf("<dCompet>%d-11-01</dCompet>", tc.year))) ||
			bytes.Contains(xml, []byte("<IBSCBS>")) != (tc.year >= 2027) ||
			!bytes.Contains(xml, []byte("<cTribNac>140101</cTribNac>")) ||
			bytes.Contains(xml, []byte("<cNBS>120012000</cNBS>")) != (tc.year >= 2027) ||
			bytes.Contains(xml, []byte("<cIndOp>050101</cIndOp>")) != (tc.year >= 2027) {
			t.Fatal("unbound sample")
		}
	}
}

func TestApprovesOnlyFixedDeclarationAndLeaf(t *testing.T) {
	approve := pin([]byte("sample"), []byte("leaf"))
	if approve(t.Context(), []byte("sample"), []byte("leaf")) != nil ||
		approve(t.Context(), []byte("changed"), []byte("leaf")) == nil ||
		approve(t.Context(), []byte("sample"), []byte("changed")) == nil {
		t.Fatal("approval did not require exact bytes")
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	var out, diag bytes.Buffer
	if approve(ctx, []byte("sample"), []byte("leaf")) == nil || run(ctx, []string{"-sample"}, &out, &diag) != 1 ||
		out.Len() != 0 || diag.String() != failure+"\n" {
		t.Fatal("cancelled exercise exposed data")
	}
}

type failedSink struct{ err error }

func (f failedSink) Write(p []byte) (int, error) { return len(p) - 1, f.err }

func TestOutputFailure(t *testing.T) {
	for _, err := range []error{nil, errors.New("private-detail")} {
		var diag bytes.Buffer
		if run(t.Context(), nil, failedSink{err}, &diag) != 1 || diag.String() != failure+"\n" {
			t.Fatal("short or failed write was ignored or exposed")
		}
	}
}
