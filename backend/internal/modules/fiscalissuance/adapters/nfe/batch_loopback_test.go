package nfe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

const authPath55 = "/nfews/v2/services/NfeAutorizacao4"

func batchWSDL55() []byte {
	return []byte(`<definitions xmlns="http://schemas.xmlsoap.org/wsdl/" xmlns:s="http://schemas.xmlsoap.org/wsdl/soap12/" targetNamespace="` + batchService + `">
 <binding name="Test"><operation name="nfeAutorizacaoLote"><s:operation soapAction="` + batchService + `/nfeAutorizacaoLote"/></operation></binding>
 <service name="Test"><port name="Test"><s:address location="https://` + host + authPath55 + `"/></port></service></definitions>`)
}

func (p *samplePolicy55) Approve(ctx context.Context, scope Scope, endpoint string, hash [32]byte) error {
	if endpoint == origin+authPath55 {
		if scope.Model != "55" || hash != sha256.Sum256(batchWSDL55()) {
			return ErrInvalid
		}
		_, _, path := testContract("55", true)
		return p.testArchive.Approve(ctx, scope, origin+path, sha256.Sum256(wsdl("55", true)))
	}
	return p.testArchive.Approve(ctx, scope, endpoint, hash)
}

func TestBatch55Binding(t *testing.T) {
	good := string(batchWSDL55())
	for _, edit := range [][2]string{
		{host, "elsewhere.invalid"},
		{authPath55, "/nfcews/services/NfeAutorizacao4"},
		{batchService, batchService + "Zip"},
		{"nfeAutorizacaoLote", "nfeAutorizacaoLoteZip"},
		{"soap12/", "soap/"},
		{"</definitions>", "</definitions><another/>"},
	} {
		if b, ok := authorizationContract55([]byte(strings.Replace(good, edit[0], edit[1], 1))); ok || b.endpoint != "" {
			t.Fatal("admitted unreviewed WSDL")
		}
	}
}

// Only this test connects a signed sample to the transport. The client
// created by testClientFor dials its own local TLS listener exclusively.
func TestBatch55Loopback(t *testing.T) {
	b, p, d := newSample55(t)
	want, err := b.Match(t.Context(), soap55(sampleResponse55(d)))
	if err != nil {
		t.Fatal("missing reference")
	}
	scope, err := b.approved(t.Context())
	if err != nil {
		t.Fatal("missing batch identity")
	}
	auth, ok := authorizationContract55(batchWSDL55())
	if !ok || auth.hash != sha256.Sum256(batchWSDL55()) {
		t.Fatal("wrong authorization contract")
	}
	key := p.sale.AccessKey()
	_, _, queryPath := testContract("55", true)
	old := response("55", key)
	start, end := strings.Index(old, "<protNFe"), strings.Index(old, "</retConsSitNFe>")
	query := old[:start] + sampleProtocol55(d) + old[end:]
	for _, failure := range []string{"synchronous", "disconnect", "redirect", "gateway", "partial", "missing", "wrong-digest", "revoked", "wrong-order"} {
		t.Run(failure, func(t *testing.T) {
			var sent, checked atomic.Int32
			var revoked atomic.Bool
			c := testClientFor(t, p.sale.IssuerCNPJ, "55", p, func(w http.ResponseWriter, r *http.Request) {
				body, e := io.ReadAll(r.Body)
				if e != nil {
					t.Error("missing request")
					return
				}
				switch r.RequestURI {
				case authPath55:
					if sent.Add(1) != 1 || !strings.Contains(r.Header.Get("Content-Type"), batchService+"/nfeAutorizacaoLote\"") ||
						bytes.Count(body, p.original) != 1 || !bytes.Contains(body, []byte(`<nfeDadosMsg xmlns="`+batchService+`"><enviNFe xmlns="`+nfeNS+`" versao="4.00"><idLote>42</idLote><indSinc>1</indSinc>`)) {
						t.Error("wrong batch or duplicate request")
					}
					switch failure {
					case "synchronous":
						_, _ = w.Write(soap55(sampleResponse55(d)))
					case "redirect":
						w.Header().Set("Location", "/other")
						w.WriteHeader(307)
					case "gateway":
						w.WriteHeader(502)
					case "partial":
						_, _ = io.WriteString(w, "<s:Envelope")
					default:
						panic(http.ErrAbortHandler)
					}
				case queryPath:
					if checked.Add(1) != 1 || !bytes.Contains(body, []byte("<xServ>CONSULTAR</xServ><chNFe>"+key+"</chNFe>")) || bytes.Contains(body, []byte("Signature")) || bytes.Contains(body, []byte("enviNFe")) {
						t.Error("bad recovery request")
					}
					reply := query
					switch failure {
					case "missing":
						reply = strings.Replace(old[:start]+old[end:], ">100<", ">217<", 1)
					case "wrong-digest":
						reply = strings.Replace(query, d, dg, 1)
					case "wrong-order":
						reply = strings.Replace(query, "<cStat>100</cStat><xMotivo>Teste</xMotivo>", "<xMotivo>Teste</xMotivo><cStat>100</cStat>", 1)
					case "revoked":
						revoked.Store(true)
					}
					_, _ = io.WriteString(w, reply)
				default:
					t.Error("unexpected destination")
				}
			})
			batch, err := b.Prepare(t.Context())
			if err != nil {
				t.Fatal("missing batch")
			}
			scope.CertificateDigest = c.scope.CertificateDigest
			raw, err := c.exchange(t.Context(), auth, scope, string(batch))
			if sent.Load() != 1 || checked.Load() != 0 {
				t.Fatal("unexpected automatic retry")
			}
			if failure == "synchronous" {
				got, matchErr := b.Match(t.Context(), raw)
				if err != nil || matchErr != nil || !bytes.Equal(got.Processed, want.Processed) {
					t.Fatal("synchronous evidence lost")
				}
				return
			}
			if err == nil {
				_, err = b.Match(t.Context(), raw)
			}
			if err != ErrUncertain {
				t.Fatal("lost submission was conclusive")
			}
			// Model a separate worker wake-up. Only a read is available after loss.
			recovery := *b
			recovery.policy = &revocable55{samplePolicy55: p, revoked: &revoked}
			got, err := c.Recover55(t.Context(), &recovery)
			if sent.Load() != 1 || checked.Load() != 1 {
				t.Fatal("expected exactly one submission and one query")
			}
			switch failure {
			case "missing", "wrong-digest", "revoked", "wrong-order":
				expected := ErrUncertain
				if failure == "missing" {
					expected = ErrNotFound
				}
				if failure == "revoked" {
					expected = ErrInvalid
				}
				if err != expected || got.Protocol.XML != nil || got.Processed != nil {
					t.Fatal("unverified recovery")
				}
			default:
				if err != nil || !bytes.Equal(got.Processed, want.Processed) || string(got.Protocol.XML) != query || got.Protocol.Number != protocol {
					t.Fatal("failed to recover matching original")
				}
			}
		})
	}
}

type revocable55 struct {
	*samplePolicy55
	revoked *atomic.Bool
}

func (p *revocable55) VerifyOriginal(ctx context.Context, s goods.Snapshot, lot uint64, original []byte) (string, error) {
	if p.revoked.Load() {
		return "", ErrInvalid
	}
	return p.samplePolicy55.VerifyOriginal(ctx, s, lot, original)
}

func TestBatch55ConcurrentIsolation(t *testing.T) {
	b, p, d := newSample55(t)
	raw := soap55(sampleResponse55(d))
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			doc, err := b.Prepare(t.Context())
			if err != nil || !bytes.Contains(doc, p.original) {
				t.Error("batch isolation")
			}
			result, err := b.Match(t.Context(), raw)
			if err != nil || !bytes.Contains(result.Processed, p.original) {
				t.Error("archive isolation")
			}
			clear(result.Protocol.XML)
			clear(result.Processed)
			clear(doc)
		})
	}
	wg.Wait()
	never := func(http.ResponseWriter, *http.Request) { t.Error("unapproved call") }
	for _, c := range []*Client{nil, testClientFor(t, p.sale.IssuerCNPJ, "65", p, never), testClient(t, "55", policy{}, never)} {
		if _, err := c.Recover55(t.Context(), b); err != ErrInvalid {
			t.Error("wrong scope")
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), -time.Second)
	defer cancel()
	c := testClientFor(t, p.sale.IssuerCNPJ, "55", p, never)
	if _, err := c.Recover55(ctx, b); err != ErrInvalid {
		t.Error("context ignored")
	}
	if _, err := c.Recover55(t.Context(), nil); err != ErrInvalid {
		t.Error("nil batch")
	}
	if _, err := c.Recover55(t.Context(), &Batch55{}); err != ErrInvalid {
		t.Error("empty batch")
	}
}
