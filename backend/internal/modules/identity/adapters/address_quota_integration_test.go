//go:build integration

package adapters

import (
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/auth"
	identityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/http"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
)

// deviceRig drives the real identity routes the way installed apps do.
type deviceRig struct {
	router chi.Router
}

func newDeviceRig(pool *pgxpool.Pool, address, wide domain.QuotaPolicy) deviceRig {
	router, registrar := chi.NewRouter(), NewRegistrar(pool)
	identityhttp.Handler{
		Registrar: registrar, Authority: "test.invalid", QuotaSecret: []byte(strings.Repeat("q", 32)),
		CheckQuota:   NewLimiter(pool, domain.DefaultQuotaPolicy()).Check,
		CheckAddress: NewAddressLimiter(pool, address, wide).Check,
		KnownKey:     registrar.KnownKey,
	}.RegisterRoutes(router)
	return deviceRig{router: router}
}

func (d deviceRig) post(address, path string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = address
	rec := httptest.NewRecorder()
	d.router.ServeHTTP(rec, req)
	return rec
}

func (d deviceRig) challenge(address, fingerprint string) *httptest.ResponseRecorder {
	return d.post(address, "/v1/identity/challenges", map[string]string{"fingerprint": fingerprint, "purpose": domain.PurposeRegister})
}

// register does what every app process does before its first signed call.
func (d deviceRig) register(t *testing.T, address string, key *ecdsa.PrivateKey) *httptest.ResponseRecorder {
	t.Helper()
	x, y := jwkCoords(t, key)
	fp := fingerprintOf(t, x, y)
	rec := d.challenge(address, fp)
	if rec.Code != http.StatusCreated {
		return rec
	}
	var ch struct {
		ID    string `json:"challenge_id"`
		Nonce string `json:"nonce"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ch); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	lines := auth.BaseLines(httptest.NewRequest(http.MethodPost, "/v1/contributors", nil), "test.invalid",
		strconv.FormatInt(now.Add(-time.Minute).Unix(), 10), strconv.FormatInt(now.Add(4*time.Minute).Unix(), 10), fp, ch.Nonce, nil, false)
	return d.post(address, "/v1/contributors", map[string]any{
		"public_jwk":   map[string]string{"kty": "EC", "crv": "P-256", "x": x, "y": y},
		"challenge_id": ch.ID,
		"proof":        map[string]any{"lines": lines, "signature": signLines(t, key, lines)},
	})
}

func awayFromQuotaEdge(t *testing.T) {
	t.Helper()
	if left := time.Until(time.Now().Truncate(time.Hour).Add(time.Hour)); left < time.Minute {
		time.Sleep(left + time.Second)
	}
}

// A mobile carrier or an office puts many phones behind one IPv4 address.
// They must not share the allowance of a single device.
func TestManyDevicesBehindOneIPv4Address(t *testing.T) {
	awayFromQuotaEdge(t)
	_, pool := freshLimiter(t, domain.DefaultQuotaPolicy())
	rig := newDeviceRig(pool, domain.AddressQuotaPolicy(), domain.WideAddressQuotaPolicy())
	const address = "198.51.100.9:40000"
	perKey := int(domain.DefaultQuotaPolicy().Ops[domain.OperationChallenge].Limit)
	for i := range perKey + 10 {
		if rec := rig.challenge(address, fmt.Sprintf("fp:%064x", i)); rec.Code != http.StatusCreated {
			t.Fatalf("device %d of one address = %d %s", i+1, rec.Code, rec.Body.String())
		}
	}
	// The allowance of one key stays as it was, from any address.
	one := "fp:" + strings.Repeat("e", 64)
	for i := range perKey {
		if rec := rig.challenge(fmt.Sprintf("203.0.113.%d:40000", i+1), one); rec.Code != http.StatusCreated {
			t.Fatalf("challenge %d of one key = %d", i+1, rec.Code)
		}
	}
	if rec := rig.challenge("203.0.113.200:40000", one); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("challenge %d of one key = %d, want 429", perKey+1, rec.Code)
	}
	perKeyRegistrations := int(domain.DefaultQuotaPolicy().Ops[domain.OperationRegister].Limit)
	for i := range perKeyRegistrations + 5 {
		key, _, _ := testKey(t)
		if rec := rig.register(t, address, key); rec.Code != http.StatusCreated {
			t.Fatalf("new device %d of one address = %d %s", i+1, rec.Code, rec.Body.String())
		}
	}
}

// The address allowance still ends key farming, also from the many networks
// of one IPv6 line. Phones that register an old key again are not farming.
func TestAddressAllowanceCountsNewKeysOnly(t *testing.T) {
	awayFromQuotaEdge(t)
	_, pool := freshLimiter(t, domain.DefaultQuotaPolicy())
	small := domain.QuotaPolicy{Version: 1, Ops: map[string]domain.OperationQuota{
		domain.OperationRegister:  {Limit: 2, Window: time.Hour},
		domain.OperationChallenge: {Limit: 40, Window: time.Hour},
	}}
	wide := small.Widened()
	delete(wide.Ops, domain.OperationChallenge)
	rig := newDeviceRig(pool, small, wide)
	const address = "198.51.100.10:40000"
	var phones []*ecdsa.PrivateKey
	for range 2 {
		key, _, _ := testKey(t)
		if rec := rig.register(t, address, key); rec.Code != http.StatusCreated {
			t.Fatalf("new device = %d %s", rec.Code, rec.Body.String())
		}
		phones = append(phones, key)
	}
	fresh, _, _ := testKey(t)
	if rec := rig.register(t, address, fresh); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("third new device = %d, want 429", rec.Code)
	}
	for start := range 5 {
		for _, phone := range phones {
			rec := rig.register(t, address, phone)
			if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"existed":true`) {
				t.Fatalf("restart %d of a known phone = %d %s", start+1, rec.Code, rec.Body.String())
			}
		}
	}
	// A known key keeps its own limit: five starts are left of its ten.
	for range 4 {
		rig.register(t, "203.0.113.77:40000", phones[0])
	}
	if rec := rig.register(t, "203.0.113.78:40000", phones[0]); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("eleventh registration of one key = %d, want 429", rec.Code)
	}

	// One IPv6 /48: each /64 has its allowance, all together four of them.
	accepted := 0
	for network := range 6 {
		for host := range 3 {
			key, _, _ := testKey(t)
			switch rec := rig.register(t, fmt.Sprintf("[2001:db8:7:%x::%x]:40000", network, host+1), key); rec.Code {
			case http.StatusCreated:
				accepted++
			case http.StatusTooManyRequests:
			default:
				t.Fatalf("network %d = %d %s", network, rec.Code, rec.Body.String())
			}
		}
	}
	if accepted != 8 {
		t.Fatalf("one /48 registered %d keys, want 8", accepted)
	}
	// The challenge allowance of the address ends as well.
	refused := 0
	for i := range 40 {
		if rig.challenge(address, fmt.Sprintf("fp:%064x", i)).Code == http.StatusTooManyRequests {
			refused++
		}
	}
	if refused == 0 {
		t.Fatal("the address has no challenge limit")
	}
}
