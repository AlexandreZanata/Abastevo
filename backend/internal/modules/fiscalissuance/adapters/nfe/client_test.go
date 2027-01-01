package nfe

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	host     = "homologacao.sefaz.mt.gov.br"
	issuer   = "ZZTEST00000000"
	key55    = "512612ZZTEST00000000550010000000011000000012"
	key65    = "512612ZZTEST00000000650010000000011000000015"
	stamp    = "2026-12-28T12:00:00-04:00"
	protocol = "151260000000001"
	dg       = "AAAAAAAAAAAAAAAAAAAAAAAAAAA="
)

type policy struct{ deny, invalid bool }

func (p policy) Approve(ctx context.Context, scope Scope, endpoint string, digest [32]byte) error {
	if p.deny || scope.Issuer != issuer || scope.Municipality != "5107925" || digest == [32]byte{} || !strings.HasPrefix(endpoint, "https://"+host+"/") {
		return errors.New(key55)
	}
	return nil
}
func (p policy) Validate(ctx context.Context, scope Scope, raw []byte) error {
	if p.invalid || !bytes.Contains(raw, []byte("nfeResultMsg")) {
		return errors.New(key55)
	}
	return nil
}

func cert(t *testing.T, usage x509.ExtKeyUsage) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(int64(usage)), DNSNames: []string{host}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

func prefix(model string) string {
	if model == "55" {
		return "/nfews/v2/services/"
	}
	return "/nfcews/services/"
}
func testContract(model string, query bool) (string, string, string) {
	service, method, path := "NFeStatusServico4", "nfeStatusServicoNF", "NfeStatusServico4"
	if query {
		service, method, path = "NFeConsultaProtocolo4", "nfeConsultaNF", "NfeConsulta4"
	}
	return "http://www.portalfiscal.inf.br/nfe/wsdl/" + service, method, prefix(model) + path
}
func wsdl(model string, query bool) []byte {
	ns, method, path := testContract(model, query)
	return []byte(fmt.Sprintf(`<definitions xmlns="http://schemas.xmlsoap.org/wsdl/" xmlns:s="http://schemas.xmlsoap.org/wsdl/soap12/" targetNamespace="%s">
        <binding name="Test"><operation name="%s"><s:operation soapAction="%s/%s"/></operation></binding>
        <service name="Test"><port name="Test"><s:address location="https://%s%s"/></port></service>
        </definitions>`, ns, method, ns, method, host, path))
}

func testClient(t *testing.T, model string, p policy, handler http.HandlerFunc) *Client {
	t.Helper()
	return testClientFor(t, issuer, model, p, handler)
}

func testClientFor(t *testing.T, company, model string, p Policy, handler http.HandlerFunc) *Client {
	t.Helper()
	serverCert, roots := cert(t, x509.ExtKeyUsageServerAuth)
	clientCert, clients := cert(t, x509.ExtKeyUsageClientAuth)
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || r.Method != "POST" || r.Host != host {
			t.Error("missing private mTLS")
		}
		w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
		handler(w, r)
	}))
	s.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{serverCert}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: clients}
	s.StartTLS()
	t.Cleanup(s.Close)
	cfg := Config{Scope: Scope{Issuer: company, Municipality: "5107925", Model: model}, Roots: roots, Certificate: clientCert, Policy: p, StatusWSDL: wsdl(model, false), QueryWSDL: wsdl(model, true)}
	c, err := NewRestricted(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	tr := c.http.Transport.(*http.Transport)
	if tr.Proxy != nil || !tr.DisableCompression || tr.TLSClientConfig.InsecureSkipVerify || c.http.Timeout <= 0 {
		t.Fatal("unsafe transport")
	}
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != host+":443" {
			return nil, errors.New("unexpected address")
		}
		return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
	}
	return c
}

func response(model, key string) string {
	ns, _, _ := testContract(model, key != "")
	root, code, extra := "retConsStatServ", "107", ""
	if key != "" {
		root, code = "retConsSitNFe", "100"
		extra = `<chNFe>` + key + `</chNFe><protNFe versao="4.00"><infProt Id="ID` + protocol + `"><tpAmb>2</tpAmb><verAplic>TEST</verAplic><chNFe>` + key + `</chNFe><dhRecbto>` + stamp + `</dhRecbto><nProt>` + protocol + `</nProt><digVal>` + dg + `</digVal><cStat>100</cStat><xMotivo>test</xMotivo></infProt></protNFe>`
	}
	return `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><nfeResultMsg xmlns="` + ns + `"><` + root + ` versao="4.00" xmlns="http://www.portalfiscal.inf.br/nfe"><tpAmb>2</tpAmb><verAplic>TEST</verAplic><cStat>` + code + `</cStat><xMotivo>test</xMotivo><cUF>51</cUF><dhRecbto>` + stamp + `</dhRecbto>` + extra + `</` + root + `></nfeResultMsg></s:Body></s:Envelope>`
}

func TestBothRestrictedRoutes(t *testing.T) {
	for model, key := range map[string]string{"55": key55, "65": key65} {
		t.Run(model, func(t *testing.T) {
			var calls atomic.Int32
			c := testClient(t, model, policy{}, func(w http.ResponseWriter, r *http.Request) {
				query := calls.Add(1) == 2
				ns, method, path := testContract(model, query)
				body, _ := io.ReadAll(r.Body)
				want, selected := "<xServ>STATUS</xServ>", ""
				if query {
					want, selected = "<xServ>CONSULTAR</xServ><chNFe>"+key+"</chNFe>", key
				}
				if r.RequestURI != path || !strings.Contains(r.Header.Get("Content-Type"), ns+"/"+method) || !bytes.Contains(body, []byte(want)) || !bytes.Contains(body, []byte("<tpAmb>2</tpAmb>")) || !bytes.Contains(body, []byte(`<nfeDadosMsg xmlns="`+ns+`">`)) {
					t.Error("wrong SOAP route")
				}
				_, _ = io.WriteString(w, response(model, selected))
			})
			if strings.Contains(fmt.Sprintf("%+v %#v", c, c), issuer) {
				t.Fatal("client identity leaked")
			}
			if err := c.Status(t.Context()); err != nil {
				t.Fatal(err)
			}
			got, err := c.Reconcile(t.Context(), key, dg)
			if err != nil || got.Number != protocol || got.ReceivedAt.IsZero() || !bytes.Contains(got.XML, []byte(key)) || strings.Contains(fmt.Sprintf("%+v %#v", got, got), key) || calls.Load() != 2 {
				t.Fatal("invalid restricted evidence")
			}
		})
	}
}

func TestBadEvidence(t *testing.T) {
	good := response("55", key55)
	for _, change := range [][2]string{
		{"<tpAmb>2", "<tpAmb>1"}, {"<cUF>51", "<cUF>35"}, {"<cStat>100", "<cStat>999"},
		{"<cStat>100", "<cStat>101"}, {dg, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 20))},
		{key55, key65}, {"<nProt>", "<nProt>1</nProt><nProt>"}, {"<cStat>100", "<cStat xmlns=\"urn:other\">100"},
		{"<tpAmb>2", "<tpAmb>2</tpAmb><tpAmb>2"}, {"<protNFe", "<procEventoNFe/><protNFe"},
		{"</infProt>", "<cMsg>1</cMsg></infProt>"}, {"</infProt>", "<cStat>100</cStat></infProt>"}, {"<s:Body>", "<s:Body><Fault/>"},
		{"<s:Envelope", "<!DOCTYPE x><s:Envelope"}, {"</s:Envelope>", "</s:Envelope><extra/>"},
		{"</nProt>", "</nProt><nProt>ignored</nProt>"}, {"<digVal>", "<digVal>bad"},
		{"<s:Body>", "<s:Body>" + strings.Repeat(" ", 1<<20)},
	} {
		var calls atomic.Int32
		c := testClient(t, "55", policy{}, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			_, _ = io.WriteString(w, strings.Replace(good, change[0], change[1], 1))
		})
		v, err := c.Reconcile(t.Context(), key55, dg)
		if err != ErrUncertain || len(v.XML) > 0 || calls.Load() != 1 {
			t.Errorf("unsafe evidence for %s", change[0])
		}
	}
}

func TestLocalGuards(t *testing.T) {
	never := func(http.ResponseWriter, *http.Request) { t.Error("unapproved network access") }
	c := testClient(t, "55", policy{}, never)
	for _, k := range []string{key65, key55[:43] + "3", strings.Replace(key55, issuer, "YYTEST00000000", 1), key55 + "/", ""} {
		if _, err := c.Reconcile(t.Context(), k, dg); err != ErrInvalid {
			t.Error("invalid key accepted")
		}
	}
	if _, err := c.Reconcile(t.Context(), key55, "AA=="); err != ErrInvalid {
		t.Error("short digest accepted")
	}
	c = testClient(t, "55", policy{deny: true}, never)
	if err := c.Status(t.Context()); err != ErrInvalid {
		t.Error("missing approval")
	}
	if _, err := c.Reconcile(t.Context(), key55, dg); err != ErrInvalid {
		t.Error("missing approval")
	}
}
