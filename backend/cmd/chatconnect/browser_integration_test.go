//go:build integration && chatbrowser

package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	web "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
	read "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
)

// A real TLS portal, the same handler as the command, two fresh key accounts,
// the migrated survey reader and a loopback-only MCP test client.
func TestBrowser(t *testing.T) {
	f, _, key, other := synthetic(t)
	pool := chatRuntime(t, f)
	a := newAccounts(pool)
	var events bytes.Buffer
	host := httptest.NewUnstartedServer(nil)
	origin := "https://" + host.Listener.Addr().String()
	portal := "../../../chat-web/"
	dist := os.DirFS(portal + "dist")
	ready := readiness(dist, pool)
	if err := ready(t.Context()); err != nil {
		t.Fatal("chat cannot start", err)
	}
	clients := []domain.Client{{ID: "demo", Name: "Chat de teste", Redirect: "https://client.invalid/callback"}}
	var digests []domain.ClientDigest
	private := []string{key, other}
	for _, method := range []string{domain.SecretBasic, domain.SecretPost} {
		secret := rand.Text() + rand.Text()
		sum := sha256.Sum256([]byte(secret))
		private = append(private, secret)
		clients = append(clients, domain.Client{ID: method, Name: method, Redirect: "https://client.invalid/" + method, Method: method, Unlisted: method == domain.SecretPost})
		digests = append(digests, domain.ClientDigest{ID: method, SHA256: hex.EncodeToString(sum[:])})
	}
	public, _ := json.Marshal(map[string]any{"clients": clients})
	config, _ := json.Marshal(map[string]any{"digests": digests})
	clients, digests, valid := registration(origin, string(public), string(config))
	if !valid {
		t.Fatal("invalid synthetic configuration")
	}
	host.Config.Handler = web.New(web.Config{
		Origin: origin, Clients: clients, Digests: digests,
		Accounts: a, Price: prices(read.NewReader(pool)), Portal: dist, Ready: ready,
		Audit: slog.New(slog.NewJSONHandler(&events, nil)),
	})
	host.StartTLS()
	cmd := exec.CommandContext(t.Context(), "python3", "-B", portal+"tests/browser.py", origin)
	if os.Getenv("CHAT_SDK") == "1" {
		cert := filepath.Join(t.TempDir(), "loopback.pem")
		if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: host.Certificate().Raw}), 0600); err != nil {
			t.Fatal(err)
		}
		cmd.Env = append(os.Environ(), "CHAT_LOOPBACK_CA="+cert)
	}
	cmd.Stdin = strings.NewReader(strings.Join(private, "\n") + "\n")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	host.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range digests {
		private = append(private, d.SHA256)
	}
	for _, secret := range append(private, "GASOLINE_REGULAR", "127.0.0.1", "access_token", "code_challenge", "account", "family", "litres", "trip_km", "trips_per_month", "monthly_km", "22644000", "client.invalid") {
		if strings.Contains(events.String(), secret) {
			t.Fatal("private audit")
		}
	}
	for _, event := range []string{"login", "consent", "exchange", "price", "prepare", "confirm", "disconnect", "proof_refused"} {
		if !strings.Contains(events.String(), event) {
			t.Fatal("audit missing", event)
		}
	}
}
