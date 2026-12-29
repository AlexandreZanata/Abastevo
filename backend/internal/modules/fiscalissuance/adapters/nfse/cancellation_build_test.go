package nfse

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
)

func exampleCancellation() dps.Cancellation {
	s := exampleDPS()
	return dps.Cancellation{AccessKey: s.IssueCity + "22" + s.ProviderCNPJ + "0000000000001261200001" + "TEST0", ProviderCNPJ: s.ProviderCNPJ,
		At: s.IssuedAt.Add(time.Hour), Reason: dps.NotProvided, Text: `Serviço "A&B" <não> prestado`}
}

// B-BR-FIS-223. The bytes are complete, bound to one invoice and unsigned.
func TestPrepareCancellation(t *testing.T) {
	c := exampleCancellation()
	raw, err := PrepareCancellation(c)
	want := `<pedRegEvento xmlns="http://www.sped.fazenda.gov.br/nfse" versao="1.02"><infPedReg Id="PRE` + c.AccessKey + `101101"><tpAmb>2</tpAmb>` +
		`<verAplic>AbastevoBeta1</verAplic><dhEvento>2026-12-01T11:00:00-04:00</dhEvento><CNPJAutor>ZZTEST00000101</CNPJAutor><chNFSe>` + c.AccessKey +
		`</chNFSe><e101101><xDesc>Cancelamento de NFS-e</xDesc><cMotivo>2</cMotivo><xMotivo>Serviço "A&amp;B" &lt;não&gt; prestado</xMotivo></e101101></infPedReg></pedRegEvento>`
	if err != nil || string(raw) != want {
		t.Fatalf("request %v\n%s", err, raw)
	}
	for _, shown := range []string{fmt.Sprintf("%v %+v %#v", c, c, c), c.String()} {
		if strings.Contains(shown, "ZZTEST") || strings.Contains(shown, "prestado") {
			t.Fatal("private request was formatted")
		}
	}
	for name, change := range map[string]func(*dps.Cancellation){
		"another issuer":  func(c *dps.Cancellation) { c.ProviderCNPJ = exampleDPS().Buyer.CNPJ },
		"no issuer":       func(c *dps.Cancellation) { c.ProviderCNPJ = "" },
		"another city":    func(c *dps.Cancellation) { c.AccessKey = "5103403" + c.AccessKey[7:] },
		"other generator": func(c *dps.Cancellation) { c.AccessKey = c.AccessKey[:7] + "1" + c.AccessKey[8:] },
		"short key":       func(c *dps.Cancellation) { c.AccessKey = c.AccessKey[:49] },
		"letter in key":   func(c *dps.Cancellation) { c.AccessKey = c.AccessKey[:30] + "A" + c.AccessKey[31:] },
		"lower-case code": func(c *dps.Cancellation) { c.AccessKey = strings.Replace(c.AccessKey, "TEST0", "test0", 1) },
		"other zone":      func(c *dps.Cancellation) { c.At = c.At.UTC() },
		"fraction":        func(c *dps.Cancellation) { c.At = c.At.Add(time.Millisecond) },
		"no instant":      func(c *dps.Cancellation) { c.At = time.Time{} },
		"no reason":       func(c *dps.Cancellation) { c.Reason = "" },
		"replacement":     func(c *dps.Cancellation) { c.Reason = "05" },
		"short text":      func(c *dps.Cancellation) { c.Text = strings.Repeat("x", 14) },
		"long text":       func(c *dps.Cancellation) { c.Text = strings.Repeat("x", 256) },
		"outside Latin-1": func(c *dps.Cancellation) { c.Text = "Serviço não prestado €" },
		"line break":      func(c *dps.Cancellation) { c.Text = "Serviço não\nprestado aqui" },
		"outer space":     func(c *dps.Cancellation) { c.Text = " Serviço não prestado" },
	} {
		changed := exampleCancellation()
		change(&changed)
		if raw, err := PrepareCancellation(changed); err != ErrInvalid || raw != nil {
			t.Error("accepted", name)
		}
	}
}

// The official restricted schema 1.02 accepts every document of the builder.
func TestOfficialRestrictedCancellationRequestXSD(t *testing.T) {
	dir := restrictedSchemas(t)
	for _, reason := range []dps.CancellationReason{dps.IssueError, dps.NotProvided, dps.OtherReason} {
		for _, text := range []string{exampleCancellation().Text, strings.Repeat("x", 15), strings.Repeat("é", 255)} {
			c := exampleCancellation()
			c.Reason, c.Text = reason, text
			raw, err := PrepareCancellation(c)
			if err != nil {
				t.Fatal(err)
			}
			checkRestrictedXSD(t, dir, "pedRegEvento", string(raw), true)
			signed := strings.Replace(string(raw), "</pedRegEvento>", placeholder("PRE"+c.AccessKey+"101101")+"</pedRegEvento>", 1)
			checkRestrictedXSD(t, dir, "pedRegEvento", signed, true)
			checkRestrictedXSD(t, dir, "pedRegEvento", strings.Replace(string(raw), "101101\"", "101101001\"", 1), false)
		}
	}
}
