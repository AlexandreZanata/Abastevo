package e2e

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

// The hosts that the API and the worker may call in a run. The provider
// addresses are constants of the product code, so the simulator is their
// HTTPS proxy and answers in their name. Every other host fails the run.
const (
	hostGoogleToken = "oauth2.googleapis.com"
	hostGoogleKeys  = "www.googleapis.com"
	hostPlay        = "androidpublisher.googleapis.com"
	hostPush        = "fcm.googleapis.com"

	adKeysPath = "/e2e/admob-keys.json"
	adKeyID    = 7

	scopePlay = "https://www.googleapis.com/auth/androidpublisher"
	scopePush = "https://www.googleapis.com/auth/firebase.messaging"
)

// Provider simulates every outside service. It ends the TLS of the provider
// hosts with a certificate of its own authority, which exists only in this run.
type Provider struct {
	authority []byte // PEM
	proxyAddr string
	sideAddr  string
	mailAddr  string

	mailPassword string

	googleKey  *rsa.PrivateKey
	accountKey *rsa.PrivateKey
	adKey      *ecdsa.PrivateKey

	mu         sync.Mutex
	unexpected []string
	purchases  map[string]*Purchase
	pushes     []Push
	inbox      map[string][]string
}

// Purchase is one Play subscription as Google reports it.
type Purchase struct {
	Account       string // the obfuscated account identifier
	Product, Plan string
	Expires       time.Time
	State         string // SUBSCRIPTION_STATE_ACTIVE unless set
	Acknowledged  int    // how many times the worker acknowledged it
}

// Push is one message that the worker handed to FCM.
type Push struct {
	Project, Topic string
	Data           map[string]string
}

// ProviderOptions says where the simulator listens. The zero value listens on
// loopback ports of the system's choice.
type ProviderOptions struct {
	// Listen is the address to bind, 127.0.0.1 unless set.
	Listen string
	// Advertise is the name by which the API reaches this machine, localhost
	// unless set.
	Advertise string
	// Ports are the proxy, the side service and the mail ports.
	Ports [3]int
	// Storage is the plain HTTP address of a disposable S3 server; the side
	// service puts TLS in front of it. Empty leaves storage out.
	Storage string
	// Bucket is the only bucket that passes.
	Bucket string
}

// StartProvider listens until the context ends.
func StartProvider(ctx context.Context, options ProviderOptions) (*Provider, error) {
	listen, advertise := options.Listen, options.Advertise
	if listen == "" {
		listen = "127.0.0.1"
	}
	if advertise == "" {
		advertise = "localhost"
	}
	p := &Provider{mailPassword: secret(), purchases: map[string]*Purchase{}, inbox: map[string][]string{}}
	var err error
	if p.googleKey, err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
		return nil, err
	}
	if p.accountKey, err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
		return nil, err
	}
	if p.adKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
		return nil, err
	}
	leaf, err := p.issue([]string{hostGoogleToken, hostGoogleKeys, hostPlay, hostPush, "localhost", advertise})
	if err != nil {
		return nil, err
	}
	secure := &tls.Config{Certificates: []tls.Certificate{leaf}, MinVersion: tls.VersionTLS12}

	listeners := make([]net.Listener, 3)
	for i := range listeners {
		if listeners[i], err = net.Listen("tcp", net.JoinHostPort(listen, fmt.Sprint(options.Ports[i]))); err != nil {
			for _, open := range listeners[:i] {
				_ = open.Close()
			}
			return nil, fmt.Errorf("e2e: simulator port: %w", err)
		}
	}
	reach := func(i int) string {
		_, port, _ := net.SplitHostPort(listeners[i].Addr().String())
		return net.JoinHostPort(advertise, port)
	}
	p.proxyAddr, p.sideAddr, p.mailAddr = reach(0), reach(1), reach(2)

	side, err := p.sideService(options.Storage, options.Bucket)
	if err != nil {
		return nil, err
	}
	quiet := log.New(io.Discard, "", 0)
	tunnels := &tunnelListener{conns: make(chan net.Conn), done: ctx.Done(), addr: listeners[0].Addr()}
	servers := []*http.Server{
		{Handler: p.proxy(tunnels, secure), ReadHeaderTimeout: 10 * time.Second, ErrorLog: quiet},
		{Handler: side, ReadHeaderTimeout: 10 * time.Second, ErrorLog: quiet},
		{Handler: http.HandlerFunc(p.serveProvider), ReadHeaderTimeout: 10 * time.Second, ErrorLog: quiet},
	}
	go func() { _ = servers[0].Serve(listeners[0]) }()
	go func() { _ = servers[1].Serve(tls.NewListener(listeners[1], secure)) }()
	go func() { _ = servers[2].Serve(tunnels) }()
	go p.serveMail(tls.NewListener(listeners[2], secure))
	context.AfterFunc(ctx, func() {
		for _, server := range servers {
			_ = server.Close()
		}
		_ = listeners[2].Close()
	})
	return p, nil
}

// issue makes a throwaway authority and one certificate for the given names.
func (p *Provider) issue(names []string) (tls.Certificate, error) {
	now := time.Now()
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	root := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Abastevo e2e throwaway authority"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, root, root, &rootKey.PublicKey, rootKey)
	if err != nil {
		return tls.Certificate{}, err
	}
	p.authority = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER})
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Abastevo e2e simulator"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	for _, name := range names {
		if ip := net.ParseIP(name); ip != nil {
			leaf.IPAddresses = append(leaf.IPAddresses, ip)
		} else {
			leaf.DNSNames = append(leaf.DNSNames, name)
		}
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, root, &key.PublicKey, rootKey)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: key}, nil
}

func (p *Provider) refuse(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.unexpected = append(p.unexpected, fmt.Sprintf(format, args...))
}

// CheckIsolation fails the run for every call that no simulated provider
// answers: a run must not try to reach another host.
func (p *Provider) CheckIsolation(t T) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, call := range p.unexpected {
		t.Errorf("a call left the simulated providers: %s", call)
	}
}

// tunnelListener serves the connections that the proxy accepted.
type tunnelListener struct {
	conns chan net.Conn
	done  <-chan struct{}
	addr  net.Addr
}

func (l *tunnelListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *tunnelListener) Close() error   { return nil }
func (l *tunnelListener) Addr() net.Addr { return l.addr }

// proxy admits only CONNECT to the simulated hosts.
func (p *Provider) proxy(tunnels *tunnelListener, secure *tls.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port, err := net.SplitHostPort(r.Host)
		known := err == nil && port == "443" && (host == hostGoogleToken || host == hostGoogleKeys || host == hostPlay || host == hostPush)
		if r.Method != http.MethodConnect || !known {
			p.refuse("%s %s", r.Method, r.Host)
			http.Error(w, "e2e: this host is not simulated", http.StatusForbidden)
			return
		}
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
			_ = conn.Close()
			return
		}
		select {
		case tunnels.conns <- tls.Server(conn, secure):
		case <-tunnels.done:
			_ = conn.Close()
		}
	})
}

func (p *Provider) serveProvider(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return
	}
	switch {
	case r.Host == hostGoogleToken && r.Method == http.MethodPost && r.URL.Path == "/token":
		p.accessToken(w, body)
	case r.Host == hostGoogleKeys && r.Method == http.MethodGet && r.URL.Path == "/oauth2/v3/certs":
		writeJSON(w, map[string]any{"keys": []any{map[string]string{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": googleKeyID,
			"n": base64.RawURLEncoding.EncodeToString(p.googleKey.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(p.googleKey.E)).Bytes()),
		}}})
	case r.Host == hostPlay && p.authorized(r, scopePlay):
		p.play(w, r)
	case r.Host == hostPush && r.Method == http.MethodPost && p.authorized(r, scopePush):
		p.push(w, r, body)
	default:
		p.refuse("%s https://%s%s", r.Method, r.Host, r.URL.Path)
		http.Error(w, "e2e: this call is not simulated", http.StatusNotImplemented)
	}
}

// accessToken exchanges a service account assertion as Google does: the
// signature must be the account's own, and the token opens only its scope.
func (p *Provider) accessToken(w http.ResponseWriter, body []byte) {
	scope, err := p.assertionScope(body)
	if err != nil {
		p.refuse("token exchange: %v", err)
		http.Error(w, "invalid_grant", http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"access_token": bearerFor(scope), "expires_in": 3600, "token_type": "Bearer"})
}

func (p *Provider) assertionScope(body []byte) (string, error) {
	form, err := url.ParseQuery(string(body))
	if err != nil {
		return "", err
	}
	parts := strings.Split(form.Get("assertion"), ".")
	if len(parts) != 3 {
		return "", errors.New("no assertion")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&p.accountKey.PublicKey, crypto.SHA256, digest[:], signature); err != nil {
		return "", err
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	var claims struct {
		Scope string `json:"scope"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		return "", err
	}
	if claims.Scope != scopePlay && claims.Scope != scopePush {
		return "", fmt.Errorf("scope %q", claims.Scope)
	}
	return claims.Scope, nil
}

func bearerFor(scope string) string {
	return fmt.Sprintf("e2e-%x", sha256.Sum256([]byte(scope)))
}

func (p *Provider) authorized(r *http.Request, scope string) bool {
	return r.Header.Get("Authorization") == "Bearer "+bearerFor(scope)
}

// AddPurchase makes a purchase token known to Play.
func (p *Provider) AddPurchase(token string, purchase Purchase) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.purchases[token] = &purchase
}

// Acknowledged tells how often a purchase was acknowledged.
func (p *Provider) Acknowledged(token string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if purchase := p.purchases[token]; purchase != nil {
		return purchase.Acknowledged
	}
	return 0
}

func (p *Provider) play(w http.ResponseWriter, r *http.Request) {
	path, ok := strings.CutPrefix(r.URL.Path, "/androidpublisher/v3/applications/"+PlayPackage+"/purchases/")
	if !ok {
		p.refuse("%s https://%s%s", r.Method, r.Host, r.URL.Path)
		http.NotFound(w, r)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if token, found := strings.CutPrefix(path, "subscriptionsv2/tokens/"); found && r.Method == http.MethodGet {
		purchase := p.purchases[token]
		if purchase == nil {
			http.NotFound(w, r)
			return
		}
		state, acknowledged := purchase.State, "ACKNOWLEDGEMENT_STATE_PENDING"
		if state == "" {
			state = "SUBSCRIPTION_STATE_ACTIVE"
		}
		if purchase.Acknowledged > 0 {
			acknowledged = "ACKNOWLEDGEMENT_STATE_ACKNOWLEDGED"
		}
		writeJSON(w, map[string]any{
			"subscriptionState": state, "acknowledgementState": acknowledged,
			"externalAccountIdentifiers": map[string]string{"obfuscatedExternalAccountId": purchase.Account},
			"lineItems": []any{map[string]any{"productId": purchase.Product, "expiryTime": purchase.Expires.UTC().Format(time.RFC3339Nano),
				"offerDetails": map[string]string{"basePlanId": purchase.Plan}}},
		})
		return
	}
	if rest, found := strings.CutPrefix(path, "subscriptions/"+PlayProduct+"/tokens/"); found && r.Method == http.MethodPost {
		if token, found := strings.CutSuffix(rest, ":acknowledge"); found && p.purchases[token] != nil {
			p.purchases[token].Acknowledged++
			writeJSON(w, map[string]any{})
			return
		}
	}
	http.NotFound(w, r)
}

func (p *Provider) push(w http.ResponseWriter, r *http.Request, body []byte) {
	project, ok := strings.CutPrefix(r.URL.Path, "/v1/projects/")
	if project, ok = strings.CutSuffix(project, "/messages:send"); !ok {
		http.NotFound(w, r)
		return
	}
	var sent struct {
		Message struct {
			Topic string            `json:"topic"`
			Data  map[string]string `json:"data"`
		} `json:"message"`
	}
	if err := json.Unmarshal(body, &sent); err != nil {
		http.Error(w, "invalid message", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	p.pushes = append(p.pushes, Push{Project: project, Topic: sent.Message.Topic, Data: sent.Message.Data})
	p.mu.Unlock()
	writeJSON(w, map[string]string{"name": "projects/" + project + "/messages/1"})
}

// Pushes returns the messages that FCM accepted so far.
func (p *Provider) Pushes() []Push {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Push(nil), p.pushes...)
}

// sideService puts TLS in front of the object store, which the API accepts only
// over HTTPS, and serves the AdMob verifier keys.
func (p *Provider) sideService(storage, bucket string) (http.Handler, error) {
	public, err := x509.MarshalPKIXPublicKey(&p.adKey.PublicKey)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+adKeysPath, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"keys": []any{map[string]any{"keyId": adKeyID, "base64": base64.StdEncoding.EncodeToString(public)}}})
	})
	if storage != "" {
		upstream, err := url.Parse(storage)
		if err != nil || upstream.Host == "" || bucket == "" {
			return nil, errors.New("e2e: the object store needs an address and a bucket")
		}
		if err := CheckHost(upstream.Hostname()); err != nil {
			return nil, err
		}
		mux.Handle("/"+bucket+"/", &httputil.ReverseProxy{
			// The signature covers the Host header, so it passes unchanged.
			Rewrite: func(r *httputil.ProxyRequest) {
				r.SetURL(upstream)
				r.Out.Host = r.In.Host
			},
			ErrorLog: log.New(io.Discard, "", 0),
		})
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p.refuse("%s %s on the side service", r.Method, r.URL.Path)
		http.NotFound(w, r)
	})
	return mux, nil
}

func writeJSON(w http.ResponseWriter, value any) {
	raw, err := json.Marshal(value)
	if err != nil {
		http.Error(w, "e2e: encode", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}
