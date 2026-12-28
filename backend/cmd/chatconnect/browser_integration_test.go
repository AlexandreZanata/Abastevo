//go:build integration && chatbrowser

package main

import (
	"bytes"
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
	ready := readiness(dist, pool.Ping)
	if err := ready(t.Context()); err != nil {
		t.Fatal("chat cannot start", err)
	}
	host.Config.Handler = web.New(web.Config{Origin: origin, Clients: []domain.Client{{ID: "demo", Name: "Chat de teste", Redirect: "https://client.invalid/callback"}}, Accounts: a, Price: prices(read.NewReader(pool)), Portal: dist, Ready: ready, Audit: slog.New(slog.NewJSONHandler(&events, nil))})
	host.StartTLS()
	cmd := exec.CommandContext(t.Context(), "python3", "-B", portal+"tests/browser.py", origin)
	if os.Getenv("CHAT_SDK") == "1" {
		cert := filepath.Join(t.TempDir(), "loopback.pem")
		if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: host.Certificate().Raw}), 0600); err != nil {
			t.Fatal(err)
		}
		cmd.Env = append(os.Environ(), "CHAT_LOOPBACK_CA="+cert)
	}
	cmd.Stdin = strings.NewReader(key + "\n" + other + "\n")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	host.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{key, other, "GASOLINE_REGULAR", "127.0.0.1", "access_token", "code_challenge", "account", "family", "litres", "client.invalid"} {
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
