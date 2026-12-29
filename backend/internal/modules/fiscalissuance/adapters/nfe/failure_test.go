package nfe

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestContractAndCredentialAdmission(t *testing.T) {
	cert, roots := cert(t, x509.ExtKeyUsageClientAuth)
	cfg := Config{Scope: Scope{Issuer: issuer, Municipality: "5107925", Model: "55"}, Certificate: cert, Roots: roots, Policy: policy{}, StatusWSDL: wsdl("55", false), QueryWSDL: wsdl("55", true)}
	for _, edit := range []func(*Config){
		func(c *Config) { c.Scope.Model = "57" },
		func(c *Config) { c.Scope.Municipality = "5103403" },
		func(c *Config) { c.Scope.Issuer = "private-marker" },
		func(c *Config) { c.Certificate.PrivateKey = nil },
		func(c *Config) { c.Certificate.Certificate = nil },
		func(c *Config) { c.Roots = nil },
		func(c *Config) { c.Policy = nil },
		func(c *Config) { c.StatusWSDL = nil },
		func(c *Config) { c.QueryWSDL = wsdl("65", true) },
		func(c *Config) { c.QueryWSDL = append(wsdl("55", true), []byte("<extra/>")...) },
		func(c *Config) {
			c.StatusWSDL = bytes.ReplaceAll(c.StatusWSDL, []byte(host), []byte("production.invalid"))
		},
		func(c *Config) {
			c.QueryWSDL = bytes.Replace(c.QueryWSDL, []byte("soapAction=\""), []byte("soapAction=\"bad"), 1)
		},
		func(c *Config) { c.QueryWSDL = bytes.Replace(c.QueryWSDL, []byte("soap12"), []byte("soap"), 1) },
		func(c *Config) {
			c.QueryWSDL = bytes.Replace(c.QueryWSDL, []byte("</operation>"), []byte(`<s:operation soapAction="ambiguous"/></operation>`), 1)
		},
		func(c *Config) { c.QueryWSDL = bytes.Repeat([]byte{' '}, (256<<10)+1) },
	} {
		bad := cfg
		edit(&bad)
		if _, err := NewRestricted(bad); err != ErrInvalid {
			t.Error("admitted unreviewed contract or credentials")
		}
	}
}

func TestUncertainTransport(t *testing.T) {
	for _, kind := range []string{"timeout", "redirect", "media", "compressed", "invalid policy", "gateway", "ambiguous"} {
		t.Run(kind, func(t *testing.T) {
			var calls atomic.Int32
			c := testClient(t, "55", policy{invalid: kind == "invalid policy"}, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				switch kind {
				case "timeout":
					<-r.Context().Done()
					return
				case "redirect":
					w.Header().Set("Location", "/other")
					w.WriteHeader(307)
				case "media":
					w.Header().Set("Content-Type", "text/html")
				case "ambiguous":
					w.Header().Add("Content-Type", "text/html")
				case "compressed":
					w.Header().Set("Content-Encoding", "gzip")
				case "gateway":
					w.WriteHeader(502)
				}
				_, _ = io.WriteString(w, response("55", key55))
			})
			if kind == "timeout" {
				c.http.Timeout = 500 * time.Millisecond
			}
			got, err := c.Reconcile(t.Context(), key55, dg)
			if err != ErrUncertain || len(got.XML) > 0 || calls.Load() != 1 {
				t.Fatalf("unexpected retry or evidence after %s", kind)
			}
		})
	}
}

func TestNoReleaseOnMissingOrCancelledProtocol(t *testing.T) {
	good := response("55", key55)
	bare := good[:strings.Index(good, "<protNFe")] + good[strings.Index(good, "</retConsSitNFe>"):]
	nested := strings.Index(good, "<infProt")
	for _, tc := range []struct {
		body string
		want error
	}{
		{strings.Replace(bare, ">100<", ">217<", 1), ErrNotFound},
		{bare, ErrUncertain},
		{strings.Replace(good, ">100<", ">217<", 1), ErrUncertain},
		{good[:nested] + strings.Replace(good[nested:], key55, key65, 1), ErrUncertain},
		{good[:nested] + strings.Replace(good[nested:], ">100<", ">101<", 1), ErrUncertain},
		{good[:nested] + strings.Replace(good[nested:], "<tpAmb>2", "<tpAmb>1", 1), ErrUncertain},
		{strings.Replace(good, "ID"+protocol, "ID000000000000000", 1), ErrUncertain},
		{strings.Replace(good, stamp, "bad", 1), ErrUncertain},
		{strings.Replace(good, `versao="4.00"`, `versao="3.10"`, 1), ErrUncertain},
		{strings.Replace(good, "<nfeResultMsg", "<nfeResultMsg><other", 1), ErrUncertain},
	} {
		c := testClient(t, "55", policy{}, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, tc.body) })
		result, err := c.Reconcile(t.Context(), key55, dg)
		if err != tc.want || len(result.XML) > 0 {
			t.Fatalf("unexpected result %v", err)
		}
	}
}

func TestStatusAndConcurrentCalls(t *testing.T) {
	for code, want := range map[string]error{"107": nil, "108": ErrUnavailable, "109": ErrUnavailable, "100": ErrUncertain, "999": ErrUncertain} {
		c := testClient(t, "65", policy{}, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, strings.Replace(response("65", ""), ">107<", ">"+code+"<", 1))
		})
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() {
				if err := c.Status(t.Context()); err != want {
					t.Error("status mismatch")
				}
			})
		}
		wg.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := c.Status(ctx); err != ErrUncertain {
			t.Error("cancellation ignored")
		}
	}
	data, err := json.Marshal(Protocol{Number: protocol, XML: []byte(key55)})
	if err != nil || string(data) != "{}" {
		t.Fatal("protocol can leak to JSON")
	}
}
