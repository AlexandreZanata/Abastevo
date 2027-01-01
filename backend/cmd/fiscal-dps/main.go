// Command fiscal-dps rehearses one synthetic NFS-e declaration in memory.
// No taxpayer input, credentials, wall clock, files or network are used.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfse"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/review"
)

const (
	usage   = "Usage: fiscal-dps [-year 2026..2030] [-amount-centavos 1..1000000000000] [-sample]"
	report  = "Ensaio local de assinatura sintética verificado. SEM VALOR FISCAL. Emissão bloqueada."
	failure = "Falha no ensaio local. SEM VALOR FISCAL."
	issuer  = "ZZTEST00000101"
)

func main() { os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr)) }

func run(ctx context.Context, args []string, out, diag io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "-help") {
		fmt.Fprintln(out, usage)
		return 0
	}
	o, ok := parse(args)
	if !ok {
		fmt.Fprintln(diag, usage)
		return 2
	}
	if !rehearse(ctx, o, out) {
		fmt.Fprintln(diag, failure)
		return 1
	}
	return 0
}

type options struct {
	sample bool
	year   int
	amount int64
}

// Reject repeats, positionals and noncanonical numbers without ever
// echoing an argument or a library error to the terminal.
func parse(args []string) (options, bool) {
	o := options{year: 2026, amount: 12345}
	var yearSet, amountSet bool
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if arg == "-sample" && !o.sample {
			o.sample = true
			continue
		}
		name, value, inline := strings.Cut(arg, "=")
		if !inline && len(args) > 0 {
			value, args = args[0], args[1:]
		}
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || strconv.FormatInt(n, 10) != value {
			return options{}, false
		}
		switch {
		case name == "-year" && !yearSet && n >= 2026 && n <= 2030:
			o.year, yearSet = int(n), true
		case name == "-amount-centavos" && !amountSet && n > 0 && n <= ledger.MaxValueCentavos:
			o.amount, amountSet = n, true
		default:
			return options{}, false
		}
	}
	return o, true
}

// Rates, identifiers, dates and classifications are arbitrary test fixtures.
// The scenarios never establish the tax treatment for any year.
func (o options) snapshot() dps.Snapshot {
	s := dps.Snapshot{
		Profile: dps.DomesticB2BSimplified,
		Facts: review.Facts{
			Competence: fmt.Sprintf("%04d-11-01", o.year), Regime: "SIMPLES_ME_EPP",
			ProviderCity: "5107925", ServiceCity: "5107925", ServiceCode: "140101",
		},
		IssuedAt: time.Date(o.year, 12, 1, 10, 0, 0, 0, time.FixedZone("MT", -4*3600)),
		Series:   12, Number: 51, GrossCentavos: o.amount, ProviderCNPJ: issuer, IssueCity: "5107925",
		Description: "SEM VALOR FISCAL - Manutenção de computador sem peças, no prestador",
		Buyer: dps.Buyer{
			CNPJ: "ZZTEST00000292", Name: "Synthetic & Buyer", City: "5107925", PostalCode: "78890000",
			Street: "Synthetic Street", Number: "1", District: "Test",
		},
		SimplesBasisPoints: new(607),
	}
	if o.year >= 2027 {
		s.NBS = "120012000"
		s.RTC = &dps.RTC{Operation: "050101", CST: "000", Classification: "000001"}
	}
	return s
}

func rehearse(ctx context.Context, o options, out io.Writer) bool {
	if ctx.Err() != nil {
		return false
	}
	s := o.snapshot()
	unsigned, err := nfse.PrepareDPS(s)
	if err != nil {
		return false
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return false
	}
	der, err := testLeaf(key, s.IssuedAt)
	if err != nil {
		return false
	}
	clock := func() time.Time { return s.IssuedAt }
	signed, err := nfse.SignDPS(ctx, s, key, der, clock, pin(unsigned, der))
	if err != nil {
		return false
	}
	raw := signed.Bytes()
	if nfse.VerifyDPS(raw, s, der, clock()) != nil || ctx.Err() != nil {
		return false
	}
	result := []byte(report + "\n")
	if o.sample {
		// This two-part frame carries the public pin and exact XML. No
		// trailing newline may be appended to the signed document.
		result = base64.StdEncoding.AppendEncode(nil, der)
		result = append(result, '\n')
		result = append(result, raw...)
	}
	n, err := out.Write(result)
	return err == nil && n == len(result)
}

func pin(unsigned, der []byte) nfse.DPSApproval {
	return func(ctx context.Context, doc, leaf []byte) error {
		if ctx.Err() != nil || !bytes.Equal(doc, unsigned) || !bytes.Equal(leaf, der) {
			return nfse.ErrInvalid
		}
		return nil
	}
}

// A single subjectAltName otherName binds the fixed synthetic issuer.
// This ephemeral self-signed leaf is never installed as a trust anchor.
func testLeaf(key *rsa.PrivateKey, at time.Time) ([]byte, error) {
	type otherName struct {
		Type  asn1.ObjectIdentifier
		Value []byte `asn1:"explicit,tag:0"`
	}
	san, err := asn1.Marshal(struct {
		Other otherName `asn1:"tag:0"`
	}{otherName{asn1.ObjectIdentifier{2, 16, 76, 1, 3, 3}, []byte(issuer)}})
	if err != nil {
		return nil, err
	}
	leaf := x509.Certificate{
		Subject:   pkix.Name{CommonName: "Abastevo Fiscal synthetic DPS"},
		NotBefore: at.Add(-time.Hour), NotAfter: at.Add(time.Hour),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		ExtraExtensions:       []pkix.Extension{{Id: asn1.ObjectIdentifier{2, 5, 29, 17}, Value: san}},
	}
	return x509.CreateCertificate(rand.Reader, &leaf, &leaf, &key.PublicKey, key)
}
