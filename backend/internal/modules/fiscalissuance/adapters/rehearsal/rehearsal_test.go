package rehearsal_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/rehearsal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/rehearsal/rehearsaltest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

const issuer = "ZZTEST00000101"

// B-BR-FIS-240. No setting can name anything but a literal loopback address.
func TestExchangeAcceptsOnlyLoopback(t *testing.T) {
	for _, address := range []string{"", "http://localhost:8080", "https://127.0.0.1:8080", "http://127.0.0.1", "http://127.0.0.1:0", "http://127.0.0.1:80/",
		"http://127.0.0.1:80?x=1", "http://user@127.0.0.1:80", "http://10.0.0.1:80", "http://0.0.0.0:80", "http://127.0.0.1.example.com:80",
		"http://[::ffff:8.8.8.8]:80", "http://nfe.sefaz.mt.gov.br:443", "HTTP://127.0.0.1:80"} {
		if _, err := rehearsal.NewExchange(address); err == nil {
			t.Error("accepted an address that is not a literal loopback", address)
		}
	}
	for _, address := range []string{"http://127.0.0.1:8080", "http://[::1]:8080"} {
		if _, err := rehearsal.NewExchange(address); err != nil {
			t.Error("refused loopback", address)
		}
	}
}

func TestExchangeFollowsNoRedirect(t *testing.T) {
	reached := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer target.Close()
	server := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusTemporaryRedirect))
	defer server.Close()
	x, err := rehearsal.NewExchange(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	if _, err := x.SubmitNFe(t.Context(), []byte("x")); err == nil || reached {
		t.Fatal("followed a redirect")
	}
	if state, raw := x.ExchangeDPS(t.Context(), []byte("x"), false); state != dispatch.Uncertain || raw != nil {
		t.Fatal("unreadable answer decided something")
	}
}

// B-BR-FIS-240. An anchor of any real authority has another organization.
func TestCredentialRefusesOtherAnchors(t *testing.T) {
	now := time.Now()
	good := rehearsaltest.Material(t, issuer, rehearsal.Organization, now)
	clock := func() time.Time { return now }
	c, err := rehearsal.NewCredential(t.Context(), good, clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rehearsal.NewCredential(t.Context(), rehearsaltest.Material(t, issuer, "ICP-Brasil", now), clock); err == nil {
		t.Error("accepted another anchor")
	}
	other := rehearsaltest.Material(t, issuer, rehearsal.Organization, now)
	for name, change := range map[string]func(*rehearsal.Material){
		"issuer": func(m *rehearsal.Material) { m.Issuer = "ZZTEST00000292" },
		"key":    func(m *rehearsal.Material) { m.Key = other.Key },
		"leaf":   func(m *rehearsal.Material) { m.Leaf = other.Leaf },
		"list":   func(m *rehearsal.Material) { m.Revocation = other.Revocation },
	} {
		m := good
		change(&m)
		if _, err := rehearsal.NewCredential(t.Context(), m, clock); err == nil {
			t.Error("accepted a foreign", name)
		}
	}
	if _, err := rehearsal.NewCredential(t.Context(), good, func() time.Time { return now.AddDate(0, 0, 8) }); err == nil {
		t.Error("accepted a stale revocation list")
	}
	reply := []byte("<verAplic>" + rehearsal.Marker + "</verAplic><verAplic>MT_1.0</verAplic>")
	if c.VerifyEvidence(context.Background(), nfe.Scope{Issuer: issuer}, 1, false, reply, nil) == nil {
		t.Error("accepted a reply without the marker")
	}
}

func TestPrivateFilesNeedOwnerMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "leaf.key")
	if os.WriteFile(path, []byte("synthetic"), 0o600) != nil {
		t.Fatal("write fixture")
	}
	if raw, err := rehearsal.ReadPrivate(dir, "leaf.key", 64); err != nil || string(raw) != "synthetic" {
		t.Fatal("private file refused")
	}
	if _, err := rehearsal.ReadPrivate(dir, "leaf.key", 4); err == nil {
		t.Error("oversized file accepted")
	}
	if os.Chmod(path, 0o640) != nil {
		t.Fatal("change fixture")
	}
	if _, err := rehearsal.ReadPrivate(dir, "leaf.key", 64); err == nil {
		t.Error("shared file accepted")
	}
	if _, err := rehearsal.ReadPrivate(dir, "missing", 64); err == nil || strings.Contains(err.Error(), dir) {
		t.Error("missing file accepted or named")
	}
}
