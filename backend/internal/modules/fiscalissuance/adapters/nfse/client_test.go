package nfse

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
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

type fixtureValidator struct {
	dpsErr, nfseErr error
}

func (v fixtureValidator) ValidateDPS(context.Context, []byte) error  { return v.dpsErr }
func (v fixtureValidator) ValidateNFSe(context.Context, []byte) error { return v.nfseErr }

const (
	restrictedHost = "sefin.producaorestrita.nfse.gov.br"
	prefix         = "/API/SefinNacional"
)

func certificate(t *testing.T, usage x509.ExtKeyUsage, expiry time.Time) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(int64(usage)), DNSNames: []string{restrictedHost}, NotBefore: time.Now().Add(-2 * time.Hour), NotAfter: expiry, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

func localClient(t *testing.T, v Validator, handler http.HandlerFunc) *Client {
	t.Helper()
	cert := certificate(t, x509.ExtKeyUsageClientAuth, time.Now().Add(time.Hour))
	serverCert := certificate(t, x509.ExtKeyUsageServerAuth, time.Now().Add(time.Hour))
	c, err := NewRestricted(cert, v)
	if err != nil {
		t.Fatal(err)
	}
	clients := x509.NewCertPool()
	clients.AddCert(cert.Leaf)
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != restrictedHost || r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || r.Header.Get("Accept") != "application/json" {
			t.Error("missing restricted host, mTLS or JSON Accept")
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		handler(w, r)
	}))
	s.TLS = &tls.Config{Certificates: []tls.Certificate{serverCert}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: clients, MinVersion: tls.VersionTLS12}
	s.StartTLS()
	t.Cleanup(s.Close)
	t.Cleanup(c.Close)
	tr := c.http.Transport.(*http.Transport)
	if tr.Proxy != nil || tr.TLSClientConfig.InsecureSkipVerify || tr.TLSClientConfig.MinVersion < tls.VersionTLS12 || !tr.DisableCompression || c.http.Timeout <= 0 {
		t.Fatal("unsafe production transport")
	}
	tr.TLSClientConfig.RootCAs = x509.NewCertPool()
	tr.TLSClientConfig.RootCAs.AddCert(serverCert.Leaf)
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != restrictedHost+":443" {
			return nil, errors.New("unexpected target")
		}
		return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
	}
	return c
}

func TestRestrictedSubmitAndRecover(t *testing.T) {
	var calls atomic.Int32
	post := success(t, true)
	mappings := envelope(t, map[string]any{"idDps": fakeID[3:], "chaveAcesso": fakeKey})
	get := success(t, false)
	c := localClient(t, fixtureValidator{}, func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			if r.Method != "POST" || r.RequestURI != prefix+"/nfse" || r.Header.Get("Content-Type") != "application/json" {
				t.Error("wrong POST endpoint")
			}
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 {
				t.Error("wrong JSON")
				return
			}
			raw, err := base64.StdEncoding.DecodeString(body["dpsXmlGZipB64"])
			if err != nil {
				t.Error(err)
				return
			}
			z, err := gzip.NewReader(bytes.NewReader(raw))
			if err != nil {
				t.Error(err)
				return
			}
			defer z.Close()
			data, err := io.ReadAll(z)
			if err != nil || string(data) != fixtureDPS() {
				t.Error("signed bytes changed")
			}
			w.WriteHeader(201)
			io.WriteString(w, post)
		case 2:
			if r.Method != "GET" || r.RequestURI != prefix+"/dps/"+fakeID[3:] {
				t.Error("wrong DPS lookup")
			}
			io.WriteString(w, mappings)
		case 3, 4:
			if r.Method != "GET" || r.RequestURI != prefix+"/nfse/"+fakeKey {
				t.Error("wrong NFS-e lookup")
			}
			io.WriteString(w, get)
		default:
			t.Error("unexpected retry")
		}
	})
	check := func(r Result, err error) {
		t.Helper()
		if err != nil || r.DPSID != fakeID || r.AccessKey != fakeKey || string(r.XML) != fixtureNFSe() {
			t.Fatalf("bad result: %v", err)
		}
		b, _ := json.Marshal(r)
		logged := fmt.Sprintf("%+v %#v %s", r, r, b)
		if strings.Contains(logged, fakeIssuer) || strings.Contains(logged, "<NFSe") || len(b) > 2 {
			t.Error("result exposes private content")
		}
	}
	check(c.Submit(t.Context(), []byte(fixtureDPS())))
	check(c.Reconcile(t.Context(), []byte(fixtureDPS())))
	check(c.Lookup(t.Context(), fakeKey))
	if calls.Load() != 4 {
		t.Error("missing wire operations")
	}
}

func TestFailBeforeTransport(t *testing.T) {
	valid := certificate(t, x509.ExtKeyUsageClientAuth, time.Now().Add(time.Hour))
	wrong := certificate(t, x509.ExtKeyUsageServerAuth, time.Now().Add(time.Hour))
	expired := certificate(t, x509.ExtKeyUsageClientAuth, time.Now().Add(-time.Hour))
	mismatch := valid
	mismatch.PrivateKey = wrong.PrivateKey
	for _, cert := range []tls.Certificate{{}, wrong, expired, mismatch} {
		if _, err := NewRestricted(cert, fixtureValidator{}); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid mTLS certificate accepted")
		}
	}
	if _, err := NewRestricted(valid, nil); !errors.Is(err, ErrInvalid) {
		t.Error("nil validator accepted")
	}
	never := func(w http.ResponseWriter, r *http.Request) { t.Error("network call before admission") }
	c := localClient(t, fixtureValidator{}, never)
	changes := [][2]string{
		{"1.02", "1.01"}, {"<tpAmb>2", "<tpAmb>1"}, {"<tpEmit>1", "<tpEmit>2"},
		{"<finNFSe>0", "<finNFSe>1"}, {"<prest>", "<subst/><prest>"}, {"<serie>1", "<serie>2"},
		{"<nDPS>1", "<nDPS>2"}, {"<CNPJ>Z", "<CNPJ>Y"}, {"<tpAmb>", "<tpAmb>2</tpAmb><tpAmb>"},
		{"<DPS", "<!DOCTYPE DPS><DPS"}, {"<DPS", "<?evil?><DPS"}, {"</DPS>", "</DPS><DPS/>"},
		{placeholder(fakeID), ""}, {"#" + fakeID, "#other"}, {"<DPS", "<foo:DPS"}, {"<infDPS", "<infDPS Id=\"x\"/><infDPS"},
		{"<serv>", strings.Repeat("<x>", 70) + strings.Repeat("</x>", 70) + "<serv>"},
		{"<serv>", strings.Repeat(" ", maxXML+1) + "<serv>"},
	}
	for _, change := range changes {
		dps := strings.Replace(fixtureDPS(), change[0], change[1], 1)
		if _, err := c.Submit(t.Context(), []byte(dps)); !errors.Is(err, ErrInvalid) {
			t.Errorf("accepted change to %q: %v", change[0], err)
		}
	}
	for _, key := range []string{"", fakeKey[:49], "NFS" + fakeKey, fakeKey[:49] + "/", strings.ToLower(fakeKey)} {
		if _, err := c.Lookup(t.Context(), key); !errors.Is(err, ErrInvalid) {
			t.Error("invalid key accepted")
		}
	}
	denied := localClient(t, fixtureValidator{dpsErr: errors.New(fakeID)}, never)
	if _, err := denied.Submit(t.Context(), []byte(fixtureDPS())); err != ErrInvalid {
		t.Error("validator failure not redacted")
	}
	if _, err := denied.Reconcile(t.Context(), []byte(fixtureDPS())); err != ErrInvalid {
		t.Error("unvalidated lookup")
	}
}

func TestTypedNilCredentialsAndExpiredClient(t *testing.T) {
	valid := certificate(t, x509.ExtKeyUsageClientAuth, time.Now().Add(time.Hour))
	var v *fixtureValidator
	if _, err := NewRestricted(valid, v); err != ErrInvalid {
		t.Error("nil validator accepted")
	}
	var key *ecdsa.PrivateKey
	valid.PrivateKey = key
	if _, err := NewRestricted(valid, fixtureValidator{}); err != ErrInvalid {
		t.Error("nil signing key accepted")
	}
	c := localClient(t, fixtureValidator{}, func(http.ResponseWriter, *http.Request) { t.Error("expired credential reached network") })
	c.leaf.NotAfter = time.Now().Add(-time.Second)
	if _, err := c.Lookup(t.Context(), fakeKey); err != ErrInvalid {
		t.Error("expired pooled credential accepted")
	}
}
