//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

var eventZone = time.FixedZone("MT", -4*3600)

func eventNow() time.Time { return time.Now().In(eventZone).Truncate(time.Second) }

// An event is decided at the database clock, so its synthetic leaf must be
// valid today. The key lives in this process only.
var eventTestIdentity = sync.OnceValues(func() (*rsa.PrivateKey, []byte) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil
	}
	san := pkix.Extension{Id: asn1.ObjectIdentifier{2, 5, 29, 17},
		Value: append([]byte{0x30, 27, 0xa0, 25, 6, 5, 0x60, 0x4c, 1, 3, 3, 0xa0, 16, 4, 14}, previewProvider...)}
	cert := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Abastevo Fiscal synthetic events"},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().Add(24 * time.Hour), BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment, ExtraExtensions: []pkix.Extension{san}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, nil
	}
	return key, der
})

func eventSignInvoice(_ context.Context, s goods.Snapshot, unsigned []byte) ([]byte, error) {
	private, der := eventTestIdentity()
	id := "NFe" + s.AccessKey()
	body, ok := strings.CutSuffix(string(unsigned), "</NFe>")
	rest, match := strings.CutPrefix(body, `<NFe xmlns="`+nfeTestNS+`"><infNFe versao="4.00" Id="`+id+`">`)
	rest, _, closed := strings.Cut(rest, "</infNFe>")
	if !ok || !match || !closed {
		return nil, nfe.ErrInvalid
	}
	target := `<infNFe xmlns="` + nfeTestNS + `" Id="` + id + `" versao="4.00">` + strings.NewReplacer("&#34;", "\"", "&#39;", "'").Replace(rest) + "</infNFe>"
	signed, _ := nfeTestEnvelope(private, der, body, "</NFe>", id, target)
	return signed, nil
}

func eventSign(_ context.Context, e event.Event, unsigned []byte) ([]byte, error) {
	private, der := eventTestIdentity()
	body, ok := strings.CutSuffix(string(unsigned), "</evento>")
	_, inner, match := strings.Cut(body, "<infEvento ")
	if !ok || !match {
		return nil, nfe.ErrInvalid
	}
	target := `<infEvento xmlns="` + nfeTestNS + `" ` + strings.NewReplacer("&#34;", "\"", "&#39;", "'").Replace(inner)
	signed, _ := nfeTestEnvelope(private, der, body, "</evento>", e.ID(), target)
	return signed, nil
}

// eventAuthority is a synthetic authority on a loopback TLS listener. It
// keeps what it registered, so a lookup shows an event whose reply was lost.
type eventAuthority struct {
	server *httptest.Server
	pin    [32]byte

	mu             sync.Mutex
	status         string // The answer to the next events. Empty means 135.
	lost, mute     bool   // Keep the event and drop its reply, or drop both.
	sent           map[[32]byte]bool
	protocols      map[string]string
	records        map[string][]string
	registered     map[string]bool
	sends, lookups int
}

func newEventAuthority(t *testing.T) *eventAuthority {
	t.Helper()
	a := &eventAuthority{sent: map[[32]byte]bool{}, protocols: map[string]string{}, records: map[string][]string{}, registered: map[string]bool{}}
	a.server = httptest.NewUnstartedServer(http.HandlerFunc(a.serve))
	a.server.Config.ErrorLog = log.New(io.Discard, "", 0)
	a.server.StartTLS()
	t.Cleanup(a.server.Close)
	if !strings.HasPrefix(a.server.URL, "https://127.0.0.1:") {
		t.Fatal("the synthetic authority must stay on the loopback")
	}
	a.pin = sha256.Sum256(a.server.Certificate().Raw)
	return a
}

func (a *eventAuthority) set(status string, lost, mute bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.status, a.lost, a.mute = status, lost, mute
}

func (a *eventAuthority) calls() (sends, lookups int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sends, a.lookups
}

func eventField(raw, name string) string {
	return string(regexp.MustCompile("<" + name + ">([^<]*)</" + name + ">").FindSubmatch(append([]byte(raw), "<"+name+"></"+name+">"...))[1])
}

func (a *eventAuthority) serve(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	body, now := string(raw), eventNow().Format("2006-01-02T15:04:05-07:00")
	var reply string
	switch r.URL.Path {
	case "/invoice":
		_, tail, _ := strings.Cut(body, `Id="NFe`)
		key, ref := tail[:44], eventField(body, "DigestValue")
		a.protocols[key] = strings.ReplaceAll(nfeTestProtocol(key, ref), nfeTestReceipt, now)
		reply = strings.ReplaceAll(string(nfeTestSOAP(key, ref, false)), nfeTestReceipt, now)
	case "/event":
		a.sends++
		if a.mute {
			panic(http.ErrAbortHandler)
		}
		reply = a.register(body, now)
		if a.lost {
			panic(http.ErrAbortHandler)
		}
	case "/consult":
		a.lookups++
		if a.mute {
			panic(http.ErrAbortHandler)
		}
		status := "100"
		if a.registered[body+string(event.Cancel)+"1"] || a.registered[body+string(event.Replace)+"1"] {
			status = "101"
		}
		reply = `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><nfeResultMsg xmlns="` + nfeTestNS + `/wsdl/NFeConsultaProtocolo4"><retConsSitNFe xmlns="` +
			nfeTestNS + `" versao="4.00"><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cStat>` + status + `</cStat><xMotivo>Teste</xMotivo><cUF>51</cUF><dhRecbto>` + now +
			`</dhRecbto><chNFe>` + body + `</chNFe>` + a.protocols[body] + strings.Join(a.records[body], "") + `</retConsSitNFe></nfeResultMsg></s:Body></s:Envelope>`
	default:
		panic(http.ErrAbortHandler)
	}
	a.sent[sha256.Sum256([]byte(reply))] = true
	_, _ = io.WriteString(w, reply)
}

// register answers one envEvento. A repeated natural key is a duplicate.
func (a *eventAuthority) register(body, now string) string {
	start, end := strings.Index(body, "<evento "), strings.LastIndex(body, "</envEvento>")
	document, key, kind, sequence, status := body[start:end], eventField(body, "chNFe"), eventField(body, "tpEvento"), eventField(body, "nSeqEvento"), a.status
	if status == "" {
		status = "135"
	}
	if a.registered[key+kind+sequence] {
		status = "573"
	}
	id, protocol := "", ""
	if status == "135" || status == "136" || status == "155" {
		number := fmt.Sprintf("1512600001%05d", len(a.registered)+1)
		id, protocol = ` Id="ID`+number+`"`, "<nProt>"+number+"</nProt>"
	}
	info := `<infEvento` + id + `><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cOrgao>51</cOrgao><cStat>` + status + `</cStat><xMotivo>Teste</xMotivo><chNFe>` + key +
		`</chNFe><tpEvento>` + kind + `</tpEvento><xEvento>Evento</xEvento><nSeqEvento>` + sequence + `</nSeqEvento><dhRegEvento>` + now + `</dhRegEvento>` + protocol + `</infEvento>`
	if protocol != "" {
		a.registered[key+kind+sequence] = true
		a.records[key] = append(a.records[key], `<procEventoNFe versao="1.00">`+document+`<retEvento versao="1.00">`+info+`</retEvento></procEventoNFe>`)
	}
	return `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><nfeResultMsg xmlns="` + nfeTestNS + `/wsdl/NFeRecepcaoEvento4"><retEnvEvento xmlns="` + nfeTestNS +
		`" versao="1.00"><idLote>` + eventField(body, "idLote") + `</idLote><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cOrgao>51</cOrgao><cStat>128</cStat><xMotivo>Lote processado</xMotivo>` +
		`<retEvento versao="1.00">` + info + `</retEvento></retEnvEvento></nfeResultMsg></s:Body></s:Envelope>`
}

// call returns the bytes and the certificate that answered.
func (a *eventAuthority) call(ctx context.Context, path string, body []byte) ([]byte, [32]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, a.server.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, [32]byte{}, err
	}
	// A POST with a body is never repeated by the client.
	request.GetBody = nil
	reply, err := a.server.Client().Do(request)
	if err != nil {
		return nil, [32]byte{}, err
	}
	defer reply.Body.Close()
	raw, err := io.ReadAll(reply.Body)
	return raw, sha256.Sum256(reply.TLS.PeerCertificates[0].Raw), err
}

func (a *eventAuthority) submit(ctx context.Context, body []byte) ([]byte, error) {
	raw, _, err := a.call(ctx, "/event", body)
	return raw, err
}

func (a *eventAuthority) lookup(ctx context.Context, key, _ string) ([]byte, [32]byte, error) {
	return a.call(ctx, "/consult", []byte(key))
}

func (a *eventAuthority) wrote(soap []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.sent[sha256.Sum256(soap)] {
		return nfe.ErrInvalid
	}
	return nil
}

// eventInvoicePolicy admits invoices of the dated identity, and only replies
// that this authority wrote.
type eventInvoicePolicy struct {
	nfeTestPolicy
	a *eventAuthority
}

func (eventInvoicePolicy) VerifyOriginal(_ context.Context, sale goods.Snapshot, _ uint64, signed []byte) (string, error) {
	_, der := eventTestIdentity()
	return nfeTestVerify(sale, signed, der)
}

func (p eventInvoicePolicy) VerifyEvidence(_ context.Context, _ nfe.Scope, _ uint64, lookup bool, soap, _ []byte) error {
	if lookup {
		return nfe.ErrInvalid
	}
	return p.a.wrote(soap)
}

type eventTestPolicy struct{ a *eventAuthority }

func (eventTestPolicy) VerifyEvent(_ context.Context, e event.Event, lot uint64, signed []byte) (string, error) {
	_, der := eventTestIdentity()
	if lot == 0 || e.Key().Issuer != previewProvider {
		return "", nfe.ErrInvalid
	}
	return nfe.VerifyCompactEvent(e, signed, der)
}

func (p eventTestPolicy) VerifyRegistration(_ context.Context, s nfe.EventScope, lookup bool, soap []byte) error {
	if lookup && s.CertificateDigest != p.a.pin || !lookup && s.CertificateDigest != [32]byte{} {
		return nfe.ErrInvalid
	}
	return p.a.wrote(soap)
}

func (p eventTestPolicy) VerifyRefusal(_ context.Context, _ nfe.EventScope, _ string, soap []byte) error {
	return p.a.wrote(soap)
}
