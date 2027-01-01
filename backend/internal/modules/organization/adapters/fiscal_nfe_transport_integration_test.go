//go:build integration && fiscalrestore

package adapters_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// Keep the temporary transport identities independent of the XML signer.
func nfeLoopbackCertificates(t *testing.T) (*x509.CertPool, tls.Certificate, tls.Certificate) {
	t.Helper()
	generate := func() *ecdsa.PrivateKey {
		t.Helper()
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal("generate temporary TLS key")
		}
		return k
	}
	now := time.Now()
	rootKey := generate()
	root := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Synthetic NF-e restore CA"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageCertSign,
		BasicConstraintsValid: true, IsCA: true, MaxPathLenZero: true,
	}
	issue := func(template *x509.Certificate, key *ecdsa.PrivateKey) *x509.Certificate {
		t.Helper()
		der, err := x509.CreateCertificate(rand.Reader, template, root, &key.PublicKey, rootKey)
		if err != nil {
			t.Fatal("issue temporary TLS certificate")
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal("parse temporary TLS certificate")
		}
		return cert
	}
	root = issue(root, rootKey)
	roots := x509.NewCertPool()
	roots.AddCert(root)
	leaf := func(serial int64, use x509.ExtKeyUsage) tls.Certificate {
		t.Helper()
		key := generate()
		template := &x509.Certificate{
			Subject:      pkix.Name{CommonName: "Synthetic NF-e transport"},
			SerialNumber: big.NewInt(serial), NotBefore: root.NotBefore, NotAfter: root.NotAfter,
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{use},
		}
		if use == x509.ExtKeyUsageServerAuth {
			template.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)}
		}
		cert := issue(template, key)
		return tls.Certificate{Certificate: [][]byte{cert.Raw}, PrivateKey: key, Leaf: cert}
	}
	return roots, leaf(2, x509.ExtKeyUsageServerAuth), leaf(3, x509.ExtKeyUsageClientAuth)
}

// B-BR-FIS-041. Consume one exact SOAP batch, lose its response, then
// answer one key-only inquiry from the restored operator.
func nfeLoopback(t *testing.T, c nfeCommand) (
	submit func(context.Context, []byte) ([]byte, error),
	lookup func(context.Context, string, string) ([]byte, [32]byte, error),
	pin [32]byte, verify func() []byte,
) {
	t.Helper()
	roots, serverCert, clientCert := nfeLoopbackCertificates(t)
	pin = sha256.Sum256(clientCert.Leaf.Raw)
	const batchNS = nfeTestNS + "/wsdl/NFeAutorizacao4"
	const queryNS = nfeTestNS + "/wsdl/NFeConsultaProtocolo4"
	const media = `application/soap+xml; charset=utf-8`
	envelope := func(ns string, data []byte) []byte {
		return []byte(`<Envelope xmlns="http://www.w3.org/2003/05/soap-envelope"><Body><nfeDadosMsg xmlns="` +
			ns + `">` + string(data) + `</nfeDadosMsg></Body></Envelope>`)
	}
	query := []byte(`<consSitNFe xmlns="` + nfeTestNS + `" versao="4.00"><tpAmb>2</tpAmb><xServ>CONSULTAR</xServ><chNFe>` + c.key + `</chNFe></consSitNFe>`)
	type message struct {
		path, contentType string
		body              []byte
	}
	base := "/nfews/v2/services/"
	if c.in.Model == "65" {
		base = "/nfcews/services/"
	}
	batch := message{base + "NfeAutorizacao4", media + `; action="` + batchNS + `/nfeAutorizacaoLote"`, envelope(batchNS, c.batch())}
	check := message{base + "NfeConsulta4", media + `; action="` + queryNS + `/nfeConsultaNF"`, envelope(queryNS, query)}
	reply := nfeTestSOAP(c.key, c.ref, true)
	failed := errors.New("synthetic NF-e exchange unavailable")
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal("bind private IPv4 listener")
	}
	addr := listener.Addr().String()
	var submits, lookups, requests atomic.Int32
	var consumed, lost, recovered atomic.Bool
	capture := make(chan []byte, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		want := batch
		if n == 2 {
			want = check
		}
		if n > 2 || r.Method != http.MethodPost || r.Host != addr || r.RequestURI != want.path ||
			r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || sha256.Sum256(r.TLS.VerifiedChains[0][0].Raw) != pin ||
			r.Header.Get("Content-Type") != want.contentType || r.Header.Get("Accept") != "application/soap+xml" ||
			r.ContentLength != int64(len(want.body)) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, r.ContentLength+1))
		if err != nil || !bytes.Equal(raw, want.body) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if n == 1 {
			capture <- raw
			consumed.Store(true)
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Content-Type", media)
		_, _ = w.Write(reply)
	})
	server := &http.Server{
		Handler: handler, ErrorLog: log.New(io.Discard, "", 0), ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{serverCert},
			ClientCAs: roots, ClientAuth: tls.RequireAndVerifyClientCert},
	}
	done := make(chan error, 1)
	go func() { done <- server.ServeTLS(listener, "", "") }()
	t.Cleanup(func() {
		_ = server.Close()
		if !errors.Is(<-done, http.ErrServerClosed) {
			t.Error("synthetic TLS server failed")
		}
	})
	client := &http.Client{
		Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			TLSClientConfig:    &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, Certificates: []tls.Certificate{clientCert}},
			DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				if network != "tcp" || address != addr {
					return nil, failed
				}
				return (&net.Dialer{}).DialContext(ctx, "tcp4", addr)
			},
		},
	}
	t.Cleanup(client.CloseIdleConnections)
	post := func(ctx context.Context, msg message) (*http.Response, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+msg.path, bytes.NewReader(msg.body))
		if err != nil {
			return nil, failed
		}
		r.GetBody = nil
		r.Header.Set("Content-Type", msg.contentType)
		r.Header.Set("Accept", "application/soap+xml")
		return client.Do(r)
	}
	submit = func(ctx context.Context, raw []byte) ([]byte, error) {
		if submits.Add(1) != 1 || !bytes.Equal(raw, c.batch()) {
			return nil, failed
		}
		request := batch
		request.body = envelope(batchNS, raw)
		res, err := post(ctx, request)
		if err == nil {
			res.Body.Close()
		} else if consumed.Load() && ctx.Err() == nil {
			lost.Store(true)
		}
		return nil, failed
	}
	lookup = func(ctx context.Context, key, digest string) ([]byte, [32]byte, error) {
		if lookups.Add(1) != 1 || !lost.Load() || key != c.key || digest != c.ref {
			return nil, [32]byte{}, failed
		}
		res, err := post(ctx, check)
		if err != nil {
			return nil, [32]byte{}, failed
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(res.Body, int64(len(reply)+1)))
		if err != nil || res.StatusCode != 200 || res.TLS == nil || len(res.TLS.VerifiedChains) == 0 ||
			res.Header.Get("Content-Type") != media || !bytes.Equal(raw, reply) {
			return nil, [32]byte{}, failed
		}
		recovered.Store(true)
		return raw, pin, nil
	}
	verify = func() []byte {
		t.Helper()
		if submits.Load() != 1 || lookups.Load() != 1 || requests.Load() != 2 || !consumed.Load() || !lost.Load() || !recovered.Load() {
			t.Fatal("expected one complete mTLS submission, a lost reply and one original-key inquiry")
		}
		return <-capture
	}
	return
}
