package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestNoActivationWithoutExplicitSettings(t *testing.T) {
	t.Setenv("ABASTEVO_CHAT_ENABLED", "")
	if run() == nil {
		t.Fatal("unconfigured listener")
	}
}

func TestRegistrationKeepsSecretsOutOfTheClientList(t *testing.T) {
	const issuer = "https://chat.invalid"
	const public = `{"clients":[{"client_id":"demo","name":"Demo","redirect_uri":"https://client.invalid/cb"}]}`
	const confidential = `{"clients":[{"client_id":"demo","name":"Demo","redirect_uri":"https://client.invalid/cb","token_endpoint_auth_method":"client_secret_basic"}]}`
	const misplaced = `{"clients":[{"client_id":"demo","name":"Demo","redirect_uri":"https://client.invalid/cb","client_secret":"test"}]}`
	sum := sha256.Sum256([]byte(rand.Text() + rand.Text()))
	digest := hex.EncodeToString(sum[:])
	config := `{"digests":[{"client_id":"demo","sha256":"` + digest + `"}]}`
	for _, tc := range []struct {
		clients, secret string
		valid           bool
	}{
		{public, "", true},
		{public, config, false},
		{public, "{}", false},
		{misplaced, "", false},
		{confidential, "", false},
		{confidential, config, true},
		{confidential, config + config, false},
		{confidential, strings.Replace(config, "sha256", "client_secret", 1), false},
	} {
		clients, _, ok := registration(issuer, tc.clients, tc.secret)
		if ok != tc.valid {
			t.Fatal("unexpected acceptance of operator configuration")
		}
		body, err := json.Marshal(clients)
		if err != nil || strings.Contains(string(body), digest) || strings.Contains(string(body), "sha256") {
			t.Fatal("private digest exposed in client list")
		}
	}
}
